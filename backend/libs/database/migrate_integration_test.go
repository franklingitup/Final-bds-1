package database

import (
	"context"
	"os"
	"sync"
	"testing"
	"testing/fstest"
)

// testMigrations returns a tiny, self-contained migration set: one table
// create plus one idempotent ALTER ... ADD COLUMN IF NOT EXISTS, exercising
// the same DDL shapes the real backend/migrations/*.up.sql files use.
func testMigrations() fstest.MapFS {
	return fstest.MapFS{
		"0001_init.up.sql": {Data: []byte(
			"CREATE TABLE IF NOT EXISTS migrate_regression_probe (\n" +
				"    id BIGINT PRIMARY KEY,\n" +
				"    name TEXT NOT NULL\n" +
				");",
		)},
		"0001_init.down.sql": {Data: []byte("DROP TABLE IF EXISTS migrate_regression_probe;")},
		"0002_add_column.up.sql": {Data: []byte(
			"ALTER TABLE migrate_regression_probe ADD COLUMN IF NOT EXISTS note TEXT;",
		)},
		"0002_add_column.down.sql": {Data: []byte(
			"ALTER TABLE migrate_regression_probe DROP COLUMN IF EXISTS note;",
		)},
	}
}

func connectTestDB(t *testing.T) *DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := ConnectURL(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// TestMigrator_UpIsIdempotent guards against a regression where re-running Up
// against an already-migrated database applies migrations twice (which would
// error on non-idempotent DDL, or double-count rows/side effects on
// idempotent DDL). This is the baseline guarantee the "every migration is
// idempotent" fix in backend/migrations/*.up.sql depends on.
func TestMigrator_UpIsIdempotent(t *testing.T) {
	db := connectTestDB(t)
	ctx := context.Background()
	table := "schema_migrations_regression_probe"
	_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS migrate_regression_probe")
	_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	t.Cleanup(func() {
		_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS migrate_regression_probe")
		_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	})

	migs, err := LoadMigrations(testMigrations())
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	m, err := NewMigrator(db, table, migs)
	if err != nil {
		t.Fatalf("new migrator: %v", err)
	}

	applied, err := m.Up(ctx)
	if err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if applied != 2 {
		t.Fatalf("first Up applied = %d, want 2", applied)
	}

	// Re-running Up against an already-migrated database must be a no-op,
	// not an error, and must not re-run any migration's SQL.
	applied, err = m.Up(ctx)
	if err != nil {
		t.Fatalf("second Up (idempotency check): %v", err)
	}
	if applied != 0 {
		t.Fatalf("second Up applied = %d, want 0 (migrations should already be marked applied)", applied)
	}

	version, err := m.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if version != 2 {
		t.Fatalf("version = %d, want 2", version)
	}
}

// TestMigrator_UpIsSafeUnderConcurrentStartup guards against the exact failure
// mode multiple replicas of the same service hitting Up() at process startup
// used to be exposed to: two processes race to CREATE TABLE / ALTER TABLE at
// the same time against a schema neither has migrated yet. Before the
// pg_advisory_lock added to Migrator.Up, this could error (duplicate_object /
// duplicate_column) or, worse, both processes could insert conflicting rows
// into the tracking table. With the lock, exactly one of N concurrent Up()
// calls does the real work and the applied-migration count across all calls
// sums to exactly len(migrations).
func TestMigrator_UpIsSafeUnderConcurrentStartup(t *testing.T) {
	db := connectTestDB(t)
	ctx := context.Background()
	table := "schema_migrations_regression_probe_concurrent"
	_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS migrate_regression_probe")
	_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	t.Cleanup(func() {
		_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS migrate_regression_probe")
		_, _ = db.Pool.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	})

	migs, err := LoadMigrations(testMigrations())
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}

	const concurrency = 8
	errs := make([]error, concurrency)
	counts := make([]int, concurrency)
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Each "instance" gets its own Migrator (mirroring separate
			// service replicas each constructing their own at startup) but
			// they all target the same tracking table and database.
			m, err := NewMigrator(db, table, migs)
			if err != nil {
				errs[i] = err
				return
			}
			counts[i], errs[i] = m.Up(ctx)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Up() #%d failed: %v", i, err)
		}
	}
	total := 0
	for _, c := range counts {
		total += c
	}
	if total != len(migs) {
		t.Fatalf("sum of applied-migration counts across %d concurrent Up() calls = %d, want %d (exactly one caller should have applied all migrations; the rest should see them already applied)",
			concurrency, total, len(migs))
	}

	m, err := NewMigrator(db, table, migs)
	if err != nil {
		t.Fatalf("new migrator: %v", err)
	}
	version, err := m.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if version != int64(len(migs)) {
		t.Fatalf("final version = %d, want %d", version, len(migs))
	}
}
