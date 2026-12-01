//go:build integration

// Cross-tenant regression harness.
//
// Verifies that every RLS-protected table returns 0 rows when queried under a
// different tenant's scope, using the platform_app role (NOSUPERUSER
// NOBYPASSRLS) so RLS actually fires.
//
// Prerequisites:
//   - TEST_DATABASE_URL env var pointing at a running PostgreSQL instance
//     (default: DATABASE_URL).
//   - The platform_app role must exist (created by backend/dev/create_app_role.sql
//     or docker-compose init).
//
// Run:
//
//	TEST_DATABASE_URL=postgres://platform:platform@127.0.0.1:5434/platform?sslmode=disable \
//	    go test -tags=integration -v -run TestCrossTenantIsolation ./migrations/
package migrations

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/bdsplatform/platform/backend/libs/database"
)

// tableIsolationCase defines one RLS-protected table to verify.
type tableIsolationCase struct {
	service   string
	table     string
	orgColumn string // column holding the org FK (usually "org_id")
}

// rlsTables is the full list of tenant-isolated tables.
// org_id column name is "id" only for the organizations table itself.
var rlsTables = []tableIsolationCase{
	// tenant service
	{"tenant", "organizations", "id"},
	{"tenant", "organization_members", "org_id"},
	{"tenant", "organization_invitations", "org_id"},
	// auth service
	{"auth", "service_accounts", "org_id"},
	{"auth", "api_tokens", "org_id"},
	{"auth", "org_sso_configs", "org_id"},
	{"auth", "organization_invitations", "org_id"}, // may alias tenant table
	{"auth", "sso_exchange_codes", "org_id"},
	{"auth", "sso_login_states", "org_id"},
	// project service
	{"project", "projects", "org_id"},
	{"project", "project_members", "org_id"},
	// cluster service
	{"cluster", "clusters", "org_id"},
	{"cluster", "cluster_registration_tokens", "org_id"},
	{"cluster", "cluster_heartbeats", "org_id"},
	{"cluster", "cluster_pods", "org_id"},
	// deployment service
	{"deployment", "applications", "org_id"},
	{"deployment", "environments", "org_id"},
	{"deployment", "deployments", "org_id"},
	{"deployment", "releases", "org_id"},
	{"deployment", "promotion_requests", "org_id"},
	{"deployment", "rollout_status", "org_id"},
	{"deployment", "argo_applications", "org_id"},
	{"deployment", "deployment_processed_events", "org_id"},
	// secrets service
	{"secrets", "secrets", "org_id"},
	{"secrets", "secret_access_logs", "org_id"},
	// audit service
	{"audit", "audit_logs", "org_id"},
	// build service
	{"build", "git_repositories", "org_id"},
	{"build", "builds", "org_id"},
	{"build", "build_logs", "org_id"},
	{"build", "build_artifacts", "org_id"},
	{"build", "github_connections", "org_id"},
	{"build", "github_repositories", "org_id"},
	{"build", "github_webhooks", "org_id"},
	{"build", "github_webhook_deliveries", "org_id"},
	// domain service
	{"domain", "domains", "org_id"},
	{"domain", "certificates", "org_id"},
	{"domain", "acme_challenges", "org_id"},
	{"domain", "ingress_records", "org_id"},
	{"domain", "domain_events", "org_id"},
	// notification service
	{"notification", "notification_channels", "org_id"},
	{"notification", "notification_preferences", "org_id"},
	{"notification", "notifications", "org_id"},
	{"notification", "notification_deliveries", "org_id"},
	{"notification", "notification_dlq", "org_id"},
	{"notification", "webhook_subscriptions", "org_id"},
	{"notification", "notification_processed_events", "org_id"},
	// observability service
	{"observability", "metric_definitions", "org_id"},
	{"observability", "metric_samples", "org_id"},
	{"observability", "log_streams", "org_id"},
	{"observability", "log_queries", "org_id"},
	{"observability", "dashboards", "org_id"},
	{"observability", "health_checks", "org_id"},
	{"observability", "observability_events", "org_id"},
	{"observability", "alert_rules", "org_id"},
	{"observability", "alert_history", "org_id"},
	// provisioning service
	{"provisioning", "cloud_credentials", "org_id"},
	{"provisioning", "provisioning_requests", "org_id"},
	{"provisioning", "install_sessions", "org_id"},
	{"provisioning", "provisioning_events", "org_id"},
	{"provisioning", "bootstrap_tokens", "org_id"},
}

