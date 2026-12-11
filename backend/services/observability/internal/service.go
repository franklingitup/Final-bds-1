package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/database"
	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
)

// Deps holds service dependencies.
type Deps struct {
	Dashboards    DashboardStore
	HealthChecks  HealthCheckStore
	Events        EventStore
	AlertRules    AlertRuleStore
	AlertHistory  AlertHistoryStore
	LogStreams    LogStreamStore
	MetricSamples MetricSampleStore
	OrgMembers    authz.OrgMemberStore
	Tenant        TenantRunner
	Prometheus    *PrometheusClient
	Loki          *LokiClient
	Logger        *slog.Logger
	// LogRetryBuffer, when non-nil, is used to buffer log batches that fail to
	// reach Loki. If nil, a default buffer is created with package defaults.
	LogRetryBuffer *logRetryBuffer
}

// Service implements observability logic.
type Service struct {
	dashboards    DashboardStore
	healthChecks  HealthCheckStore
	events        EventStore
	alertRules    AlertRuleStore
	alertHistory  AlertHistoryStore
	logStreams    LogStreamStore
	metricSamples MetricSampleStore
	orgMembers    authz.OrgMemberStore
	tenant        TenantRunner
	prometheus    *PrometheusClient
	loki          *LokiClient
	logRetry      *logRetryBuffer
	authSvc       *authz.AuthorizationService
	log           *slog.Logger
}

// NewService creates a new observability service.
func NewService(d Deps) *Service {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	retry := d.LogRetryBuffer
	if retry == nil {
		retry = newLogRetryBuffer(0, 0, d.Logger)
	}

	return &Service{
		dashboards:    d.Dashboards,
		healthChecks:  d.HealthChecks,
		events:        d.Events,
		alertRules:    d.AlertRules,
		alertHistory:  d.AlertHistory,
		logStreams:    d.LogStreams,
		metricSamples: d.MetricSamples,
		orgMembers:    d.OrgMembers,
		tenant:        d.Tenant,
		prometheus:    d.Prometheus,
		loki:          d.Loki,
		logRetry:      retry,
		authSvc:       authz.NewAuthorizationService(d.Tenant, d.OrgMembers, nil),
		log:           d.Logger,
	}
}

// ----------------------------------------------------------------------------
// Metrics Queries
// ----------------------------------------------------------------------------

// QueryMetrics queries Prometheus for metrics.
func (s *Service) QueryMetrics(ctx context.Context, orgID, userID string, req MetricsQueryRequest) (*MetricsResponse, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	if s.prometheus == nil {
		return nil, apperrors.Internal("prometheus not configured")
	}

	start, end, err := parseTimeRange(req.Start, req.End)
	if err != nil {
		return nil, apperrors.Validation(err.Error())
	}

	return s.prometheus.QueryRange(ctx, req.Query, start, end, req.Step)
}

// QueryInstantMetrics queries Prometheus for instant metrics.
func (s *Service) QueryInstantMetrics(ctx context.Context, orgID, userID, query string) (*MetricsResponse, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	if s.prometheus == nil {
		return nil, apperrors.Internal("prometheus not configured")
	}

	return s.prometheus.Query(ctx, query, time.Now())
}

// GetResourceMetrics returns aggregated metrics for a resource.
func (s *Service) GetResourceMetrics(ctx context.Context, orgID, userID, resourceType, resourceID string) (*ResourceMetrics, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	metrics := &ResourceMetrics{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Metrics:      make(map[string]MetricValue),
		Health:       HealthUnknown,
		UpdatedAt:    time.Now().Format(time.RFC3339),
	}

	// Get health status
	var checks []HealthCheck
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		checks, err = s.healthChecks.ListByResource(ctx, resourceType, resourceID)
		return err
	})
	if err == nil && len(checks) > 0 {
		metrics.Health = aggregateHealth(checks)
	}

	// Agent-collected deployment metrics are persisted in metric_samples.
	// Read those samples directly because the ingest path does not remote-write
	// them to Prometheus.
	if resourceType == ResourceDeployment && s.metricSamples != nil {
		if err := s.fetchDeploymentMetricsFromSamples(ctx, orgID, metrics, resourceID); err != nil {
			return nil, err
		}
	}

	// If Prometheus is available, fetch real metrics
	if s.prometheus != nil {
		s.fetchResourceMetricsFromPrometheus(ctx, metrics, resourceType, resourceID)
	}

	return metrics, nil
}

