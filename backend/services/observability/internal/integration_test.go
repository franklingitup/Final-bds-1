//go:build integration

package observability

import (
	"context"
	"encoding/json"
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

// ----------------------------------------------------------------------------
// Test helpers
// ----------------------------------------------------------------------------

type obsAlwaysOwner struct{}

func (obsAlwaysOwner) GetOrgMember(_ context.Context, userID string) (*authz.OrgMember, error) {
	return &authz.OrgMember{UserID: userID, Role: authz.OrgOwner, Status: "active"}, nil
}

func obsTestDB(t *testing.T) *database.DB {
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

	for _, svc := range []string{"tenant", "observability"} {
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
		db.Conn(ctx).Exec(ctx, `DELETE FROM dashboards WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'obs-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM metric_samples WHERE org_id IN (
			SELECT id FROM organizations WHERE name LIKE 'obs-integ-%')`)
		db.Conn(ctx).Exec(ctx, `DELETE FROM organizations WHERE name LIKE 'obs-integ-%'`)
		db.Close()
	})

	return db
}

func obsTestService(t *testing.T, db *database.DB) (*Service, string, string) {
	t.Helper()
	ctx := context.Background()

	orgID := uuid.NewString()
	userID := uuid.NewString()

	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgID, "obs-integ-"+orgID[:8], "obs-integ-"+orgID[:8])
	require.NoError(t, err)

	svc := NewService(Deps{
		Dashboards:    NewDashboardStore(db),
		HealthChecks:  NewHealthCheckStore(db),
		Events:        NewEventStore(db),
		AlertRules:    NewAlertRuleStore(db),
		AlertHistory:  NewAlertHistoryStore(db),
		LogStreams:    NewLogStreamStore(db),
		MetricSamples: NewMetricSampleStore(db),
		OrgMembers:    obsAlwaysOwner{},
		Tenant:        db,
		Logger:        slog.Default(),
		// Prometheus and Loki are nil — only DB-backed operations are tested
	})

	return svc, orgID, userID
}

// ----------------------------------------------------------------------------
// Dashboard CRUD
// ----------------------------------------------------------------------------

func TestIntegration_Observability_Dashboard_CRUD(t *testing.T) {
	db := obsTestDB(t)
	svc, orgID, userID := obsTestService(t, db)
	ctx := context.Background()

	descStr := "Integration test dashboard"
	// Create
	dash, err := svc.CreateDashboard(ctx, orgID, userID, CreateDashboardRequest{
		Name:             "Overview",
		Description:      &descStr,
		DefaultTimeRange: "1h",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, dash.ID)
	assert.Equal(t, "Overview", dash.Name)

	// Get
	got, err := svc.GetDashboard(ctx, orgID, userID, dash.ID)
	require.NoError(t, err)
	assert.Equal(t, dash.ID, got.ID)
	assert.Equal(t, "Overview", got.Name)

	// List
	page, err := svc.ListDashboards(ctx, orgID, userID, database.PageRequest{Limit: 10})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(page.Items), 1)

	// Update
	updated, err := svc.UpdateDashboard(ctx, orgID, userID, dash.ID, CreateDashboardRequest{
		Name:             "Overview Updated",
		DefaultTimeRange: "6h",
	})
	require.NoError(t, err)
	assert.Equal(t, "Overview Updated", updated.Name)

	// Delete
	err = svc.DeleteDashboard(ctx, orgID, userID, dash.ID)
	require.NoError(t, err)

	// Verify deleted
	_, err = svc.GetDashboard(ctx, orgID, userID, dash.ID)
	assert.True(t, database.IsNotFound(err), "dashboard should be deleted")
}

// ----------------------------------------------------------------------------
// Cross-tenant: org B cannot read org A's dashboards
// ----------------------------------------------------------------------------

func TestIntegration_Observability_CrossTenant(t *testing.T) {
	db := obsTestDB(t)
	ctx := context.Background()

	svcA, orgA, user := obsTestService(t, db)

	// Seed org B
	orgB := uuid.NewString()
	_, err := db.Conn(ctx).Exec(ctx,
		`INSERT INTO organizations(id, name, slug) VALUES($1, $2, $3)`,
		orgB, "obs-integ-"+orgB[:8], "obs-integ-"+orgB[:8])
	require.NoError(t, err)

	// Create dashboard in org A
	dash, err := svcA.CreateDashboard(ctx, orgA, user, CreateDashboardRequest{
		Name:             "Org-A Dashboard",
		DefaultTimeRange: "1h",
	})
	require.NoError(t, err)

	// Org B tries to fetch org A's dashboard — must not succeed
	_, err = svcA.GetDashboard(ctx, orgB, user, dash.ID)
	require.Error(t, err)
	assert.True(t,
		apperrors.From(err).Code == apperrors.CodeNotFound ||
			apperrors.From(err).Code == apperrors.CodeForbidden,
		"org B must not access org A dashboard, got: %v", err)
}

// ----------------------------------------------------------------------------
// Cluster Metrics Series API (Stage 3)
// ----------------------------------------------------------------------------

