-- Workspace ownership model: every project has an explicit owner and a
-- visibility level controlling whether other org members can see it.
--
-- owner_id is backfilled from created_by so existing projects keep their
-- creator as owner. visibility defaults to 'org' at the column level so
-- existing projects remain visible to the whole org exactly as before this
-- migration (nothing already shared becomes invisible); the application
-- always explicitly sets 'private' when creating a *new* project going
-- forward, regardless of this column default.

ALTER TABLE projects ADD COLUMN IF NOT EXISTS owner_id UUID;
UPDATE projects SET owner_id = created_by WHERE owner_id IS NULL;

ALTER TABLE projects ADD COLUMN IF NOT EXISTS visibility TEXT NOT NULL DEFAULT 'org';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'projects_visibility_check'
    ) THEN
        ALTER TABLE projects ADD CONSTRAINT projects_visibility_check
            CHECK (visibility IN ('private', 'org'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS projects_owner_idx ON projects (owner_id);