func (s *Service) fetchResourceMetricsFromPrometheus(ctx context.Context, metrics *ResourceMetrics, resourceType, resourceID string) {
	switch resourceType {
	case ResourceCluster:
		s.fetchClusterMetrics(ctx, metrics, resourceID)
	case ResourceDeployment:
		s.fetchDeploymentMetrics(ctx, metrics, resourceID)
	case ResourceApplication:
		s.fetchApplicationMetrics(ctx, metrics, resourceID)
	}
}

func (s *Service) fetchClusterMetrics(ctx context.Context, metrics *ResourceMetrics, clusterID string) {
	queries := map[string]string{
		"cpu_usage":    BuildQuery(StandardQueries["cluster_cpu_usage"], clusterID),
		"memory_usage": BuildQuery(StandardQueries["cluster_memory_usage"], clusterID, clusterID),
		"pod_count":    BuildQuery(StandardQueries["cluster_pod_count"], clusterID),
		"node_count":   BuildQuery(StandardQueries["cluster_node_count"], clusterID),
	}

	for name, query := range queries {
		resp, err := s.prometheus.Query(ctx, query, time.Now())
		if err != nil {
			continue
		}
		if len(resp.Data.Result) > 0 && len(resp.Data.Result[0].Values) > 0 {
			if val, ok := resp.Data.Result[0].Values[0][1].(string); ok {
				var v float64
				fmt.Sscanf(val, "%f", &v)
				metrics.Metrics[name] = MetricValue{Value: v}
			}
		}
	}
}

func (s *Service) fetchDeploymentMetrics(ctx context.Context, metrics *ResourceMetrics, deploymentID string) {
	// Simplified - in production, would need to resolve deployment name and namespace
}

func (s *Service) fetchDeploymentMetricsFromSamples(ctx context.Context, orgID string, metrics *ResourceMetrics, deploymentID string) error {
	definitions := []struct {
		name string
		key  string
		unit string
	}{
		{name: "container_cpu_usage_cores", key: "cpu_usage", unit: "cores"},
		{name: "container_memory_usage_bytes", key: "memory_usage", unit: "bytes"},
	}

	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		for _, definition := range definitions {
			samples, err := s.metricSamples.ListByResource(
				ctx,
				ResourceDeployment,
				deploymentID,
				definition.name,
				1000,
			)
			if err != nil {
				return err
			}

			value, updatedAt, ok := aggregateLatestMetricSamples(samples)
			if !ok {
				continue
			}

			metrics.Metrics[definition.key] = MetricValue{
				Value: value,
				Unit:  definition.unit,
			}
			if updatedAt.After(parseUpdatedAt(metrics.UpdatedAt)) {
				metrics.UpdatedAt = updatedAt.Format(time.RFC3339)
			}
		}
		return nil
	})
}

// aggregateLatestMetricSamples sums the newest sample for each pod/container
// stream. The repository returns newest-first data, so older collection cycles
// must not be added to the current deployment total.
func aggregateLatestMetricSamples(samples []MetricSample) (float64, time.Time, bool) {
	latestByStream := make(map[string]MetricSample)
	var newest time.Time

	for _, sample := range samples {
		var labels map[string]string
		_ = json.Unmarshal(sample.Labels, &labels)
		streamKey := labels["namespace"] + "\x00" + labels["pod"] + "\x00" + labels["container"]
		if existing, ok := latestByStream[streamKey]; ok && !sample.Timestamp.After(existing.Timestamp) {
			continue
		}
		latestByStream[streamKey] = sample
		if sample.Timestamp.After(newest) {
			newest = sample.Timestamp
		}
	}

	if len(latestByStream) == 0 {
		return 0, time.Time{}, false
	}

	var total float64
	for _, sample := range latestByStream {
		total += sample.Value
	}
	return total, newest, true
}

