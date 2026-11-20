-- Fix releases_immutable trigger: allow DELETE, block only content mutations.
--
-- The original prevent_release_modification() function raised an exception on
-- ANY delete — including cascade deletes triggered by removing a parent
-- deployment, application, or project. This made DeleteProject permanently
-- broken for any project that had deployment history: the cascade reached
-- releases, the trigger fired, and the entire transaction was aborted.
--
-- The immutability guarantee is about CONTENT (revision, image, config may not
-- be edited after a release is created). It says nothing about whether a
-- release row can be REMOVED when its parent is destroyed. That is a normal
-- and expected operation.
--
-- Fix: on DELETE, return OLD (allow the delete to proceed) instead of raising
-- an exception.
CREATE OR REPLACE FUNCTION prevent_release_modification()
RETURNS TRIGGER AS $$
BEGIN
    -- Allow status/metadata updates; block content edits.
    IF TG_OP = 'UPDATE' THEN
        IF OLD.revision != NEW.revision OR OLD.image != NEW.image OR OLD.config != NEW.config THEN
            RAISE EXCEPTION 'Releases are immutable; only status fields may be updated';
        END IF;
        RETURN NEW;
    END IF;
    -- DELETE: allow it. Cascade deletes from parent resources (deployment,
    -- application, project) must be able to remove release rows.
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;
