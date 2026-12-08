CREATE TABLE IF NOT EXISTS cluster_pods (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    cluster_id UUID NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    namespace TEXT NOT NULL,
    name TEXT NOT NULL,
    phase TEXT NOT NULL,
    ready_containers INTEGER NOT NULL DEFAULT 0,
    total_containers INTEGER NOT NULL DEFAULT 0,
    restart_count INTEGER NOT NULL DEFAULT 0,
    node_name TEXT NOT NULL DEFAULT '',
    pod_created_at TIMESTAMPTZ NOT NULL,
    owner_kind TEXT NOT NULL DEFAULT '',
    owner_name TEXT NOT NULL DEFAULT '',
    deployment_id TEXT,
    snapshot_id UUID NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (cluster_id, namespace, name)
);

CREATE INDEX IF NOT EXISTS idx_cluster_pods_org_cluster ON cluster_pods (org_id, cluster_id);
CREATE INDEX IF NOT EXISTS idx_cluster_pods_cluster_phase ON cluster_pods (cluster_id, phase);
CREATE INDEX IF NOT EXISTS idx_cluster_pods_cluster_namespace ON cluster_pods (cluster_id, namespace);
CREATE INDEX IF NOT EXISTS idx_cluster_pods_deployment ON cluster_pods (cluster_id, deployment_id) WHERE deployment_id IS NOT NULL;

ALTER TABLE cluster_pods ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS cluster_pods_tenant_isolation ON cluster_pods;
CREATE POLICY cluster_pods_tenant_isolation ON cluster_pods
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
ALTER TABLE cluster_pods FORCE ROW LEVEL SECURITY;