func parseUpdatedAt(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339, value)
	return parsed
}

// clusterSeriesNames lists every cluster-wide series the Metrics tab query API
// will serve. A request for an unknown name is rejected rather than silently
// ignored, so a frontend typo surfaces immediately.
var clusterSeriesNames = map[string]bool{
	"cluster_nodes_ready":              true,
	"cluster_nodes_not_ready":          true,
	"cluster_pods_pending":             true,
	"cluster_pods_running":             true,
	"cluster_pods_other":               true,
	"cluster_cpu_used_cores":           true,
	"cluster_cpu_requested_cores":      true,
	"cluster_cpu_allocatable_cores":    true,
	"cluster_memory_used_bytes":        true,
	"cluster_memory_requested_bytes":   true,
	"cluster_memory_allocatable_bytes": true,
	"cluster_volume_used_bytes":        true,
	"cluster_volume_capacity_bytes":    true,
	"cluster_network_rx_bytes_per_sec": true,
	"cluster_network_tx_bytes_per_sec": true,
}

// QueryClusterSeries returns downsampled cluster metric series for the Metrics
// tab: nodes, pods, CPU, memory, volume and network. It reads directly from
// metric_samples (the agent's ingest path), bucketing samples into req.Step
// windows in application code so callers do not depend on Postgres-specific
// time-bucketing functions.
func (s *Service) QueryClusterSeries(ctx context.Context, orgID, userID, clusterID string, req ClusterSeriesRequest) (*ClusterSeriesResponse, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}
	if s.metricSamples == nil {
		return nil, apperrors.Internal("metric storage not configured")
	}

	start, end, err := parseClusterRange(req.Range)
	if err != nil {
		return nil, apperrors.Validation(err.Error())
	}

	step := 60 * time.Second
	if req.Step != "" {
		d, err := time.ParseDuration(req.Step)
		if err != nil || d <= 0 {
			return nil, apperrors.Validation("invalid step")
		}
		step = d
	}

	names := req.Series
	if len(names) == 0 {
		for name := range clusterSeriesNames {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if !clusterSeriesNames[name] {
			return nil, apperrors.Validation(fmt.Sprintf("unknown series %q", name))
		}
	}

	resp := &ClusterSeriesResponse{
		ClusterID: clusterID,
		Start:     start.Format(time.RFC3339),
		End:       end.Format(time.RFC3339),
		Step:      step.String(),
		Series:    make(map[string][]SeriesPoint),
		UpdatedAt: time.Now().Format(time.RFC3339),
	}

	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		samples, err := s.metricSamples.ListByResourceInRange(ctx, ResourceCluster, clusterID, names, start, end)
		if err != nil {
			return err
		}
		for name, points := range bucketSamples(samples, start, step) {
			resp.Series[name] = points
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Ensure every requested series is present (even if empty) so the frontend
	// can render a deliberate empty state instead of a missing key.
	for _, name := range names {
		if _, ok := resp.Series[name]; !ok {
			resp.Series[name] = []SeriesPoint{}
		}
	}

	return resp, nil
}

// bucketSamples groups raw, timestamp-ordered samples into fixed-width time
// buckets starting at start, averaging values per (metric_name, label-set)
// series. Samples with distinguishing labels (currently just capacity_type on
// node series) are kept as separate series keyed "metric_name{label=value}".
func bucketSamples(samples []MetricSample, start time.Time, step time.Duration) map[string][]SeriesPoint {
	type bucketKey struct {
		series string
		bucket int64
	}
	type accum struct {
		sum    float64
		count  int
		labels map[string]string
	}
	buckets := make(map[bucketKey]*accum)
	order := make(map[string][]int64)
	seriesLabels := make(map[string]map[string]string)

	for _, s := range samples {
		var labels map[string]string
		_ = json.Unmarshal(s.Labels, &labels)

		seriesKey := s.MetricName
		if ct, ok := labels["capacity_type"]; ok && ct != "" {
			seriesKey = s.MetricName + "{capacity_type=" + ct + "}"
		}

		bucketIdx := int64(s.Timestamp.Sub(start) / step)
		key := bucketKey{series: seriesKey, bucket: bucketIdx}
		a, ok := buckets[key]
		if !ok {
			a = &accum{labels: labels}
			buckets[key] = a
			order[seriesKey] = append(order[seriesKey], bucketIdx)
			seriesLabels[seriesKey] = labels
		}
		a.sum += s.Value
		a.count++
	}

	result := make(map[string][]SeriesPoint)
	for seriesKey, bucketIdxs := range order {
		sortInt64s(bucketIdxs)
		points := make([]SeriesPoint, 0, len(bucketIdxs))
		for _, idx := range bucketIdxs {
			a := buckets[bucketKey{series: seriesKey, bucket: idx}]
			ts := start.Add(time.Duration(idx) * step)
			points = append(points, SeriesPoint{
				Timestamp: ts.Format(time.RFC3339),
				Value:     a.sum / float64(a.count),
				Labels:    a.labels,
			})
		}
		result[seriesKey] = points
	}
	return result
}

func sortInt64s(s []int64) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

func (s *Service) fetchApplicationMetrics(ctx context.Context, metrics *ResourceMetrics, appID string) {
	// Simplified - in production, would query with app labels
}

// ----------------------------------------------------------------------------
// Logs Queries
// ----------------------------------------------------------------------------

// QueryLogs queries Loki for logs.
func (s *Service) QueryLogs(ctx context.Context, orgID, userID string, req LogsQueryRequest) (*LogsResponse, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	if s.loki == nil {
		return nil, apperrors.Internal("loki not configured")
	}

	start, end, err := parseTimeRange(req.Start, req.End)
	if err != nil {
		return nil, apperrors.Validation(err.Error())
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}

	return s.loki.QueryRange(ctx, req.Query, limit, start, end, "", req.Direction)
}

// GetLogStreams returns log stream metadata.
func (s *Service) GetLogStreams(ctx context.Context, orgID, userID string, page database.PageRequest) (database.Page[LogStream], error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return database.Page[LogStream]{}, err
	}

	var result database.Page[LogStream]
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		result, err = s.logStreams.List(ctx, orgID, page)
		return err
	})
	return result, err
}

