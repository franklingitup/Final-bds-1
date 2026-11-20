-- Harden observability-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON metric_definitions;
CREATE POLICY tenant_isolation ON metric_definitions
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON metric_samples;
CREATE POLICY tenant_isolation ON metric_samples
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON log_streams;
CREATE POLICY tenant_isolation ON log_streams
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON log_queries;
CREATE POLICY tenant_isolation ON log_queries
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON dashboards;
CREATE POLICY tenant_isolation ON dashboards
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON health_checks;
CREATE POLICY tenant_isolation ON health_checks
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON observability_events;
CREATE POLICY tenant_isolation ON observability_events
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON alert_rules;
CREATE POLICY tenant_isolation ON alert_rules
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON alert_history;
CREATE POLICY tenant_isolation ON alert_history
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
