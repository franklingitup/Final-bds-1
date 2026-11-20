-- Revert: restore the original (broken) trigger that blocks all DELETEs.
CREATE OR REPLACE FUNCTION prevent_release_modification()
RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.revision != NEW.revision OR OLD.image != NEW.image OR OLD.config != NEW.config THEN
            RAISE EXCEPTION 'Releases are immutable; only status fields may be updated';
        END IF;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'Releases are immutable';
END;
$$ LANGUAGE plpgsql;
