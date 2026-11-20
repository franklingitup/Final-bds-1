-- Harden provisioning-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON cloud_credentials;
CREATE POLICY tenant_isolation ON cloud_credentials
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON cluster_templates;
CREATE POLICY tenant_isolation ON cluster_templates
    USING (org_id IS NULL OR org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON provisioning_requests;
CREATE POLICY tenant_isolation ON provisioning_requests
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON install_sessions;
CREATE POLICY tenant_isolation ON install_sessions
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON provisioning_events;
CREATE POLICY tenant_isolation ON provisioning_events
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON bootstrap_tokens;
CREATE POLICY tenant_isolation ON bootstrap_tokens
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
