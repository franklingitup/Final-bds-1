BEGIN;

-- ============================================================
-- build: 0004_rls_nullif
-- ============================================================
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

INSERT INTO schema_migrations_build (version, name) VALUES (4, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- domain: 0002_rls_nullif
-- ============================================================
DROP POLICY IF EXISTS tenant_isolation ON domains;
CREATE POLICY tenant_isolation ON domains
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON certificates;
CREATE POLICY tenant_isolation ON certificates
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON acme_challenges;
CREATE POLICY tenant_isolation ON acme_challenges
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON ingress_records;
CREATE POLICY tenant_isolation ON ingress_records
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON domain_events;
CREATE POLICY tenant_isolation ON domain_events
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

INSERT INTO schema_migrations_domain (version, name) VALUES (2, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- notification: 0003_rls_nullif
-- ============================================================
DROP POLICY IF EXISTS tenant_isolation ON notification_channels;
CREATE POLICY tenant_isolation ON notification_channels
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notification_templates;
CREATE POLICY tenant_isolation ON notification_templates
    USING (org_id IS NULL OR org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notification_preferences;
CREATE POLICY tenant_isolation ON notification_preferences
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notifications;
CREATE POLICY tenant_isolation ON notifications
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notification_deliveries;
CREATE POLICY tenant_isolation ON notification_deliveries
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notification_dlq;
CREATE POLICY tenant_isolation ON notification_dlq
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON webhook_subscriptions;
CREATE POLICY tenant_isolation ON webhook_subscriptions
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON notification_processed_events;
CREATE POLICY tenant_isolation ON notification_processed_events
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

INSERT INTO schema_migrations_notification (version, name) VALUES (3, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- observability: 0002_rls_nullif
-- ============================================================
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

INSERT INTO schema_migrations_observability (version, name) VALUES (2, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- provisioning: 0002_rls_nullif
-- ============================================================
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

INSERT INTO schema_migrations_provisioning (version, name) VALUES (2, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- secrets: 0003_rls_nullif
-- ============================================================
DROP POLICY IF EXISTS tenant_isolation ON secrets;
CREATE POLICY tenant_isolation ON secrets
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON secret_access_logs;
CREATE POLICY tenant_isolation ON secret_access_logs
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

INSERT INTO schema_migrations_secrets (version, name) VALUES (3, 'rls_nullif') ON CONFLICT DO NOTHING;

-- ============================================================
-- project: 0004_rls_nullif_projects
-- ============================================================
DROP POLICY IF EXISTS tenant_isolation ON projects;
CREATE POLICY tenant_isolation ON projects
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

INSERT INTO schema_migrations_project (version, name) VALUES (4, 'rls_nullif_projects') ON CONFLICT DO NOTHING;

COMMIT;
