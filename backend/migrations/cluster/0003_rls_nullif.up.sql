-- Harden cluster-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON clusters;
CREATE POLICY tenant_isolation ON clusters
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON cluster_registration_tokens;
CREATE POLICY tenant_isolation ON cluster_registration_tokens
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON cluster_heartbeats;
CREATE POLICY tenant_isolation ON cluster_heartbeats
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
