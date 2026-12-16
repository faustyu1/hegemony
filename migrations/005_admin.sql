ALTER TABLE world ADD COLUMN paused boolean NOT NULL DEFAULT false;
ALTER TABLE countries ADD COLUMN archived_at timestamptz;
ALTER TABLE countries ALTER COLUMN capital_id DROP NOT NULL;
ALTER TABLE countries ADD CONSTRAINT active_capital CHECK ((archived_at IS NULL) = (capital_id IS NOT NULL));
DROP INDEX country_names;
DROP INDEX country_colors;
CREATE UNIQUE INDEX country_names ON countries(lower(name)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX country_colors ON countries(lower(color)) WHERE archived_at IS NULL;

CREATE TABLE admin_actions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor text NOT NULL,
    request_key text NOT NULL,
    fingerprint bytea NOT NULL,
    tick bigint NOT NULL,
    action text NOT NULL,
    country_id bigint REFERENCES countries,
    details jsonb NOT NULL,
    backup text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(actor,request_key)
);
CREATE TRIGGER admin_action_lock BEFORE UPDATE OR DELETE OR TRUNCATE ON admin_actions
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_event_change();
