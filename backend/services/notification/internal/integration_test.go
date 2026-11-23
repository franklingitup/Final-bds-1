//go:build integration

package notification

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
	"github.com/bdsplatform/platform/backend/migrations"
)

// ----------------------------------------------------------------------------
// Test helpers
// ----------------------------------------------------------------------------

type notifAlwaysOwner struct{}

func (notifAlwaysOwner) GetOrgMember(_ context.Context, userID string) (*authz.OrgMember, error) {
	return &authz.OrgMember{UserID: userID, Role: authz.OrgOwner, Status: "active"}, nil
}

func notifTestDB(t *testing.T) *database.DB {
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

	for _, svc := range []string{"tenant", "notification"} {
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
		db.Conn(ctx).Exec(ctx, `DELETE FROM notification_channels WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'notif-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM organizations WHERE name LIKE 'notif-integ-%'`)
		db.Close()
	})

	return db
}

func notifTestService(t *testing.T, db *database.DB) (*Service, string, string) {
	t.Helper()
	ctx := context.Background()

	orgID := uuid.NewString()
	userID := uuid.NewString()

	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgID, "notif-integ-"+orgID[:8], "notif-integ-"+orgID[:8])
	require.NoError(t, err)

	svc := NewService(Deps{
		Channels:      NewChannelStore(db),
		Templates:     NewTemplateStore(db),
		Preferences:   NewPreferenceStore(db),
		Notifications: NewNotificationStore(db),
		Deliveries:    NewDeliveryStore(db),
		DLQ:           NewDLQStore(db),
		Webhooks:      NewWebhookStore(db),
		OrgMembers:    notifAlwaysOwner{},
		Tenant:        db,
		Logger:        slog.Default(),
	})

	return svc, orgID, userID
}

// ----------------------------------------------------------------------------
// Channel CRUD
// ----------------------------------------------------------------------------

func TestIntegration_Notification_Channel_CRUD(t *testing.T) {
	db := notifTestDB(t)
	svc, orgID, userID := notifTestService(t, db)
	ctx := context.Background()

	// Create
	ch, err := svc.CreateChannel(ctx, orgID, userID, CreateChannelRequest{
		Name:        "test-slack",
		ChannelType: ChannelSlack,
		Config:      map[string]string{"webhookUrl": "https://hooks.example.com/test"},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, ch.ID)
	assert.Equal(t, "test-slack", ch.Name)
	assert.Equal(t, ChannelSlack, ch.ChannelType)

	// Get
	got, err := svc.GetChannel(ctx, orgID, userID, ch.ID)
	require.NoError(t, err)
	assert.Equal(t, ch.ID, got.ID)
	assert.Equal(t, "test-slack", got.Name)

	// List
	list, err := svc.ListChannels(ctx, orgID, userID)
	require.NoError(t, err)
	found := false
	for _, c := range list {
		if c.ID == ch.ID {
			found = true
		}
	}
	assert.True(t, found, "created channel should appear in list")

	// Delete
	err = svc.DeleteChannel(ctx, orgID, userID, ch.ID)
	require.NoError(t, err)

	// Verify deleted
	_, err = svc.GetChannel(ctx, orgID, userID, ch.ID)
	assert.True(t, database.IsNotFound(err), "channel should be deleted")
}

// ----------------------------------------------------------------------------
// Cross-tenant: org B cannot read org A's channels
// ----------------------------------------------------------------------------

func TestIntegration_Notification_CrossTenant(t *testing.T) {
	db := notifTestDB(t)
	ctx := context.Background()

	svcA, orgA, user := notifTestService(t, db)

	// Seed org B
	orgB := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgB, "notif-integ-"+orgB[:8], "notif-integ-"+orgB[:8])
	require.NoError(t, err)

	// Create channel in org A
	ch, err := svcA.CreateChannel(ctx, orgA, user, CreateChannelRequest{
		Name:        "org-a-channel",
		ChannelType: ChannelWebhook,
		Config:      map[string]string{"url": "https://example.com/webhook"},
	})
	require.NoError(t, err)

	// Org B tries to fetch org A's channel — must not succeed
	_, err = svcA.GetChannel(ctx, orgB, user, ch.ID)
	assert.True(t,
		apperrors.From(err).Code == apperrors.CodeNotFound ||
			apperrors.From(err).Code == apperrors.CodeForbidden,
		"org B must not access org A channel, got: %v", err)
}
