-- A Kubernetes namespace on a given cluster must belong to exactly one
-- project. Environments are scoped to applications, which are scoped to
-- projects, so enforcing uniqueness of (cluster_id, namespace) across all
-- environments transitively guarantees no two different projects'
-- applications can both claim the same namespace on the same cluster.
--
-- No existing rows violate this as of writing (verified before adding this
-- migration); if a future environment create/update attempts to reuse a
-- namespace already claimed on that cluster, it is rejected with a 409 at
-- the application layer (see environment_store.go) and this constraint is
-- the database-level backstop.

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'environments_cluster_namespace_uniq'
    ) THEN
        ALTER TABLE environments
            ADD CONSTRAINT environments_cluster_namespace_uniq UNIQUE (cluster_id, namespace);
    END IF;
END $$;
