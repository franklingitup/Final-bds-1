//go:build integration

package provisioning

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
	"github.com/bdsplatform/platform/backend/migrations"
)

// ----------------------------------------------------------------------------
// Test helpers
// ----------------------------------------------------------------------------

type provAlwaysOwner struct{}

func (provAlwaysOwner) GetOrgMember(_ context.Context, userID string) (*authz.OrgMember, error) {
	return &authz.OrgMember{UserID: userID, Role: authz.OrgOwner, Status: "active"}, nil
}

// stubClusterClient satisfies ClusterCreator without touching any real API.
type stubClusterClient struct{}

func (stubClusterClient) CreateClusterWithToken(_ context.Context, _ string, _ ClusterCreateRequest) (*ClusterCreateResponse, error) {
	return &ClusterCreateResponse{ID: uuid.NewString(), Status: "pending"}, nil
}

func (stubClusterClient) GetCluster(_ context.Context, _, clusterID string) (*ClusterStatus, error) {
	return &ClusterStatus{ID: clusterID, Status: "active"}, nil
}

func provTestDB(t *testing.T) *database.DB {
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

	for _, svc := range []string{"tenant", "provisioning"} {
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
		db.Conn(ctx).Exec(ctx, `DELETE FROM cloud_credentials WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'prov-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM organizations WHERE name LIKE 'prov-integ-%'`)
		db.Close()
	})

	return db
}

func provTestService(t *testing.T, db *database.DB) (*Service, string, string) {
	t.Helper()
	ctx := context.Background()

	orgID := uuid.NewString()
	userID := uuid.NewString()

	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgID, "prov-integ-"+orgID[:8], "prov-integ-"+orgID[:8])
	require.NoError(t, err)

	svc := NewService(Deps{
		Credentials:     NewCredentialStore(db),
		Templates:       NewTemplateStore(db),
		Requests:        NewRequestStore(db),
		Sessions:        NewSessionStore(db),
		Steps:           NewStepStore(db),
		BootstrapTokens: NewBootstrapTokenStore(db),
		Events:          NewEventStore(db),
		OrgMembers:      provAlwaysOwner{},
		Tenant:          db,
		// Encryptor is nil — credentials are stored as-is in tests
		Encryptor:     nil,
		ClusterClient: stubClusterClient{},
		Logger:        slog.Default(),
	})

	return svc, orgID, userID
}

// ----------------------------------------------------------------------------
// Credential CRUD
// ----------------------------------------------------------------------------

func TestIntegration_Provisioning_Credential_CRUD(t *testing.T) {
	db := provTestDB(t)
	svc, orgID, userID := provTestService(t, db)
	ctx := context.Background()

	// Create
	cred, err := svc.CreateCredential(ctx, orgID, userID, CreateCredentialRequest{
		Name:     "my-aws-creds",
		Provider: ProviderAWS,
		Credentials: map[string]string{
			"accessKeyId":     "AKIAIOSFODNN7EXAMPLE",
			"secretAccessKey": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		},
		Region: strPtr("us-east-1"),
	})
	require.NoError(t, err)
	assert.NotEmpty(t, cred.ID)
	assert.Equal(t, "my-aws-creds", cred.Name)
	assert.Equal(t, ProviderAWS, cred.Provider)

	// List
	list, err := svc.ListCredentials(ctx, orgID, userID)
	require.NoError(t, err)
	found := false
	for _, c := range list {
		if c.ID == cred.ID {
			found = true
		}
	}
	assert.True(t, found, "created credential should appear in list")

	// Delete
	err = svc.DeleteCredential(ctx, orgID, userID, cred.ID)
	require.NoError(t, err)

	// Verify deleted — ListCredentials should no longer include it
	list2, err := svc.ListCredentials(ctx, orgID, userID)
	require.NoError(t, err)
	for _, c := range list2 {
		assert.NotEqual(t, cred.ID, c.ID, "deleted credential must not appear in list")
	}
}

// ----------------------------------------------------------------------------
// Cross-tenant: org B cannot list org A's credentials
// ----------------------------------------------------------------------------

func TestIntegration_Provisioning_CrossTenant(t *testing.T) {
	db := provTestDB(t)
	ctx := context.Background()

	svcA, orgA, user := provTestService(t, db)

	// Seed org B
	orgB := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgB, "prov-integ-"+orgB[:8], "prov-integ-"+orgB[:8])
	require.NoError(t, err)

	// Create credential in org A
	_, err = svcA.CreateCredential(ctx, orgA, user, CreateCredentialRequest{
		Name:        "org-a-gcp",
		Provider:    ProviderGCP,
		Credentials: map[string]string{"project_id": "my-project"},
	})
	require.NoError(t, err)

	// Org B lists its own credentials — must be empty (not see org A's)
	listB, err := svcA.ListCredentials(ctx, orgB, user)
	require.NoError(t, err)
	assert.Empty(t, listB, "org B must not see org A credentials")
}

// ----------------------------------------------------------------------------
// Cross-tenant: org B cannot delete org A's credential
// ----------------------------------------------------------------------------

func TestIntegration_Provisioning_CrossTenant_Delete(t *testing.T) {
	db := provTestDB(t)
	ctx := context.Background()

	svcA, orgA, user := provTestService(t, db)

	// Seed org B
	orgB := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgB, "prov-integ-"+orgB[:8], "prov-integ-"+orgB[:8])
	require.NoError(t, err)

	// Create credential in org A
	cred, err := svcA.CreateCredential(ctx, orgA, user, CreateCredentialRequest{
		Name:        "to-protect",
		Provider:    ProviderAzure,
		Credentials: map[string]string{"subscriptionId": "sub-123"},
	})
	require.NoError(t, err)

	// Org B tries to delete — either no-op or error; org A's credential must survive
	_ = svcA.DeleteCredential(ctx, orgB, user, cred.ID)

	// Credential must still exist in org A
	listA, err := svcA.ListCredentials(ctx, orgA, user)
	require.NoError(t, err)
	found := false
	for _, c := range listA {
		if c.ID == cred.ID {
			found = true
		}
	}
	assert.True(t, found, "org A credential must survive org B delete attempt")
}

// strPtr is defined in service.go
