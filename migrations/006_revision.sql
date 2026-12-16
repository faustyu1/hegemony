ALTER TABLE world ADD COLUMN revision bigint NOT NULL DEFAULT 1;
-- A successful command changes the revision in its own transaction.
CREATE FUNCTION mark_world_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE world SET revision=revision+1;
    RETURN NEW;
END $$;
CREATE TRIGGER command_revision AFTER INSERT ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION mark_world_changed();
CREATE TRIGGER admin_revision AFTER INSERT ON admin_actions
    FOR EACH ROW EXECUTE FUNCTION mark_world_changed();