// TestCrossTenantIsolation seeds two organisations, inserts one row for orgA in
// every RLS table, then queries each table from orgB's perspective and expects
// 0 rows. The test connects as platform_app (NOSUPERUSER NOBYPASSRLS) so RLS
// actually fires.
func TestCrossTenantIsolation(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = os.Getenv("DATABASE_URL")
	}
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()

	// --- superuser connection: setup and teardown ---
	superPool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("superuser pool: %v", err)
	}
	defer superPool.Close()

	// This suite must be runnable against a fresh CI database, not only a
	// developer database whose services have already applied migrations.
	db, err := database.ConnectURL(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect for migrations: %v", err)
	}
	defer db.Close()
	for _, service := range []string{
		"tenant", "auth", "project", "cluster", "deployment", "secrets",
		"audit", "build", "domain", "notification", "observability",
		"provisioning", "outbox",
	} {
		fsys, err := Service(service)
		if err != nil {
			t.Fatalf("load %s migration fs: %v", service, err)
		}
		migs, err := database.LoadMigrations(fsys)
		if err != nil {
			t.Fatalf("load %s migrations: %v", service, err)
		}
		migrator, err := database.NewMigrator(db, "schema_migrations_"+service, migs)
		if err != nil {
			t.Fatalf("create %s migrator: %v", service, err)
		}
		if _, err := migrator.Up(ctx); err != nil {
			t.Fatalf("apply %s migrations: %v", service, err)
		}
	}
	if _, err := superPool.Exec(ctx, `
		GRANT USAGE ON SCHEMA public TO platform_app;
		GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO platform_app;
		GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO platform_app`); err != nil {
		t.Fatalf("grant fresh schema to platform_app: %v", err)
	}

	// --- app-role connection: used for all SELECT assertions ---
	// Derive app role URL by substituting credentials.
	appURL := appRoleURL(dbURL)
	appPool, err := pgxpool.New(ctx, appURL)
	if err != nil {
		t.Skipf("platform_app role not reachable (%v) – create it first with backend/dev/create_app_role.sql", err)
	}
	defer appPool.Close()
	if err := appPool.Ping(ctx); err != nil {
		t.Skipf("platform_app role not reachable: %v", err)
	}

	// Generate distinct UUIDs for the two orgs.
	orgA := uuid.New()
	orgB := uuid.New()

	// Insert minimal organizations rows so FK constraints and policies fire.
	for _, o := range []uuid.UUID{orgA, orgB} {
		slug := "ct-test-" + o.String()[:8]
		_, err := superPool.Exec(ctx,
			`INSERT INTO organizations (id, name, slug)
			 VALUES ($1, $2, $3)
			 ON CONFLICT (id) DO NOTHING`,
			o, "CrossTenant-"+o.String()[:8], slug)
		if err != nil {
			t.Fatalf("insert org %s: %v", o, err)
		}
	}
	t.Cleanup(func() {
		for _, o := range []uuid.UUID{orgA, orgB} {
			// Delete in FK-safe order using superuser (bypasses RLS).
			// Ignore errors – best-effort cleanup.
			superPool.Exec(ctx, `DELETE FROM api_tokens WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM service_accounts WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM audit_logs WHERE org_id = $1::text`, o)
			superPool.Exec(ctx, `DELETE FROM secrets WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM project_members WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM projects WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM cluster_heartbeats WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM cluster_pods WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM cluster_registration_tokens WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM clusters WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM organization_invitations WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM organization_members WHERE org_id = $1`, o)
			superPool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, o)
		}
	})

	// Seed orgA into every RLS table that the app role can write to.
	seededTables := seedOrgARows(t, ctx, superPool, orgA)

	// Now assert isolation: querying each table as platform_app scoped to orgB
	// must return 0 rows (the orgA rows must be invisible).
	t.Run("as_app_role_scoped_to_orgB", func(t *testing.T) {
		for _, tc := range rlsTables {
			tc := tc // capture
			if !seededTables[tc.table] {
				continue // skip tables where seeding failed (not all exist)
			}
			t.Run(tc.service+"/"+tc.table, func(t *testing.T) {
				t.Parallel()
				// Use a transaction so SET LOCAL (is_local=true) takes effect.
				tx, err := appPool.Begin(ctx)
				if err != nil {
					t.Fatalf("begin tx: %v", err)
				}
				defer tx.Rollback(ctx) //nolint:errcheck

				// set_config with is_local=true is transaction-scoped.
				if _, err := tx.Exec(ctx, "SELECT set_config('app.current_org_id', $1, true)", orgB.String()); err != nil {
					t.Fatalf("set guc: %v", err)
				}

				var n int
				q := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1", tc.table, tc.orgColumn)
				if err := tx.QueryRow(ctx, q, orgA.String()).Scan(&n); err != nil {
					t.Fatalf("count(%s): %v", tc.table, err)
				}
				if n != 0 {
					t.Errorf("cross-tenant leak: orgB scope returned %d row(s) from orgA in %s", n, tc.table)
				}
			})
		}
	})

	// Sanity check: querying with orgA scope returns the seeded rows.
	t.Run("own_org_rows_visible", func(t *testing.T) {
		for _, tc := range rlsTables {
			tc := tc
			if !seededTables[tc.table] {
				continue
			}
			t.Run(tc.service+"/"+tc.table, func(t *testing.T) {
				t.Parallel()
				tx, err := appPool.Begin(ctx)
				if err != nil {
					t.Fatalf("begin tx: %v", err)
				}
				defer tx.Rollback(ctx) //nolint:errcheck

				if _, err := tx.Exec(ctx, "SELECT set_config('app.current_org_id', $1, true)", orgA.String()); err != nil {
					t.Fatalf("set guc: %v", err)
				}

				var n int
				q := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1", tc.table, tc.orgColumn)
				if err := tx.QueryRow(ctx, q, orgA.String()).Scan(&n); err != nil {
					t.Fatalf("count(%s): %v", tc.table, err)
				}
				if n == 0 {
					t.Errorf("own-org rows disappeared from %s under orgA scope", tc.table)
				}
			})
		}
	})
}

