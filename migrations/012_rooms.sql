ALTER TABLE web_logins ADD COLUMN IF NOT EXISTS room_code text NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS display_name text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS rooms (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code text UNIQUE NOT NULL CHECK (code ~ '^[a-z0-9]{6,16}$'),
    name text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 64),
    visibility text NOT NULL CHECK (visibility IN ('public', 'private')),
    status text NOT NULL DEFAULT 'lobby' CHECK (status IN ('lobby', 'running', 'finished')),
    host_actor bigint NOT NULL REFERENCES profiles(id),
    max_players integer NOT NULL DEFAULT 16 CHECK (max_players BETWEEN 2 AND 64),
    allow_late_join boolean NOT NULL DEFAULT false,
    season_days integer NOT NULL DEFAULT 60 CHECK (season_days BETWEEN 5 AND 365),
    tick_interval_minutes integer NOT NULL DEFAULT 180 CHECK (tick_interval_minutes BETWEEN 1 AND 1440),
    night_pause boolean NOT NULL DEFAULT true,
    map_config jsonb NOT NULL,
    map_stats jsonb NOT NULL,
    map_data jsonb NOT NULL,
    schema_name text UNIQUE,
    revision bigint NOT NULL DEFAULT 1,
    tick bigint NOT NULL DEFAULT 0,
    paused boolean NOT NULL DEFAULT false,
    next_tick_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS rooms_public_list ON rooms(status, visibility, created_at DESC);
CREATE INDEX IF NOT EXISTS rooms_running_clock ON rooms(next_tick_at) WHERE status = 'running' AND NOT paused;

CREATE TABLE IF NOT EXISTS room_members (
    room_id bigint NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    actor bigint NOT NULL REFERENCES profiles(id),
    role text NOT NULL DEFAULT 'player' CHECK (role IN ('host', 'player')),
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (room_id, actor)
);
CREATE INDEX IF NOT EXISTS room_members_actor ON room_members(actor, joined_at DESC);
