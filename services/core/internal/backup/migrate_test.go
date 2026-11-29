package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestMigrationConfigOverridesDatabaseWithoutConnecting(t *testing.T) {
	for _, dsn := range []string{
		"postgres://test:synthetic@localhost/production?sslmode=disable",
		"host=localhost user=test password=synthetic dbname=production sslmode=disable",
	} {
		cfg, err := migrationConfig("repet_restore_test_123", env(map[string]string{"DATABASE_URL": dsn}))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ConnConfig.Database != "repet_restore_test_123" || cfg.ConnConfig.RuntimeParams["search_path"] != "public" || cfg.AfterConnect == nil {
			t.Fatal("target identity not enforced")
		}
	}
	secretFile := filepath.Join(t.TempDir(), "database-url")
	writeTestFile(t, secretFile, []byte("postgres://test:synthetic@localhost/production?sslmode=disable\n"))
	cfg, err := migrationConfig("repet_restore_from_file", env(map[string]string{"DATABASE_URL_FILE": secretFile}))
	if err != nil || cfg.ConnConfig.Database != "repet_restore_from_file" {
		t.Fatalf("secret file configuration: %v", err)
	}
}

func TestMigrationConfigRejectsUnsafeNamesAndSecretsInErrors(t *testing.T) {
	for _, name := range []string{"", "production", "postgres", "repet_restore_", "REPET_RESTORE_a", "repet_restore_a-b", "repet_restore_a/b", "repet_restore_a\n", "repet_restore_имя", "repet_restore_a;drop database production", "repet_restore_" + strings.Repeat("a", 60)} {
		if _, err := migrationConfig(name, env(nil)); err == nil {
			t.Errorf("accepted unsafe database name %q", name)
		}
	}
	secretFile := filepath.Join(t.TempDir(), "synthetic-secret")
	writeTestFile(t, secretFile, []byte(strings.Repeat("s", (64<<10)+1)))
	for _, values := range []map[string]string{
		{},
		{"DATABASE_URL": "postgres://user:synthetic-sensitive@localhost/db?port=bad"},
		{"DATABASE_URL": "synthetic-sensitive", "DATABASE_URL_FILE": secretFile},
		{"DATABASE_URL_FILE": "/nonexistent/synthetic-sensitive"},
		{"DATABASE_URL_FILE": secretFile},
	} {
		_, err := migrationConfig("repet_restore_test", env(values))
		if err == nil {
			t.Fatal("invalid configuration accepted")
		}
		if strings.Contains(err.Error(), "synthetic-sensitive") || strings.Contains(err.Error(), secretFile) {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}

func TestRejectUnknownMigrationVersions(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "0001_init.up.sql"), []byte("select 1"))
	writeTestFile(t, filepath.Join(dir, "0001_init.down.sql"), []byte("select 1"))
	writeTestFile(t, filepath.Join(dir, "0002_next.up.sql"), []byte("select 1"))
	known, err := knownMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateVersions(known, []string{"0001_init", "0002_next"}); err != nil {
		t.Fatal(err)
	}
	if err := validateVersions(known, []string{"0001_init"}); err != nil {
		t.Fatalf("known historical migration prefix rejected: %v", err)
	}
	for _, versions := range [][]string{nil, {"0002_next"}, {"0002_next", "9999_future"}} {
		if err := validateVersions(known, versions); err == nil {
			t.Errorf("accepted incomplete or empty history %q", versions)
		}
	}
	for _, version := range []string{"9999_future", "0001_other", "0001_init.up.sql", "", "../../unknown"} {
		if err := validateVersions(known, []string{version}); err == nil {
			t.Errorf("accepted migration version %q", version)
		}
	}
	if err := validateVersions(known, []string{"0001_init", "0001_init"}); err == nil {
		t.Fatal("duplicate migration versions could hide unknown versions behind the query limit")
	}
	if _, err := knownMigrations(t.TempDir()); err == nil {
		t.Fatal("empty migrations directory accepted")
	}
	writeTestFile(t, filepath.Join(dir, "malformed.up.sql"), nil)
	if _, err := knownMigrations(dir); err == nil {
		t.Fatal("malformed migration name accepted")
	}
	if err := os.Remove(filepath.Join(dir, "malformed.up.sql")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("0001_init.up.sql", filepath.Join(dir, "0003_link.up.sql")); err != nil {
		t.Fatal(err)
	}
	if _, err := knownMigrations(dir); err == nil {
		t.Fatal("symlink migration accepted")
	}
}
