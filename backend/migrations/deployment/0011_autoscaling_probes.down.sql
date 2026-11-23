ALTER TABLE deployments
  DROP COLUMN IF EXISTS autoscaling_enabled,
  DROP COLUMN IF EXISTS min_replicas,
  DROP COLUMN IF EXISTS max_replicas,
  DROP COLUMN IF EXISTS cpu_target_percent,
  DROP COLUMN IF EXISTS liveness_probe,
  DROP COLUMN IF EXISTS readiness_probe,
  DROP COLUMN IF EXISTS startup_probe,
  DROP COLUMN IF EXISTS secret_mounts,
  DROP COLUMN IF EXISTS custom_labels,
  DROP COLUMN IF EXISTS service_account_name;
