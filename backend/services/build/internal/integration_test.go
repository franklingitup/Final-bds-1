//go:build integration

package build

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/config"
	"github.com/bdsplatform/platform/backend/libs/database"
	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
	"github.com/bdsplatform/platform/backend/migrations"
)

// codeOf extracts the string code from an *apperrors.Error.
func codeOf(err error) string {
	return string(apperrors.From(err).Code)
}

// alwaysOwner grants every user org-owner access.
type alwaysOwner struct{}

func (alwaysOwner) GetOrgMember(_ context.Context, userID string) (*authz.OrgMember, error) {
	return &authz.OrgMember{UserID: userID, Role: authz.OrgOwner, Status: "active"}, nil
}

type alwaysProjectAdmin struct{}

func (alwaysProjectAdmin) GetProjectMember(_ context.Context, projectID, userID string) (*authz.ProjectMember, error) {
	return &authz.ProjectMember{UserID: userID, ProjectID: projectID, Role: authz.ProjectAdmin}, nil
}

func testDB(t *testing.T) *database.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	cfg := config.Config{}
	cfg.Database.URL = dsn
	cfg.Database.MaxConns = 10
	cfg.Database.MinConns = 1

	ctx := context.Background()
	db, err := database.Connect(ctx, cfg)
	require.NoError(t, err)

	// Apply migrations for dependencies + build.
	for _, service := range []string{"tenant", "project", "build", "outbox"} {
		fsys, err := migrations.Service(service)
		require.NoError(t, err)
		migs, err := database.LoadMigrations(fsys)
		require.NoError(t, err)
		migrator, err := database.NewMigrator(db, "schema_migrations_"+service, migs)
		require.NoError(t, err)
		_, err = migrator.Up(ctx)
		require.NoError(t, err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		db.Conn(ctx).Exec(ctx, `DELETE FROM builds WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'build-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM repositories WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'build-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM organizations WHERE name LIKE 'build-integ-%'`)
		db.Close()
	})

	return db
}

func buildTestService(t *testing.T, db *database.DB, maxActive int) (*Service, string, string) {
	t.Helper()
	ctx := context.Background()

	// Seed org + project
	orgID := uuid.NewString()
	projectID := uuid.NewString()
	userID := uuid.NewString()

	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgID, "build-integ-"+orgID[:8], "build-integ-"+orgID[:8])
	require.NoError(t, err)

	_, err = db.Conn(ctx).Exec(ctx,
		`INSERT INTO projects(id, org_id, name, slug) VALUES($1,$2,$3,$4)`,
		projectID, orgID, "proj-build", "proj-build")
	require.NoError(t, err)

	svc := NewService(Deps{
		Repositories:          NewRepositoryStore(db),
		Builds:                NewBuildStore(db),
		BuildLogs:             NewBuildLogStore(db),
		BuildArtifacts:        NewBuildArtifactStore(db),
		BuildQueue:            NewBuildQueueStore(db),
		OrgMembers:            alwaysOwner{},
		ProjectMembers:        alwaysProjectAdmin{},
		Outbox:                testOutbox{},
		Tenant:                db,
		Logger:                slog.Default(),
		Now:                   time.Now,
		MaxActiveBuildsPerOrg: maxActive,
	})

	return svc, orgID, userID
}

// ----------------------------------------------------------------------------
// Repository CRUD
// ----------------------------------------------------------------------------

