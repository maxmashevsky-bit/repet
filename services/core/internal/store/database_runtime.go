package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CheckRuntimeDatabase checks schema compatibility without performing DDL.
func CheckRuntimeDatabase(ctx context.Context, db *pgxpool.Pool, dir string) error {
	var restricted bool
	if err := db.QueryRow(ctx, `select not (rolsuper or rolcreaterole or rolcreatedb or rolreplication or rolbypassrls)
		and not exists (select from pg_auth_members membership where membership.member=role.oid)
		and not has_database_privilege(current_user,current_database(),'CREATE')
		and not exists (select from pg_namespace namespace where namespace.nspname not like 'pg\_%' and has_schema_privilege(current_user,namespace.oid,'CREATE'))
		from pg_roles role where rolname=current_user and current_user=session_user`).Scan(&restricted); err != nil {
		return fmt.Errorf("cannot check database runtime permissions: %w", err)
	}
	if !restricted {
		return errors.New("database runtime role has administrative privileges")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, `select version from public.schema_migrations`)
	if err != nil {
		return fmt.Errorf("read database migration history: %w", err)
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	applied := make(map[string]bool, len(versions))
	for _, version := range versions {
		applied[version] = true
	}
	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".up.sql") && !applied[strings.TrimSuffix(file.Name(), ".up.sql")] {
			return fmt.Errorf("pending database migration %s; run the migration job", file.Name())
		}
	}
	return nil
}
