-- Harden all tenant-schema RLS policies.
-- Replace current_setting(...)::uuid with NULLIF(current_setting(...), '')::uuid so
-- an empty app.current_org_id (possible on bare pool connections) produces NULL
-- rather than "invalid input syntax for type uuid".

DROP POLICY IF EXISTS tenant_isolation ON organizations;
CREATE POLICY tenant_isolation ON organizations
    USING (id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON organization_members;
CREATE POLICY tenant_isolation ON organization_members
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);

DROP POLICY IF EXISTS tenant_isolation ON organization_invitations;
CREATE POLICY tenant_isolation ON organization_invitations
    USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
