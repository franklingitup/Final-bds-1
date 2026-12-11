ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_visibility_check;
DROP INDEX IF EXISTS projects_owner_idx;
ALTER TABLE projects DROP COLUMN IF EXISTS visibility;
ALTER TABLE projects DROP COLUMN IF EXISTS owner_id;
