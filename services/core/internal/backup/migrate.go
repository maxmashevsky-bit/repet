package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/store"
)

var stagingDatabase = regexp.MustCompile(`^repet_restore_[A-Za-z0-9_]+$`)
var migrationFilename = regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.up\.sql$`)

// Migrate checks an explicitly named staging database against its staged objects.
// Driver/server errors are intentionally not wrapped: they may contain secrets.
func Migrate(ctx context.Context, database, objects string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cfg, err := migrationConfig(database, os.Getenv)
	if err != nil {
		return err
	}
	known, err := knownMigrations("migrations")
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.New("cannot initialize staging database pool")
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return errors.New("cannot ping staging database")
	}
	var current string
	if err := pool.QueryRow(ctx, `select current_database()`).Scan(&current); err != nil || current != database {
		return errors.New("staging database identity validation failed")
	}
	var hasMigrations bool
	if err := pool.QueryRow(ctx, `select to_regclass('public.schema_migrations') is not null`).Scan(&hasMigrations); err != nil {
		return errors.New("cannot inspect staging migration history")
	}
	if !hasMigrations {
		return errors.New("staging dump has no Repet migration history")
	}
	rows, err := pool.Query(ctx, `select version from public.schema_migrations limit $1`, len(known)+1)
	if err != nil {
		return errors.New("cannot read staging migration history")
	}
	var versions []string
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return errors.New("invalid staging migration history")
		}
		versions = append(versions, version)
	}
	rows.Close()
	if rows.Err() != nil {
		return errors.New("cannot read staging migration history")
	}
	if err := validateVersions(known, versions); err != nil {
		return err
	}
	if err := store.Migrate(ctx, pool, "migrations"); err != nil {
		return errors.New("staging database migration failed")
	}
	if err := pool.Ping(ctx); err != nil {
		return errors.New("cannot ping migrated staging database")
	}
	for _, query := range []string{
		`select id, organization_id, email, role from public.users limit 1`,
		`select id, organization_id, relation_id, tutor_id, student_id, title, starts_at, ends_at, status from public.lessons limit 1`,
		`select id, organization_id, user_id, token_hash, expires_at, revoked_at from public.sessions limit 1`,
	} {
		rows, err := pool.Query(ctx, query)
		if err != nil {
			return errors.New("essential staging tables validation failed")
		}
		for rows.Next() {
			// Readability and essential columns are checked without logging row data.
		}
		rows.Close()
		if rows.Err() != nil {
			return errors.New("essential staging tables validation failed")
		}
	}
	refs, err := pool.Query(ctx, stagedObjectReferences)
	if err != nil {
		return errors.New("cannot read staging private object metadata")
	}
	defer refs.Close()
	return verifyStagedObjects(ctx, objects, refs)
}

func migrationConfig(database string, getenv func(string) string) (*pgxpool.Config, error) {
	if len(database) > 63 || !stagingDatabase.MatchString(database) {
		return nil, errors.New("database must be repet_restore_ followed by ASCII letters, digits or underscores (63 bytes maximum)")
	}
	return databaseConfig(database, getenv, false)
}

func databaseConfig(database string, getenv func(string) string, requireConfiguredDatabase bool) (*pgxpool.Config, error) {
	value, file := getenv("DATABASE_URL"), getenv("DATABASE_URL_FILE")
	if file != "" {
		if value != "" {
			return nil, errors.New("set only DATABASE_URL or DATABASE_URL_FILE")
		}
		f, err := os.Open(file) // #nosec G304 -- The operator configures DATABASE_URL_FILE in the process environment.
		if err != nil {
			return nil, errors.New("cannot read DATABASE_URL_FILE")
		}
		data, readErr := io.ReadAll(io.LimitReader(f, (64<<10)+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(data) > 64<<10 {
			return nil, errors.New("DATABASE_URL_FILE unreadable or too large")
		}
		value = strings.TrimSpace(string(data))
	}
	if value == "" {
		return nil, errors.New("DATABASE_URL or DATABASE_URL_FILE is required")
	}
	cfg, err := pgxpool.ParseConfig(value)
	if err != nil {
		return nil, errors.New("invalid database connection configuration")
	}
	if file := getenv("DATABASE_PASSWORD_FILE"); file != "" {
		data, err := os.ReadFile(file) // #nosec G304 -- The operator configures this process-local secret path.
		if err != nil {
			return nil, errors.New("cannot read DATABASE_PASSWORD_FILE")
		}
		cfg.ConnConfig.Password = strings.TrimSpace(string(data))
		if cfg.ConnConfig.Password == "" {
			return nil, errors.New("DATABASE_PASSWORD_FILE is empty")
		}
	}
	if requireConfiguredDatabase && cfg.ConnConfig.Database != database {
		return nil, errors.New("account erasure tools require the explicitly configured repet database")
	}
	cfg.ConnConfig.Database = database
	cfg.ConnConfig.RuntimeParams["search_path"] = "public"
	cfg.ConnConfig.RuntimeParams["application_name"] = "repet-backup-tool"
	cfg.ConnConfig.ConnectTimeout = 10 * time.Second
	cfg.MaxConns = 2
	cfg.MinConns = 0
	// Every connection, including reconnects/fallbacks, must identify the target.
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		var actual string
		if err := conn.QueryRow(ctx, `select current_database()`).Scan(&actual); err != nil || actual != database {
			return errors.New("staging connection database mismatch")
		}
		return nil
	}
	return cfg, nil
}

func knownMigrations(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.New("cannot read migrations directory (run from the application working directory)")
	}
	var known []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		if !entry.Type().IsRegular() || !migrationFilename.MatchString(entry.Name()) {
			return nil, errors.New("invalid local migration filename or file type")
		}
		known = append(known, strings.TrimSuffix(entry.Name(), ".up.sql"))
	}
	if len(known) == 0 {
		return nil, errors.New("no local migrations found")
	}
	return known, nil
}

func validateVersions(known, versions []string) error {
	if len(versions) == 0 || len(versions) > len(known) {
		return errors.New("staging migration history is empty or too long")
	}
	sort.Strings(versions)
	for i, version := range versions {
		if known[i] != version {
			return errors.New("staging database migration history is unknown, out of sequence or newer than this image")
		}
	}
	return nil
}
