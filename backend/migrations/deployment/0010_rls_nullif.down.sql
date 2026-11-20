DROP POLICY IF EXISTS tenant_isolation ON applications;
CREATE POLICY tenant_isolation ON applications
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON deployments;
CREATE POLICY tenant_isolation ON deployments
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON releases;
CREATE POLICY tenant_isolation ON releases
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON desired_states;
CREATE POLICY tenant_isolation ON desired_states
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON pipeline_runs;
CREATE POLICY tenant_isolation ON pipeline_runs
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON pipeline_events;
CREATE POLICY tenant_isolation ON pipeline_events
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON deployment_metrics;
CREATE POLICY tenant_isolation ON deployment_metrics
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON deployment_processed_events;
CREATE POLICY tenant_isolation ON deployment_processed_events
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON rollout_status;
CREATE POLICY tenant_isolation ON rollout_status
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON argo_applications;
CREATE POLICY tenant_isolation ON argo_applications
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON environments;
CREATE POLICY tenant_isolation ON environments
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
DROP POLICY IF EXISTS tenant_isolation ON promotion_requests;
CREATE POLICY tenant_isolation ON promotion_requests
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