// ----------------------------------------------------------------------------
// Dashboards
// ----------------------------------------------------------------------------

// CreateDashboard creates a new dashboard.
func (s *Service) CreateDashboard(ctx context.Context, orgID, userID string, req CreateDashboardRequest) (*Dashboard, error) {
	if _, err := s.authSvc.AuthorizeOrgMember(ctx, orgID, userID, authz.ActionReadLogs); err != nil {
		return nil, err
	}

	if req.Name == "" {
		return nil, apperrors.Validation("name is required")
	}

	panelsJSON, _ := json.Marshal(req.Panels)
	varsJSON, _ := json.Marshal(req.Variables)

	dash := &Dashboard{
		OrgID:            orgID,
		Name:             req.Name,
		Description:      req.Description,
		Panels:           panelsJSON,
		Variables:        varsJSON,
		DefaultTimeRange: req.DefaultTimeRange,
		RefreshInterval:  req.RefreshInterval,
		ResourceType:     req.ResourceType,
		ResourceID:       req.ResourceID,
		CreatedBy:        &userID,
	}

	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.dashboards.Create(ctx, dash)
	})
	if err != nil {
		return nil, err
	}

	return dash, nil
}

// GetDashboard returns a dashboard by ID.
func (s *Service) GetDashboard(ctx context.Context, orgID, userID, dashboardID string) (*Dashboard, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	var dash *Dashboard
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		dash, err = s.dashboards.GetByID(ctx, dashboardID)
		return err
	})
	return dash, err
}