func TestIntegration_Repository_CRUD(t *testing.T) {
	db := testDB(t)
	svc, orgID, userID := buildTestService(t, db, 0)
	ctx := context.Background()

	// Need a project ID in this org
	projectID := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO projects(id, org_id, name, slug) VALUES($1,$2,'repotest','repotest')`,
		projectID, orgID)
	require.NoError(t, err)

	// Create
	repo, err := svc.CreateRepository(ctx, orgID, projectID, userID, CreateRepositoryRequest{
		ProjectID: projectID,
		Name:      "my-repo",
		URL:       "https://github.com/example/app.git",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, repo.ID)
	assert.Equal(t, "my-repo", repo.Name)

	// Get by ID
	got, err := svc.GetRepository(ctx, orgID, userID, repo.ID)
	require.NoError(t, err)
	assert.Equal(t, repo.ID, got.ID)

	// List
	page, err := svc.ListRepositories(ctx, orgID, userID, projectID, database.PageRequest{Limit: 10})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(page.Items), 1)

	// Delete
	err = svc.DeleteRepository(ctx, orgID, userID, repo.ID)
	require.NoError(t, err)

	// Verify deleted
	_, err = svc.GetRepository(ctx, orgID, userID, repo.ID)
	assert.True(t, database.IsNotFound(err))
}

// ----------------------------------------------------------------------------
// Build queue cap
// ----------------------------------------------------------------------------

func TestIntegration_Build_QueueCap(t *testing.T) {
	db := testDB(t)
	svc, orgID, userID := buildTestService(t, db, 2) // cap = 2
	ctx := context.Background()

	projectID := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO projects(id, org_id, name, slug) VALUES($1,$2,'captest','captest')`,
		projectID, orgID)
	require.NoError(t, err)

	// Create a repo to use as the build source (avoids SSRF DNS check)
	repo, err := svc.CreateRepository(ctx, orgID, projectID, userID, CreateRepositoryRequest{
		ProjectID: projectID, Name: "cap-repo", URL: "https://github.com/example/cap.git",
	})
	require.NoError(t, err)

	mkBuild := func() (*Build, error) {
		return svc.CreateBuild(ctx, orgID, userID, CreateBuildRequest{
			RepositoryID:   &repo.ID,
			TargetImage:    "localhost:5000/cap",
			TargetRegistry: "localhost:5000",
		})
	}

	b1, err1 := mkBuild()
	require.NoError(t, err1)
	require.NotNil(t, b1, "first build should succeed")

	b2, err2 := mkBuild()
	require.NoError(t, err2)
	require.NotNil(t, b2, "second build should succeed")

	// Third build should be rejected (cap=2)
	_, err3 := mkBuild()
	require.Error(t, err3, "third build should be rejected by queue cap")
	assert.Equal(t, "RATE_LIMITED", codeOf(err3))
}

// ----------------------------------------------------------------------------
// Cross-tenant: org A cannot read org B's repositories
// ----------------------------------------------------------------------------

func TestIntegration_CrossTenant_Repository(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	orgA := uuid.NewString()
	orgB := uuid.NewString()
	user := uuid.NewString()

	for _, org := range []string{orgA, orgB} {
		_, err := db.Conn(ctx).Exec(ctx,
			`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
			org, "build-integ-"+org[:8], "build-integ-"+org[:8])
		require.NoError(t, err)
	}

	svc, _, _ := buildTestService(t, db, 0)
	svc2, _, _ := buildTestService(t, db, 0) // second service shares same DB

	projectA := uuid.NewString()
	_, _ = db.Conn(ctx).Exec(ctx,
		`INSERT INTO projects(id, org_id, name, slug) VALUES($1,$2,'pa','pa')`, projectA, orgA)

	// Create a repo in org A
	repoA, err := svc.CreateRepository(ctx, orgA, projectA, user, CreateRepositoryRequest{
		ProjectID: projectA,
		Name:      "repo-a",
		URL:       "https://github.com/a/app.git",
	})
	require.NoError(t, err)

	// Org B cannot see org A's repo
	projectB := uuid.NewString()
	_, _ = db.Conn(ctx).Exec(ctx,
		`INSERT INTO projects(id, org_id, name, slug) VALUES($1,$2,'pb','pb')`, projectB, orgB)

	_ = svc2 // suppress unused
	_, err = svc.GetRepository(ctx, orgB, user, repoA.ID)
	assert.True(t, database.IsNotFound(err), "org B must not see org A repo")
}

