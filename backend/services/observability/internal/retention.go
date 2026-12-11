package observability

import (
	"context"
	"log/slog"
	"time"

	"github.com/bdsplatform/platform/backend/libs/database"
)

// RetentionConfig controls how metric samples age out of full resolution and
// are eventually deleted. Defaults match the Stage 2 proposal: raw samples for
// 24h, 5-minute-bucket averages beyond that, total retention of 30 days.
type RetentionConfig struct {
	// RawRetention is how long samples are kept at full (per-collection-cycle)
	// resolution before being downsampled.
	RawRetention time.Duration
	// DownsampleBucket is the bucket width used when averaging samples older
	// than RawRetention.
	DownsampleBucket time.Duration
	// TotalRetentionDays is the age (in days) at which even downsampled
	// samples are deleted permanently.
	TotalRetentionDays int
	// Interval is how often the job runs.
	Interval time.Duration
}

// DefaultRetentionConfig returns the Stage 2 recommendation.
func DefaultRetentionConfig() RetentionConfig {
	return RetentionConfig{
		RawRetention:       24 * time.Hour,
		DownsampleBucket:   5 * time.Minute,
		TotalRetentionDays: 30,
		Interval:           1 * time.Hour,
	}
}

// RetentionJob periodically downsamples and deletes old metric samples across
// every organization that has data. It is the storage half of the "reuse
// metric_samples, add a retention/downsample job" decision.
type RetentionJob struct {
	db      *database.DB
	tenant  TenantRunner
	samples MetricSampleStore
	cfg     RetentionConfig
	log     *slog.Logger
}

// NewRetentionJob creates a retention job. db is used only to enumerate the
// distinct organizations present in metric_samples (a cross-tenant operation
// outside the normal per-request RLS scoping).
func NewRetentionJob(db *database.DB, tenant TenantRunner, samples MetricSampleStore, cfg RetentionConfig, log *slog.Logger) *RetentionJob {
	if log == nil {
		log = slog.Default()
	}
	if cfg.RawRetention <= 0 {
		cfg = DefaultRetentionConfig()
	}
	return &RetentionJob{db: db, tenant: tenant, samples: samples, cfg: cfg, log: log}
}

// Run blocks, executing RunOnce immediately and then on cfg.Interval, until ctx
// is cancelled.
func (j *RetentionJob) Run(ctx context.Context) {
	j.RunOnce(ctx)

	ticker := time.NewTicker(j.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			j.RunOnce(ctx)
		}
	}
}

// RunOnce downsamples and trims retention for every organization with metric
// samples. Each organization's work is independent; a failure for one
// organization is logged and does not prevent the others from running.
func (j *RetentionJob) RunOnce(ctx context.Context) {
	orgIDs, err := j.listOrgIDs(ctx)
	if err != nil {
		j.log.Error("retention: failed to list organizations", "error", err)
		return
	}

	cutoff := time.Now().Add(-j.cfg.RawRetention)

	for _, orgID := range orgIDs {
		err := j.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
			collapsed, err := j.samples.Downsample(ctx, cutoff, j.cfg.DownsampleBucket)
			if err != nil {
				return err
			}
			if collapsed > 0 {
				j.log.Info("retention: downsampled metric samples", "org_id", orgID, "raw_samples_collapsed", collapsed)
			}
			return j.samples.DeleteOld(ctx, j.cfg.TotalRetentionDays)
		})
		if err != nil {
			j.log.Error("retention: failed for organization", "org_id", orgID, "error", err)
		}
	}
}

// listOrgIDs returns every distinct org_id present in metric_samples. This
// table has no FORCE ROW LEVEL SECURITY, so the owning service role can read
// across tenants for this maintenance task only; no request path uses this.
func (j *RetentionJob) listOrgIDs(ctx context.Context) ([]string, error) {
	rows, err := j.db.Pool.Query(ctx, "SELECT DISTINCT org_id::text FROM metric_samples")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