// ListDashboards returns dashboards for an organization.
func (s *Service) ListDashboards(ctx context.Context, orgID, userID string, page database.PageRequest) (database.Page[Dashboard], error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return database.Page[Dashboard]{}, err
	}

	var result database.Page[Dashboard]
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		result, err = s.dashboards.List(ctx, orgID, page)
		return err
	})
	return result, err
}

// UpdateDashboard updates a dashboard.
func (s *Service) UpdateDashboard(ctx context.Context, orgID, userID, dashboardID string, req CreateDashboardRequest) (*Dashboard, error) {
	if _, err := s.authSvc.AuthorizeOrgMember(ctx, orgID, userID, authz.ActionReadLogs); err != nil {
		return nil, err
	}

	var dash *Dashboard
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		dash, err = s.dashboards.GetByID(ctx, dashboardID)
		if err != nil {
			return err
		}

		dash.Name = req.Name
		dash.Description = req.Description
		dash.Panels, _ = json.Marshal(req.Panels)
		dash.Variables, _ = json.Marshal(req.Variables)
		if req.DefaultTimeRange != "" {
			dash.DefaultTimeRange = req.DefaultTimeRange
		}
		if req.RefreshInterval != "" {
			dash.RefreshInterval = req.RefreshInterval
		}

		return s.dashboards.Update(ctx, dash)
	})
	return dash, err
}

// DeleteDashboard deletes a dashboard.
func (s *Service) DeleteDashboard(ctx context.Context, orgID, userID, dashboardID string) error {
	if _, err := s.authSvc.AuthorizeOrgMember(ctx, orgID, userID, authz.ActionReadLogs); err != nil {
		return err
	}

	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.dashboards.Delete(ctx, dashboardID)
	})
}

// ----------------------------------------------------------------------------
// Health Checks
// ----------------------------------------------------------------------------

// GetHealthSummary returns health summary for an organization.
func (s *Service) GetHealthSummary(ctx context.Context, orgID, userID string) (map[string]interface{}, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	var checks []HealthCheck
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		checks, err = s.healthChecks.List(ctx, orgID)
		return err
	})
	if err != nil {
		return nil, err
	}

	summary := map[string]interface{}{
		"total":     len(checks),
		"healthy":   0,
		"degraded":  0,
		"unhealthy": 0,
		"unknown":   0,
	}

	for _, c := range checks {
		switch c.Status {
		case HealthHealthy:
			summary["healthy"] = summary["healthy"].(int) + 1
		case HealthDegraded:
			summary["degraded"] = summary["degraded"].(int) + 1
		case HealthUnhealthy:
			summary["unhealthy"] = summary["unhealthy"].(int) + 1
		default:
			summary["unknown"] = summary["unknown"].(int) + 1
		}
	}

	return summary, nil
}

// GetResourceHealth returns health checks for a resource.
func (s *Service) GetResourceHealth(ctx context.Context, orgID, userID, resourceType, resourceID string) ([]HealthCheck, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	var checks []HealthCheck
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		checks, err = s.healthChecks.ListByResource(ctx, resourceType, resourceID)
		return err
	})
	return checks, err
}

