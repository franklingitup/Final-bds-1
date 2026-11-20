-- Revert projects RLS policy to pre-NULLIF form.
DROP POLICY IF EXISTS tenant_isolation ON projects;
CREATE POLICY tenant_isolation ON projects
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
