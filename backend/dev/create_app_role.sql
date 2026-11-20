-- Creates the platform_app application role (NOSUPERUSER NOBYPASSRLS).
-- Run once against the development database; docker-compose init will
-- provision it automatically on fresh environments.
--
-- The existing 'platform' role remains as the migration/superuser role.

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'platform_app') THEN
        CREATE ROLE platform_app LOGIN PASSWORD 'platform_app' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
    END IF;
END
$$;

-- Schema access
GRANT CONNECT ON DATABASE platform TO platform_app;
GRANT USAGE ON SCHEMA public TO platform_app;

-- Table privileges: allow application DML
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO platform_app;

-- Sequence privileges: needed for serial/identity columns
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO platform_app;

-- Function / procedure privileges
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO platform_app;
GRANT EXECUTE ON ALL PROCEDURES IN SCHEMA public TO platform_app;

-- Default privileges: apply to future tables/sequences created by platform (migrator)
ALTER DEFAULT PRIVILEGES FOR ROLE platform IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO platform_app;

ALTER DEFAULT PRIVILEGES FOR ROLE platform IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO platform_app;