// ReportHealth reports health status from an agent.
func (s *Service) ReportHealth(ctx context.Context, orgID string, req ReportHealthRequest) error {
	now := time.Now()

	check := &HealthCheck{
		OrgID:          orgID,
		ResourceType:   req.ResourceType,
		ResourceID:     req.ResourceID,
		CheckName:      req.CheckName,
		Status:         req.Status,
		LastCheckAt:    &now,
		ResponseTimeMs: req.ResponseTimeMs,
		ErrorMessage:   req.ErrorMessage,
	}

	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.healthChecks.Upsert(ctx, check)
	})
}

// ----------------------------------------------------------------------------
// Events
// ----------------------------------------------------------------------------

// ListEvents returns observability events.
func (s *Service) ListEvents(ctx context.Context, orgID, userID string, page database.PageRequest) (database.Page[ObservabilityEvent], error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return database.Page[ObservabilityEvent]{}, err
	}

	var result database.Page[ObservabilityEvent]
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		result, err = s.events.List(ctx, orgID, page)
		return err
	})
	return result, err
}

// CreateEvent creates an observability event.
func (s *Service) CreateEvent(ctx context.Context, orgID string, event *ObservabilityEvent) error {
	event.OrgID = orgID
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now()
	}

	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.events.Create(ctx, event)
	})
}

// ----------------------------------------------------------------------------
// Alert Rules
// ----------------------------------------------------------------------------

// CreateAlertRule creates an alert rule.
func (s *Service) CreateAlertRule(ctx context.Context, orgID, userID string, req CreateAlertRuleRequest) (*AlertRule, error) {
	if _, err := s.authSvc.AuthorizeOrgMember(ctx, orgID, userID, authz.ActionReadLogs); err != nil {
		return nil, err
	}

	if req.Name == "" {
		return nil, apperrors.Validation("name is required")
	}
	if req.Query == "" {
		return nil, apperrors.Validation("query is required")
	}

	channelsJSON, _ := json.Marshal(req.Channels)

	rule := &AlertRule{
		OrgID:                orgID,
		Name:                 req.Name,
		Description:          req.Description,
		QueryType:            req.QueryType,
		Query:                req.Query,
		Condition:            req.Condition,
		Threshold:            req.Threshold,
		ForDuration:          req.ForDuration,
		Severity:             req.Severity,
		ResourceType:         req.ResourceType,
		ResourceID:           req.ResourceID,
		Enabled:              true,
		NotificationChannels: channelsJSON,
		CreatedBy:            &userID,
	}

	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.alertRules.Create(ctx, rule)
	})
	if err != nil {
		return nil, err
	}

	return rule, nil
}

// ListAlertRules returns alert rules.
func (s *Service) ListAlertRules(ctx context.Context, orgID, userID string) ([]AlertRule, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	var rules []AlertRule
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		rules, err = s.alertRules.List(ctx, orgID)
		return err
	})
	return rules, err
}

// GetFiringAlerts returns currently firing alerts.
func (s *Service) GetFiringAlerts(ctx context.Context, orgID, userID string) ([]AlertHistory, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	var alerts []AlertHistory
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		alerts, err = s.alertHistory.ListFiring(ctx, orgID)
		return err
	})
	return alerts, err
}

// ----------------------------------------------------------------------------
// Agent Ingest
// ----------------------------------------------------------------------------

// IngestMetrics ingests metrics from an agent.
func (s *Service) IngestMetrics(ctx context.Context, orgID string, req IngestMetricsRequest) error {
	now := time.Now()

	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		for _, m := range req.Metrics {
			ts := now
			if m.Timestamp > 0 {
				ts = time.UnixMilli(m.Timestamp)
			}

			sample := &MetricSample{
				OrgID:        orgID,
				MetricName:   m.Name,
				ResourceType: m.ResourceType,
				ResourceID:   m.ResourceID,
				Labels:       marshalJSON(m.Labels),
				Value:        m.Value,
				Timestamp:    ts,
				PeriodStart:  ts.Add(-time.Minute),
				PeriodEnd:    ts,
			}

			if err := s.metricSamples.Create(ctx, sample); err != nil {
				s.log.Warn("failed to store metric sample", "error", err, "metric", m.Name)
			}
		}
		return nil
	})
}

