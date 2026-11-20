-- Harden build-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON git_repositories;
CREATE POLICY tenant_isolation ON git_repositories
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON builds;
CREATE POLICY tenant_isolation ON builds
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON build_logs;
CREATE POLICY tenant_isolation ON build_logs
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON build_artifacts;
CREATE POLICY tenant_isolation ON build_artifacts
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON github_connections;
CREATE POLICY tenant_isolation ON github_connections
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON github_repositories;
CREATE POLICY tenant_isolation ON github_repositories
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON github_webhooks;
CREATE POLICY tenant_isolation ON github_webhooks
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON github_webhook_deliveries;
CREATE POLICY tenant_isolation ON github_webhook_deliveries
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
