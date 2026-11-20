-- Revert: restore original (non-NULLIF) RLS policies.
DROP POLICY IF EXISTS tenant_isolation ON organizations;
CREATE POLICY tenant_isolation ON organizations
    USING (id = current_setting('app.current_org_id', true)::uuid);

DROP POLICY IF EXISTS tenant_isolation ON organization_members;
CREATE POLICY tenant_isolation ON organization_members
    USING (org_id = current_setting('app.current_org_id', true)::uuid);

DROP POLICY IF EXISTS tenant_isolation ON organization_invitations;
CREATE POLICY tenant_isolation ON organization_invitations
    USING (org_id = current_setting('app.current_org_id', true)::uuid);
