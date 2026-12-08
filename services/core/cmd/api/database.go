package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/store"
)

func prepareDatabase(ctx context.Context, db *pgxpool.Pool, migrationsDir string, external, migrateOnly bool) error {
	if external && !migrateOnly {
		return store.CheckRuntimeDatabase(ctx, db, migrationsDir)
	}
	if err := store.Migrate(ctx, db, migrationsDir); err != nil {
		return err
	}
	if external {
		_, err := db.Exec(ctx, `revoke insert,update,delete on table public.schema_migrations from repet_runtime`)
		return err
	}
	return nil
}
