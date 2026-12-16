ALTER TABLE ally_invites DROP CONSTRAINT ally_invites_target_key,
 ADD CONSTRAINT ally_invite_pair UNIQUE(alliance_id,target);
CREATE INDEX foundations ON audit_logs(tg_id) WHERE action='found';
-- The reminder can arrive without a player command or day rollover.
CREATE TRIGGER reminder_revision AFTER INSERT ON reminders
 FOR EACH ROW EXECUTE FUNCTION mark_world_changed();
