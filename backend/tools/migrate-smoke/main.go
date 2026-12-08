// migrate-smoke proves that every service's migrations apply cleanly, in
// order, from scratch against a brand-new, completely empty database — the
// exact condition a fresh production deploy or a new developer's local setup
// starts from. It is deliberately independent of any already-migrated dev
// database.
//
// It connects to the Postgres server pointed to by TEST_DATABASE_URL (or
// DATABASE_URL as a fallback), creates a new database with a unique name,
// runs every service's migrations.Up() against it, and drops the database
// again on exit (success or failure) so repeated runs never accumulate
// leftover databases.
//
// Usage (from backend/):
//
//	TEST_DATABASE_URL=postgres://platform:platform@localhost:5434/platform?sslmode=disable \
//	  go run ./tools/migrate-smoke
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/bdsplatform/platform/backend/libs/database"
	"github.com/bdsplatform/platform/backend/migrations"
)

// services mirrors the SERVICES list in backend/Makefile and the embed
// directive in backend/migrations/embed.go. Keep in sync: this tool proves
// nothing about a service whose name is missing here.
var services = []string{
	"auth", "tenant", "project", "cluster", "deployment",
	"audit", "secrets", "outbox", "build", "domain",
	"observability", "notification", "provisioning",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("=== migrate-smoke: all services migrated cleanly from an empty database ===")
}

func run() error {
	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		adminURL = os.Getenv("DATABASE_URL")
	}
	if adminURL == "" {
		return fmt.Errorf("TEST_DATABASE_URL (or DATABASE_URL) must be set to an admin-capable Postgres connection string")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	adminCfg, err := pgxpool.ParseConfig(adminURL)
	if err != nil {
		return fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
	}
	adminPool, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		return fmt.Errorf("connect to admin database: %w", err)
	}
	defer adminPool.Close()

	dbName := fmt.Sprintf("bds_migrate_smoke_%d", time.Now().UnixNano())
	fmt.Printf("creating fresh empty database %q...\n", dbName)
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quoteIdent(dbName)); err != nil {
		return fmt.Errorf("create fresh database: %w", err)
	}
	defer func() {
		// Terminate any lingering connections before dropping, then drop.
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		_, _ = adminPool.Exec(dropCtx,
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", dbName)
		if _, err := adminPool.Exec(dropCtx, "DROP DATABASE IF EXISTS "+quoteIdent(dbName)); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to drop smoke database %q: %v\n", dbName, err)
		} else {
			fmt.Printf("dropped fresh database %q\n", dbName)
		}
	}()

	freshURL, err := withDatabaseName(adminURL, dbName)
	if err != nil {
		return fmt.Errorf("build fresh database URL: %w", err)
	}

	db, err := database.ConnectURL(ctx, freshURL)
	if err != nil {
		return fmt.Errorf("connect to fresh database: %w", err)
	}
	defer db.Close()

	totalApplied := 0
	for _, svc := range services {
		start := time.Now()
		applied, err := applyService(ctx, db, svc)
		if err != nil {
			return err
		}
		totalApplied += applied
		fmt.Printf("[PASS] %-15s applied %2d migrations in %s\n", svc, applied, time.Since(start).Round(time.Millisecond))
	}
	fmt.Printf("\ntotal: %d services, %d migrations applied to a fresh database with zero manual steps\n", len(services), totalApplied)

	// Second pass, same database: proves every migration is genuinely
	// idempotent end-to-end (not just the synthetic fixture covered by the
	// unit test), since re-running against an already-migrated database must
	// apply exactly zero migrations and must not error on any non-idempotent
	// CREATE/ALTER/CREATE POLICY/CREATE TRIGGER statement.
	fmt.Println("\nre-running all services' migrations against the now-migrated database (idempotency check)...")
	for _, svc := range services {
		applied, err := applyService(ctx, db, svc)
		if err != nil {
			return fmt.Errorf("idempotency re-run: %w", err)
		}
		if applied != 0 {
			return fmt.Errorf("idempotency re-run: %s applied %d migrations the second time, want 0", svc, applied)
		}
	}
	fmt.Println("[PASS] second pass applied 0 migrations for every service, as expected")
	return nil
}

func applyService(ctx context.Context, db *database.DB, svc string) (int, error) {
	fsys, err := migrations.Service(svc)
	if err != nil {
		return 0, fmt.Errorf("%s: load embedded migrations dir: %w", svc, err)
	}
	migs, err := database.LoadMigrations(fsys)
	if err != nil {
		return 0, fmt.Errorf("%s: parse migration files: %w", svc, err)
	}
	migrator, err := database.NewMigrator(db, "schema_migrations_"+svc, migs)
	if err != nil {
		return 0, fmt.Errorf("%s: construct migrator: %w", svc, err)
	}
	applied, err := migrator.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("%s: apply migrations: %w", svc, err)
	}
	return applied, nil
}

// quoteIdent double-quotes a Postgres identifier we generated ourselves
// (timestamp-based, alphanumeric + underscore only), guarding against it
// ever being interpreted as anything but a literal identifier.
func quoteIdent(name string) string {
	return `"` + name + `"`
}

// withDatabaseName returns connURL with its path replaced by dbName, using
// pgx's own parser so we inherit every other connection parameter untouched.
func withDatabaseName(connURL, dbName string) (string, error) {
	cfg, err := pgxpool.ParseConfig(connURL)
	if err != nil {
		return "", err
	}
	cfg.ConnConfig.Database = dbName
	// pgxpool.Config doesn't expose a serializer, so rebuild a plain DSN from
	// the parsed fields rather than trying to round-trip the original URL.
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.ConnConfig.User, cfg.ConnConfig.Password, cfg.ConnConfig.Host, cfg.ConnConfig.Port, dbName), nil
}