func TestIntegration_Observability_ClusterSeries(t *testing.T) {
	db := obsTestDB(t)
	svc, orgID, userID := obsTestService(t, db)
	ctx := context.Background()

	clusterID := uuid.NewString()
	now := time.Now()

	// Ingest a handful of raw samples spanning ~3 minutes, including a
	// capacity_type-labeled series, exactly as the agent's metricscollector
	// would ship them.
	err := svc.IngestMetrics(ctx, orgID, IngestMetricsRequest{
		ClusterID: clusterID,
		Metrics: []IngestMetricData{
			{Name: "cluster_cpu_used_cores", ResourceType: ResourceCluster, ResourceID: clusterID, Value: 1.0, Timestamp: now.Add(-3 * time.Minute).UnixMilli()},
			{Name: "cluster_cpu_used_cores", ResourceType: ResourceCluster, ResourceID: clusterID, Value: 2.0, Timestamp: now.Add(-2 * time.Minute).UnixMilli()},
			{Name: "cluster_cpu_used_cores", ResourceType: ResourceCluster, ResourceID: clusterID, Value: 3.0, Timestamp: now.Add(-1 * time.Minute).UnixMilli()},
			{Name: "cluster_nodes_ready", ResourceType: ResourceCluster, ResourceID: clusterID, Value: 1, Labels: map[string]string{"capacity_type": "on-demand"}, Timestamp: now.Add(-1 * time.Minute).UnixMilli()},
		},
	})
	require.NoError(t, err)

	resp, err := svc.QueryClusterSeries(ctx, orgID, userID, clusterID, ClusterSeriesRequest{
		Series: []string{"cluster_cpu_used_cores", "cluster_nodes_ready"},
		Range:  "1h",
		Step:   "60s",
	})
	require.NoError(t, err)
	assert.Equal(t, clusterID, resp.ClusterID)

	cpuSeries, ok := resp.Series["cluster_cpu_used_cores"]
	require.True(t, ok)
	assert.GreaterOrEqual(t, len(cpuSeries), 2, "expected at least 2 one-minute buckets of CPU data")

	nodeSeries, ok := resp.Series["cluster_nodes_ready{capacity_type=on-demand}"]
	require.True(t, ok)
	require.Len(t, nodeSeries, 1)
	assert.Equal(t, float64(1), nodeSeries[0].Value)

	// An unknown series name must be rejected, not silently dropped.
	_, err = svc.QueryClusterSeries(ctx, orgID, userID, clusterID, ClusterSeriesRequest{
		Series: []string{"not_a_real_series"},
		Range:  "1h",
	})
	assert.True(t, apperrors.From(err).Code == apperrors.CodeValidation, "expected validation error, got: %v", err)
}

func TestIntegration_Observability_Downsample(t *testing.T) {
	db := obsTestDB(t)
	_, orgID, _ := obsTestService(t, db)
	ctx := context.Background()

	store := NewMetricSampleStore(db)
	clusterID := uuid.NewString()
	old := time.Now().Add(-48 * time.Hour)

	err := db.WithTenant(ctx, orgID, func(ctx context.Context) error {
		for i := 0; i < 3; i++ {
			s := &MetricSample{
				OrgID:        orgID,
				MetricName:   "cluster_cpu_used_cores",
				ResourceType: ResourceCluster,
				ResourceID:   clusterID,
				Value:        float64(i + 1),
				Timestamp:    old.Add(time.Duration(i) * time.Second),
				PeriodStart:  old,
				PeriodEnd:    old,
			}
			if err := store.Create(ctx, s); err != nil {
				return err
			}
		}
		return nil
	})
	require.NoError(t, err)

	err = db.WithTenant(ctx, orgID, func(ctx context.Context) error {
		collapsed, err := store.Downsample(ctx, time.Now().Add(-1*time.Hour), 5*time.Minute)
		require.NoError(t, err)
		assert.Equal(t, 3, collapsed, "all 3 raw samples should collapse into one bucket")
		return nil
	})
	require.NoError(t, err)

	err = db.WithTenant(ctx, orgID, func(ctx context.Context) error {
		samples, err := store.ListByResourceInRange(ctx, ResourceCluster, clusterID,
			[]string{"cluster_cpu_used_cores"}, old.Add(-10*time.Minute), time.Now())
		require.NoError(t, err)
		require.Len(t, samples, 1, "3 raw samples should have become 1 downsampled sample")
		assert.InDelta(t, 2.0, samples[0].Value, 0.0001, "downsampled value should be the average (1+2+3)/3")

		var labels map[string]string
		require.NoError(t, json.Unmarshal(samples[0].Labels, &labels))
		assert.Equal(t, "bucket", labels["resolution"])
		return nil
	})
	require.NoError(t, err)

	// Running Downsample again must be a no-op (idempotent): already-bucketed
	// rows are excluded by the resolution="bucket" marker.
	err = db.WithTenant(ctx, orgID, func(ctx context.Context) error {
		collapsed, err := store.Downsample(ctx, time.Now().Add(-1*time.Hour), 5*time.Minute)
		require.NoError(t, err)
		assert.Equal(t, 0, collapsed)
		return nil
	})
	require.NoError(t, err)
}
