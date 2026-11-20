-- Harden projects table RLS policy with NULLIF (project_members was covered in 0003).
DROP POLICY IF EXISTS tenant_isolation ON projects;
CREATE POLICY tenant_isolation ON projects
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