// IngestLogs ingests logs from an agent.
func (s *Service) IngestLogs(ctx context.Context, orgID string, req IngestLogsRequest) error {
	s.log.Debug("ingesting logs", "org_id", orgID, "streams", len(req.Streams))

	// First, attempt to drain any previously buffered batches.
	// This runs before the new batch so older logs reach Loki first.
	if s.loki != nil {
		if pending := s.logRetry.Drain(); len(pending) > 0 {
			s.log.Info("retrying buffered log batches", "batches", len(pending))
			for _, bt := range pending {
				if err := s.loki.Push(ctx, bt.streams); err != nil {
					// Re-enqueue for the next attempt.
					s.logRetry.Enqueue(bt.orgID, bt.streams)
					s.log.Warn("retry push to loki failed; re-buffered",
						"org_id", bt.orgID, "error", err)
				}
			}
		}
	}

	// Forward to Loki if available.
	// Loki is optional; its failure does not abort the ingest so the agent gets
	// 204 and retries are managed by Loki's own durability guarantees.
	if s.loki != nil {
		if err := s.loki.Push(ctx, req.Streams); err != nil {
			// Buffer the batch for a later retry rather than dropping it immediately.
			s.logRetry.Enqueue(orgID, req.Streams)
			dropped, _ := s.logRetry.Stats()
			s.log.Error("failed to push logs to loki; batch buffered for retry",
				"error", err,
				"streams", len(req.Streams),
				"org_id", orgID,
				"buffer_lines", s.logRetry.Size(),
				"total_dropped", dropped,
			)
		} else {
			s.log.Debug("pushed logs to loki", "streams", len(req.Streams))
		}
	}

	// Track log stream metadata (best-effort).
	//
	// Design note: the platform's log shipper labels streams with "deployment_id"
	// (not "resource_id") because that is the natural identity from the agent's
	// perspective. The service normalises that here. An empty resource_id would
	// cause a PostgreSQL UUID cast failure that aborts the transaction; such
	// streams are skipped rather than failing the entire ingest.
	if err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		for _, entry := range req.Streams {
			streamName := buildStreamName(entry.Stream)

			// Resolve resource identity: shipper uses "deployment_id"; fall back to
			// "resource_id" if an older/alternative shipper sets it directly.
			resourceID := entry.Stream["deployment_id"]
			if resourceID == "" {
				resourceID = entry.Stream["resource_id"]
			}
			resourceType := entry.Stream["resource_type"]
			if resourceType == "" && resourceID != "" {
				resourceType = "deployment" // deployment_id present → deployment stream
			}
			if resourceType == "" {
				resourceType = "unknown"
			}

			// A non-UUID resource_id would cause a PostgreSQL cast error and abort
			// the whole transaction. Skip the metadata record rather than failing.
			if resourceID == "" {
				s.log.Warn("skipping log stream metadata: no resource_id or deployment_id in stream labels",
					"stream", streamName, "labels", entry.Stream)
				continue
			}

			stream := &LogStream{
				OrgID:        orgID,
				StreamName:   streamName,
				ResourceType: resourceType,
				ResourceID:   resourceID,
				Labels:       marshalJSON(entry.Stream),
			}

			// Return the error so WithTenant can roll back cleanly. A failed Upsert
			// leaves the PostgreSQL transaction in aborted state; returning nil and
			// then committing would produce a misleading "database: commit" error.
			if err := s.logStreams.Upsert(ctx, stream); err != nil {
				return fmt.Errorf("upsert log stream %q: %w", streamName, err)
			}
		}
		return nil
	}); err != nil {
		// Metadata tracking is best-effort. Log at Error for operator visibility,
		// but do not propagate — the agent's data was already forwarded to Loki.
		s.log.Error("failed to track log stream metadata",
			"error", err,
			"org_id", orgID,
			"streams", len(req.Streams))
	}

	return nil
}

