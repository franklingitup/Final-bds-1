//go:build integration

package domain

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/config"
	"github.com/bdsplatform/platform/backend/libs/database"
	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
	"github.com/bdsplatform/platform/backend/libs/events"
	"github.com/bdsplatform/platform/backend/migrations"
)

// ----------------------------------------------------------------------------
// Test helpers
// ----------------------------------------------------------------------------

type domainAlwaysOwner struct{}

func (domainAlwaysOwner) GetOrgMember(_ context.Context, userID string) (*authz.OrgMember, error) {
	return &authz.OrgMember{UserID: userID, Role: authz.OrgOwner, Status: "active"}, nil
}

// stubDeploymentReader always returns a fake deployment for any ID.
type stubDeploymentReader struct{}

func (stubDeploymentReader) GetDeployment(_ context.Context, id string) (*DeploymentInfo, error) {
	return &DeploymentInfo{
		ID:          id,
		OrgID:       "any",
		ClusterID:   "cluster-1",
		ServiceName: "my-svc",
		ServicePort: 80,
		Namespace:   "default",
	}, nil
}

func domainTestDB(t *testing.T) *database.DB {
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

	for _, svc := range []string{"tenant", "deployment", "domain"} {
		fsys, err := migrations.Service(svc)
		require.NoError(t, err)
		migs, err := database.LoadMigrations(fsys)
		require.NoError(t, err)
		migrator, err := database.NewMigrator(db, "schema_migrations_"+svc, migs)
		require.NoError(t, err)
		_, err = migrator.Up(ctx)
		require.NoError(t, err)
	}

	t.Cleanup(func() {
		ctx := context.Background()
		db.Conn(ctx).Exec(ctx, `DELETE FROM domains WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'dom-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM organizations WHERE name LIKE 'dom-integ-%'`)
		db.Close()
	})

	return db
}

func domainTestService(t *testing.T, db *database.DB) (*Service, string, string) {
	t.Helper()
	ctx := context.Background()

	orgID := uuid.NewString()
	userID := uuid.NewString()

	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgID, "dom-integ-"+orgID[:8], "dom-integ-"+orgID[:8])
	require.NoError(t, err)

	// Domain service uses testOutbox pattern — no-op for integration tests
	svc := NewService(Deps{
		Domains:      NewDomainStore(db),
		Certificates: NewCertificateStore(db),
		Challenges:   NewACMEChallengeStore(db),
		Ingresses:    NewIngressStore(db),
		Events:       NewDomainEventStore(db),
		Deployments:  stubDeploymentReader{},
		OrgMembers:   domainAlwaysOwner{},
		Outbox:       domainTestOutbox{},
		Tenant:       db,
		// Encryptor nil — certificate operations not tested here
		Logger: slog.Default(),
	})

	return svc, orgID, userID
}

// domainTestOutbox is a no-op events.Outbox for domain integration tests.
type domainTestOutbox struct{}

func (domainTestOutbox) Enqueue(_ context.Context, _ events.Envelope) error         { return nil }
func (domainTestOutbox) FetchUnpublished(_ context.Context, _ int) ([]events.OutboxRecord, error) {
	return nil, nil
}
func (domainTestOutbox) MarkPublished(_ context.Context, _ []string) error { return nil }

// ----------------------------------------------------------------------------
// Domain CRUD
// ----------------------------------------------------------------------------

func TestIntegration_Domain_CRUD(t *testing.T) {
	db := domainTestDB(t)
	svc, orgID, userID := domainTestService(t, db)
	ctx := context.Background()

	deploymentID := uuid.NewString()

	// Create
	dom, err := svc.CreateDomain(ctx, orgID, userID, CreateDomainRequest{
		DeploymentID: deploymentID,
		Domain:       "example-" + orgID[:8] + ".com",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, dom.ID)
	assert.Equal(t, VerificationPending, dom.VerificationStatus)
	assert.Equal(t, StatusPending, dom.Status)

	// Get
	got, cert, err := svc.GetDomain(ctx, orgID, userID, dom.ID)
	require.NoError(t, err)
	assert.Equal(t, dom.ID, got.ID)
	assert.Nil(t, cert, "no certificate yet")

	// List
	page, err := svc.ListDomains(ctx, orgID, userID, database.PageRequest{Limit: 10})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(page.Items), 1)

	// Delete
	err = svc.DeleteDomain(ctx, orgID, userID, dom.ID)
	require.NoError(t, err)

	// Verify deleted
	_, _, err = svc.GetDomain(ctx, orgID, userID, dom.ID)
	assert.True(t, database.IsNotFound(err), "domain should be deleted")
}

// ----------------------------------------------------------------------------
// Cross-tenant: org B cannot read org A's domains
// ----------------------------------------------------------------------------

func TestIntegration_Domain_CrossTenant(t *testing.T) {
	db := domainTestDB(t)
	ctx := context.Background()

	svcA, orgA, user := domainTestService(t, db)

	// Seed org B
	orgB := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgB, "dom-integ-"+orgB[:8], "dom-integ-"+orgB[:8])
	require.NoError(t, err)

	// Create domain in org A
	dom, err := svcA.CreateDomain(ctx, orgA, user, CreateDomainRequest{
		DeploymentID: uuid.NewString(),
		Domain:       "orga-" + orgA[:8] + ".com",
	})
	require.NoError(t, err)

	// Org B tries to fetch org A's domain — must not succeed
	_, _, err = svcA.GetDomain(ctx, orgB, user, dom.ID)
	assert.True(t,
		apperrors.From(err).Code == apperrors.CodeNotFound ||
			apperrors.From(err).Code == apperrors.CodeForbidden,
		"org B must not access org A domain, got: %v", err)
}
