-- Harden audit_logs RLS policy with NULLIF.
-- org_id is TEXT (not UUID) in audit_logs to support the "platform" org and
-- cross-tenant identity events, so the comparison stays text = text.
DROP POLICY IF EXISTS tenant_isolation ON audit_logs;
CREATE POLICY tenant_isolation ON audit_logs
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), ''));
