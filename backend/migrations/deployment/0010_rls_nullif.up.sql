-- Harden deployment-schema RLS policies with NULLIF.
-- Guards check table existence so the migration is safe even on DBs where the
-- pipeline tables were not created (duplicate 0002_* migration-version issue).

DO $$ BEGIN
  DROP POLICY IF EXISTS tenant_isolation ON applications;
  CREATE POLICY tenant_isolation ON applications
      USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
END $$;

DO $$ BEGIN
  DROP POLICY IF EXISTS tenant_isolation ON deployments;
  CREATE POLICY tenant_isolation ON deployments
      USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
END $$;

DO $$ BEGIN
  DROP POLICY IF EXISTS tenant_isolation ON releases;
  CREATE POLICY tenant_isolation ON releases
      USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'desired_states') THEN
    DROP POLICY IF EXISTS tenant_isolation ON desired_states;
    CREATE POLICY tenant_isolation ON desired_states
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'pipeline_runs') THEN
    DROP POLICY IF EXISTS tenant_isolation ON pipeline_runs;
    CREATE POLICY tenant_isolation ON pipeline_runs
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'pipeline_events') THEN
    DROP POLICY IF EXISTS tenant_isolation ON pipeline_events;
    CREATE POLICY tenant_isolation ON pipeline_events
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'deployment_metrics') THEN
    DROP POLICY IF EXISTS tenant_isolation ON deployment_metrics;
    CREATE POLICY tenant_isolation ON deployment_metrics
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'deployment_processed_events') THEN
    DROP POLICY IF EXISTS tenant_isolation ON deployment_processed_events;
    CREATE POLICY tenant_isolation ON deployment_processed_events
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'rollout_status') THEN
    DROP POLICY IF EXISTS tenant_isolation ON rollout_status;
    CREATE POLICY tenant_isolation ON rollout_status
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'argo_applications') THEN
    DROP POLICY IF EXISTS tenant_isolation ON argo_applications;
    CREATE POLICY tenant_isolation ON argo_applications
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'environments') THEN
    DROP POLICY IF EXISTS tenant_isolation ON environments;
    CREATE POLICY tenant_isolation ON environments
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = 'public' AND tablename = 'promotion_requests') THEN
    DROP POLICY IF EXISTS tenant_isolation ON promotion_requests;
    CREATE POLICY tenant_isolation ON promotion_requests
        USING (org_id = NULLIF(current_setting('app.current_org_id', true), '')::uuid);
  END IF;
END $$;
