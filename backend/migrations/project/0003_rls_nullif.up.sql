-- Harden project-schema RLS policies with NULLIF.
DROP POLICY IF EXISTS tenant_isolation ON project_members;
CREATE POLICY tenant_isolation ON project_members
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
