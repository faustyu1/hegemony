ALTER TABLE countries
 ADD COLUMN hunger_days integer NOT NULL DEFAULT 0 CHECK(hunger_days>=0),
 ADD COLUMN idle_days integer NOT NULL DEFAULT 0 CHECK(idle_days>=0),
 ADD COLUMN collapse_reason text CHECK (collapse_reason IN ('hunger','abandoned'));
CREATE TABLE ruins(
 province integer PRIMARY KEY REFERENCES provinces,
 former_id bigint NOT NULL UNIQUE REFERENCES countries,
 since bigint NOT NULL,
 expires bigint NOT NULL CHECK(expires=since+15)
);
CREATE INDEX member_activity ON members(country_id,active_at DESC);
CREATE TABLE web_logins (
 digest bytea PRIMARY KEY,
 browser bytea NOT NULL,
 verifier text NOT NULL,
 invite text NOT NULL,
 expires_at timestamptz NOT NULL
);
CREATE INDEX web_login_expiry ON web_logins(expires_at);
CREATE TABLE web_sessions (
 digest bytea PRIMARY KEY,
 actor bigint NOT NULL REFERENCES player_links(actor),
 expires_at timestamptz NOT NULL
);
CREATE INDEX web_session_expiry ON web_sessions(expires_at);
UPDATE world SET revision=revision+1;