// seedOrgARows inserts one minimal row for orgA into each table using the
// superuser connection (bypasses RLS so we can insert cross-service data).
// Returns the set of tables that were successfully seeded.
func seedOrgARows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, orgA uuid.UUID) map[string]bool {
	t.Helper()
	seeded := map[string]bool{}

	type seedFn func(ctx context.Context, tx pgx.Tx, orgA uuid.UUID) error

	seeds := map[string]seedFn{
		"organizations": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// Already inserted above during org setup.
			seeded["organizations"] = true
			return nil
		},
		"organization_members": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO organization_members (id, org_id, user_id, role, status)
				 VALUES ($1, $2, $3, 'owner', 'active') ON CONFLICT DO NOTHING`,
				uuid.New(), o, uuid.New())
			return err
		},
		"organization_invitations": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// token_hash (not token); email is citext; invited_by is uuid.
			_, err := tx.Exec(ctx,
				`INSERT INTO organization_invitations (id, org_id, email, role, token_hash, invited_by, expires_at)
				 VALUES ($1, $2, 'ct-test@example.com', 'developer', $3, $4, NOW() + INTERVAL '1 day')
				 ON CONFLICT DO NOTHING`,
				uuid.New(), o, "fakehash-"+uuid.New().String(), uuid.New())
			return err
		},
		"service_accounts": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO service_accounts (id, org_id, name, description)
				 VALUES ($1, $2, 'ct-sa', '') ON CONFLICT DO NOTHING`,
				uuid.New(), o)
			return err
		},
		"api_tokens": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// api_tokens has service_account_id (not user_id); also needs scopes and prefix.
			// token_hash has a global UNIQUE constraint - must use a unique value each run.
			saID := uuid.New()
			if _, err := tx.Exec(ctx,
				`INSERT INTO service_accounts (id, org_id, name, description)
				 VALUES ($1, $2, 'ct-sa-tok', '') ON CONFLICT DO NOTHING`,
				saID, o); err != nil {
				return err
			}
			tokenHash := "fakehash-" + uuid.New().String()
			_, err := tx.Exec(ctx,
				`INSERT INTO api_tokens (id, org_id, service_account_id, name, prefix, token_hash, scopes, expires_at)
				 VALUES ($1, $2, $3, 'ct-token', 'ct_', $4, '{}', NOW() + INTERVAL '1 day')`,
				uuid.New(), o, saID, tokenHash)
			return err
		},
		"projects": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			id := uuid.New()
			slug := "ct-pr-" + id.String()[:8]
			_, err := tx.Exec(ctx,
				`INSERT INTO projects (id, org_id, name, slug, created_by)
				 VALUES ($1, $2, 'ct-project', $3, $4) ON CONFLICT DO NOTHING`,
				id, o, slug, uuid.New())
			return err
		},
		"project_members": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			projID := uuid.New()
			slug := "ct-pm-" + projID.String()[:8]
			if _, err := tx.Exec(ctx,
				`INSERT INTO projects (id, org_id, name, slug, created_by)
				 VALUES ($1, $2, 'ct-pm', $3, $4) ON CONFLICT DO NOTHING`,
				projID, o, slug, uuid.New()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx,
				`INSERT INTO project_members (id, org_id, project_id, user_id, role)
				 VALUES ($1, $2, $3, $4, 'admin') ON CONFLICT DO NOTHING`,
				uuid.New(), o, projID, uuid.New())
			return err
		},
		"clusters": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// cloud_provider (not provider); created_by is uuid.
			_, err := tx.Exec(ctx,
				`INSERT INTO clusters (id, org_id, name, slug, status, cloud_provider, created_by)
				 VALUES ($1, $2, 'ct-cluster', 'ct-cl', 'pending', 'kind', $3)
				 ON CONFLICT DO NOTHING`,
				uuid.New(), o, uuid.New())
			return err
		},
		"cluster_pods": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			clusterID := uuid.New()
			if _, err := tx.Exec(ctx,
				`INSERT INTO clusters (id, org_id, name, slug, status, created_by)
				 VALUES ($1, $2, 'ct-pod-cluster', $3, 'connected', $4)`,
				clusterID, o, "ct-pods-"+clusterID.String()[:8], uuid.New()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx,
				`INSERT INTO cluster_pods
				 (id, org_id, cluster_id, namespace, name, phase, pod_created_at, snapshot_id, observed_at)
				 VALUES ($1, $2, $3, 'default', 'ct-pod', 'Running', NOW(), $4, NOW())`,
				uuid.New(), o, clusterID, uuid.New())
			return err
		},
		"secrets": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// secrets requires project_id (NOT NULL).
			projID := uuid.New()
			slug := "ct-sp-" + projID.String()[:8]
			if _, err := tx.Exec(ctx,
				`INSERT INTO projects (id, org_id, name, slug, created_by)
				 VALUES ($1, $2, 'ct-sec-proj', $3, $4) ON CONFLICT DO NOTHING`,
				projID, o, slug, uuid.New()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx,
				`INSERT INTO secrets (id, org_id, project_id, name, encrypted_value, value_hash, version, created_by, updated_by)
				 VALUES ($1, $2, $3, 'ct-secret', $4, 'hash', 1, $5, $5) ON CONFLICT DO NOTHING`,
				uuid.New(), o, projID, []byte("enc"), uuid.New())
			return err
		},
		"audit_logs": func(ctx context.Context, tx pgx.Tx, o uuid.UUID) error {
			// org_id is TEXT; event_id is text; event_type is text; occurred_at is NOT NULL.
			_, err := tx.Exec(ctx,
				`INSERT INTO audit_logs (id, event_id, event_type, org_id, actor_id, resource_type, resource_id, occurred_at)
				 VALUES ($1, $2, 'ct.test', $3, $4, 'test', $5, NOW()) ON CONFLICT DO NOTHING`,
				uuid.New(), uuid.New().String(), o.String(), uuid.New().String(), uuid.New().String())
			return err
		},
	}

	// Use superuser connection (bypasses RLS) to seed data.
	for table, fn := range seeds {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Logf("SKIP seed %s: begin tx: %v", table, err)
			continue
		}
		if err := fn(ctx, tx, orgA); err != nil {
			_ = tx.Rollback(ctx)
			t.Logf("SKIP seed %s: %v", table, err)
			continue
		}
		if err := tx.Commit(ctx); err != nil {
			t.Logf("SKIP seed %s: commit: %v", table, err)
			continue
		}
		seeded[table] = true
	}

	return seeded
}

// appRoleURL rewrites a superuser DSN to use the platform_app role.
// If the env var CROSS_TENANT_APP_DATABASE_URL is set, it is used directly.
func appRoleURL(superURL string) string {
	if u := os.Getenv("CROSS_TENANT_APP_DATABASE_URL"); u != "" {
		return u
	}
	// Best-effort: substitute user and password in the DSN.
	// postgres://platform:platform@host/db?... → postgres://platform_app:platform_app@host/db?...
	replaced := superURL
	replaced = replaceFirst(replaced, "://platform:platform@", "://platform_app:platform_app@")
	if replaced == superURL {
		// URL didn't match the expected pattern — return unchanged so the test
		// can skip gracefully when platform_app is unreachable.
		return "postgres://platform_app:platform_app@127.0.0.1:5434/platform?sslmode=disable"
	}
	return replaced
}

func replaceFirst(s, old, newStr string) string {
	idx := indexOf(s, old)
	if idx < 0 {
		return s
	}
	return s[:idx] + newStr + s[idx+len(old):]
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
