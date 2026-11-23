-- Phase 4.3: Autoscaling (HPA) fields
-- Phase 4.4: Health probe fields
-- Phase 4.5: Secret volume mounts, custom labels, service account

ALTER TABLE deployments
  -- Autoscaling
  ADD COLUMN IF NOT EXISTS autoscaling_enabled  BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS min_replicas         INT,       -- min pods when HPA is enabled
  ADD COLUMN IF NOT EXISTS max_replicas         INT,       -- max pods when HPA is enabled
  ADD COLUMN IF NOT EXISTS cpu_target_percent   INT,       -- HPA CPU utilization target (1-100)

  -- Health probes (stored as JSONB to allow optional sub-fields)
  ADD COLUMN IF NOT EXISTS liveness_probe       JSONB,     -- {path, port, initialDelaySeconds, periodSeconds}
  ADD COLUMN IF NOT EXISTS readiness_probe      JSONB,     -- {path, port, initialDelaySeconds, periodSeconds}
  ADD COLUMN IF NOT EXISTS startup_probe        JSONB,     -- {path, port, failureThreshold, periodSeconds}

  -- Secret volume mounts (array of {secretId, mountPath})
  ADD COLUMN IF NOT EXISTS secret_mounts        JSONB NOT NULL DEFAULT '[]'::jsonb,

  -- Custom labels applied to the K8s Deployment and Pods
  ADD COLUMN IF NOT EXISTS custom_labels        JSONB NOT NULL DEFAULT '{}'::jsonb,

  -- Kubernetes ServiceAccount name to bind to pods
  ADD COLUMN IF NOT EXISTS service_account_name TEXT;
