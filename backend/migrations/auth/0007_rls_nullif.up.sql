-- Harden auth-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON service_accounts;
CREATE POLICY tenant_isolation ON service_accounts
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON api_tokens;
CREATE POLICY tenant_isolation ON api_tokens
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON org_sso_configs;
CREATE POLICY tenant_isolation ON org_sso_configs
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON sso_login_states;
CREATE POLICY tenant_isolation ON sso_login_states
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON sso_exchange_codes;
CREATE POLICY tenant_isolation ON sso_exchange_codes
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
