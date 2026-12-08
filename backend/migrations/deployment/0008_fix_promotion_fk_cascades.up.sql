-- Fix promotion_requests FK constraints: RESTRICT → CASCADE.
--
-- Migration 0006 declared ON DELETE RESTRICT on release_id,
-- from_environment_id, and to_environment_id. That choice is semantically
-- broken for the project-delete cascade path:
--
--   DELETE project
--     → CASCADE → applications
--       → CASCADE → deployments
--         → CASCADE → releases
--           → BLOCKED by promotion_requests.release_id RESTRICT  ← wrong
--       → CASCADE → environments
--         → BLOCKED by promotion_requests.from/to_environment_id RESTRICT ← wrong
--       → CASCADE → promotion_requests (would have cleaned them up)
--
-- Postgres processes cascades depth-first within a single transaction. The
-- RESTRICT check fires before the application-level CASCADE removes the
-- promotion_requests rows, causing a FK violation even though the rows
-- would eventually be removed in the same transaction.
--
-- The correct fix is CASCADE on all three columns. When an entire project
-- (or application, deployment, environment) is deleted, all dependent
-- promotion requests disappear as part of the same intentional destructive
-- action. Protection against *direct* environment deletion while a pending
-- promotion references it belongs at the service layer (pre-delete check),
-- not at the DB layer via RESTRICT.
--
-- Note: releases have no direct-delete HTTP endpoint; they are only deleted
-- via cascade from deployments, so CASCADE on release_id has no downside.

ALTER TABLE promotion_requests
    DROP CONSTRAINT IF EXISTS promotion_requests_release_id_fkey,
    DROP CONSTRAINT IF EXISTS promotion_requests_from_environment_id_fkey,
    DROP CONSTRAINT IF EXISTS promotion_requests_to_environment_id_fkey;

ALTER TABLE promotion_requests
    ADD CONSTRAINT promotion_requests_release_id_fkey
        FOREIGN KEY (release_id) REFERENCES releases(id) ON DELETE CASCADE,
    ADD CONSTRAINT promotion_requests_from_environment_id_fkey
        FOREIGN KEY (from_environment_id) REFERENCES environments(id) ON DELETE CASCADE,
    ADD CONSTRAINT promotion_requests_to_environment_id_fkey
        FOREIGN KEY (to_environment_id) REFERENCES environments(id) ON DELETE CASCADE;
