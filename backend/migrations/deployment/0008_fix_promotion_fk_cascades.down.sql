-- Revert: CASCADE → RESTRICT (restores the broken 0006 behavior).
ALTER TABLE promotion_requests
    DROP CONSTRAINT promotion_requests_release_id_fkey,
    DROP CONSTRAINT promotion_requests_from_environment_id_fkey,
    DROP CONSTRAINT promotion_requests_to_environment_id_fkey;

ALTER TABLE promotion_requests
    ADD CONSTRAINT promotion_requests_release_id_fkey
        FOREIGN KEY (release_id) REFERENCES releases(id) ON DELETE RESTRICT,
    ADD CONSTRAINT promotion_requests_from_environment_id_fkey
        FOREIGN KEY (from_environment_id) REFERENCES environments(id) ON DELETE RESTRICT,
    ADD CONSTRAINT promotion_requests_to_environment_id_fkey
        FOREIGN KEY (to_environment_id) REFERENCES environments(id) ON DELETE RESTRICT;
