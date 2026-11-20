-- Harden secrets-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON secrets;
CREATE POLICY tenant_isolation ON secrets
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON secret_access_logs;
CREATE POLICY tenant_isolation ON secret_access_logs
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