// ----------------------------------------------------------------------------
// Overview
// ----------------------------------------------------------------------------

// GetOverview returns platform overview statistics.
func (s *Service) GetOverview(ctx context.Context, orgID, userID string) (*OverviewStats, error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return nil, err
	}

	stats := &OverviewStats{}

	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		// Get health check counts
		checks, _ := s.healthChecks.List(ctx, orgID)
		for _, c := range checks {
			if c.ResourceType == ResourceCluster {
				stats.TotalClusters++
				if c.Status == HealthHealthy {
					stats.HealthyClusters++
				}
			} else if c.ResourceType == ResourceDeployment {
				stats.TotalDeployments++
				if c.Status == HealthHealthy {
					stats.ActiveDeployments++
				}
			}
		}

		// Get alert counts
		rules, _ := s.alertRules.List(ctx, orgID)
		stats.TotalAlerts = len(rules)

		firing, _ := s.alertHistory.ListFiring(ctx, orgID)
		stats.FiringAlerts = len(firing)

		return nil
	})

	return stats, err
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

func parseTimeRange(startStr, endStr string) (time.Time, time.Time, error) {
	now := time.Now()

	// Parse start time
	start := now.Add(-1 * time.Hour)
	if startStr != "" {
		if d, err := time.ParseDuration(startStr); err == nil {
			// Accept both lookback duration forms used by the API:
			// "1h" means one hour ago, while "-1h" is relative to now.
			if d < 0 {
				start = now.Add(d)
			} else {
				start = now.Add(-d)
			}
		} else if t, err := time.Parse(time.RFC3339, startStr); err == nil {
			start = t
		}
	}

	// Parse end time
	end := now
	if endStr != "" {
		if t, err := time.Parse(time.RFC3339, endStr); err == nil {
			end = t
		}
	}

	if start.After(end) {
		return time.Time{}, time.Time{}, fmt.Errorf("start time cannot be after end time")
	}

	return start, end, nil
}

// parseClusterRange parses the Metrics tab's range selector values
// ("1h", "6h", "24h", "7d") into a [start, now] window. time.ParseDuration
// does not accept a "d" (day) suffix, so that case is handled explicitly.
func parseClusterRange(rangeStr string) (time.Time, time.Time, error) {
	end := time.Now()
	if rangeStr == "" {
		rangeStr = "1h"
	}

	if strings.HasSuffix(rangeStr, "d") {
		daysStr := strings.TrimSuffix(rangeStr, "d")
		days, err := strconv.Atoi(daysStr)
		if err != nil || days <= 0 {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid range %q", rangeStr)
		}
		return end.Add(-time.Duration(days) * 24 * time.Hour), end, nil
	}

	d, err := time.ParseDuration(rangeStr)
	if err != nil || d <= 0 {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid range %q", rangeStr)
	}
	return end.Add(-d), end, nil
}

func aggregateHealth(checks []HealthCheck) string {
	if len(checks) == 0 {
		return HealthUnknown
	}

	hasUnhealthy := false
	hasDegraded := false

	for _, c := range checks {
		switch c.Status {
		case HealthUnhealthy:
			hasUnhealthy = true
		case HealthDegraded:
			hasDegraded = true
		}
	}

	if hasUnhealthy {
		return HealthUnhealthy
	}
	if hasDegraded {
		return HealthDegraded
	}
	return HealthHealthy
}

func buildStreamName(labels map[string]string) string {
	name := ""
	if ns := labels["namespace"]; ns != "" {
		name += ns + "/"
	}
	if app := labels["app"]; app != "" {
		name += app
	} else if pod := labels["pod"]; pod != "" {
		name += pod
	} else if container := labels["container"]; container != "" {
		name += container
	} else {
		name += "unknown"
	}
	return name
}
