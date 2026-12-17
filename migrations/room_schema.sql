CREATE TABLE world (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    tick bigint NOT NULL DEFAULT 0 CHECK (tick >= 0),
    geography jsonb NOT NULL,
    paused boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL DEFAULT 1,
    next_tick_at timestamptz,
    final_ranking jsonb,
    event text NOT NULL DEFAULT '',
    event_until bigint NOT NULL DEFAULT 0,
    season_end_tick bigint NOT NULL DEFAULT 60,
    tick_interval_minutes integer NOT NULL DEFAULT 180 CHECK (tick_interval_minutes BETWEEN 1 AND 1440),
    night_pause boolean NOT NULL DEFAULT true
);

CREATE TABLE countries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 64),
    color text NOT NULL CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
    emblem text NOT NULL DEFAULT '' CHECK (char_length(emblem) <= 16),
    flag text NOT NULL DEFAULT 'stripe' CHECK (flag IN ('stripe','cross','diamond','diagonal')),
    capital_id integer UNIQUE,
    gold bigint NOT NULL DEFAULT 60000 CHECK (gold >= 0),
    food bigint NOT NULL DEFAULT 12000 CHECK (food >= 0),
    industry bigint NOT NULL DEFAULT 4000 CHECK (industry >= 0),
    happiness integer NOT NULL DEFAULT 8000 CHECK (happiness BETWEEN 0 AND 10000),
    tax_rate integer NOT NULL DEFAULT 1500 CHECK (tax_rate BETWEEN 0 AND 5000),
    borders_open boolean NOT NULL DEFAULT true,
    quarantine integer NOT NULL DEFAULT 4 CHECK (quarantine BETWEEN 0 AND 4),
    report jsonb,
    archived_at timestamptz,
    recruiting boolean NOT NULL DEFAULT false,
    economy smallint NOT NULL DEFAULT 0 CHECK (economy BETWEEN 0 AND 4),
    military smallint NOT NULL DEFAULT 0 CHECK (military BETWEEN 0 AND 4),
    state_level smallint NOT NULL DEFAULT 0 CHECK (state_level BETWEEN 0 AND 4),
    relocations smallint NOT NULL DEFAULT 0 CHECK (relocations BETWEEN 0 AND 2),
    sick_until bigint NOT NULL DEFAULT 0,
    underground boolean NOT NULL DEFAULT false,
    resistance integer NOT NULL DEFAULT 0 CHECK (resistance BETWEEN 0 AND 8),
    hunger_days integer NOT NULL DEFAULT 0 CHECK (hunger_days >= 0),
    idle_days integer NOT NULL DEFAULT 0 CHECK (idle_days >= 0),
    collapse_reason text CHECK (collapse_reason IN ('hunger','abandoned')),
    is_bot boolean NOT NULL DEFAULT false,
    ready_tick bigint NOT NULL DEFAULT 0,
    CONSTRAINT active_capital CHECK ((archived_at IS NULL AND NOT underground) = (capital_id IS NOT NULL))
);
CREATE UNIQUE INDEX country_names ON countries(lower(name)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX country_colors ON countries(lower(color)) WHERE archived_at IS NULL;

CREATE TABLE members (
    tg_id bigint PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    role text NOT NULL CHECK (role IN ('owner','general','minister_foreign','minister_economy','citizen')),
    active_at timestamptz NOT NULL DEFAULT now(),
    last_action_tick bigint NOT NULL DEFAULT -1
);
CREATE UNIQUE INDEX offices ON members(country_id, role) WHERE role <> 'citizen';
CREATE INDEX member_activity ON members(country_id, active_at DESC);

CREATE TABLE provinces (
    id integer PRIMARY KEY,
    country_id bigint REFERENCES countries,
    population integer NOT NULL DEFAULT 0 CHECK (population >= 0),
    soldiers integer NOT NULL DEFAULT 0 CHECK (soldiers BETWEEN 0 AND 20),
    growth integer NOT NULL DEFAULT 0 CHECK (growth BETWEEN 0 AND 99),
    buildings text[] NOT NULL DEFAULT '{}' CHECK (cardinality(buildings) <= 5),
    tanks integer NOT NULL DEFAULT 0 CHECK (tanks BETWEEN 0 AND 3),
    cruisers integer NOT NULL DEFAULT 0 CHECK (cruisers BETWEEN 0 AND 2),
    radiation bigint NOT NULL DEFAULT 0,
    moved integer[] NOT NULL DEFAULT '{0,0,0}',
    is_hub boolean NOT NULL DEFAULT false,
    UNIQUE(id, country_id)
);
ALTER TABLE countries ADD CONSTRAINT owns_capital FOREIGN KEY (capital_id, id)
    REFERENCES provinces(id, country_id) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE frontiers (
    a integer REFERENCES provinces,
    b integer REFERENCES provinces,
    river boolean NOT NULL,
    bridge boolean NOT NULL DEFAULT false,
    PRIMARY KEY(a, b),
    CHECK (a < b),
    CHECK (NOT bridge OR river)
);
CREATE VIEW neighbors AS
    SELECT a AS src, b AS dst, river, bridge FROM frontiers
    UNION ALL
    SELECT b, a, river, bridge FROM frontiers;

CREATE TABLE audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tick bigint NOT NULL,
    tg_id bigint NOT NULL,
    key text NOT NULL,
    action text NOT NULL,
    fingerprint bytea NOT NULL,
    receipt jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tg_id, key)
);
CREATE INDEX foundations ON audit_logs(tg_id) WHERE action = 'found';

CREATE TABLE tick_reports (
    tick bigint NOT NULL,
    country_id bigint NOT NULL REFERENCES countries,
    details jsonb NOT NULL,
    PRIMARY KEY (tick, country_id)
);

CREATE TABLE market_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    side text NOT NULL CHECK (side IN ('buy','sell')),
    resource text NOT NULL CHECK (resource IN ('food','industry')),
    quantity integer NOT NULL CHECK (quantity BETWEEN 1 AND 100),
    expires_tick bigint NOT NULL,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','filled','cancelled','expired')),
    unit_price bigint NOT NULL DEFAULT 0
);
CREATE INDEX order_book ON market_orders(resource, quantity, side, id) WHERE status = 'open';
CREATE INDEX country_orders ON market_orders(country_id) WHERE status = 'open';

CREATE FUNCTION event_tick() RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT coalesce(nullif(current_setting('game.tick', true), '')::bigint, tick) FROM world
$$;

CREATE TABLE events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tick bigint NOT NULL DEFAULT event_tick(),
    command text NOT NULL DEFAULT coalesce(nullif(current_setting('game.command', true), ''), 'external'),
    kind text NOT NULL,
    source bigint,
    target bigint,
    province integer,
    gold bigint NOT NULL DEFAULT 0,
    food bigint NOT NULL DEFAULT 0,
    industry bigint NOT NULL DEFAULT 0,
    fee bigint NOT NULL DEFAULT 0 CHECK (fee >= 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recent_events ON events(tick, kind);
CREATE INDEX buyer_turnover ON events(source, tick) WHERE kind = 'trade';
CREATE INDEX seller_turnover ON events(target, tick) WHERE kind = 'trade';

CREATE FUNCTION balance_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO events(kind, target, gold, food, industry) VALUES ('opening', NEW.id, NEW.gold, NEW.food, NEW.industry);
    ELSIF (NEW.gold, NEW.food, NEW.industry) IS DISTINCT FROM (OLD.gold, OLD.food, OLD.industry) THEN
        INSERT INTO events(kind, target, gold, food, industry)
        VALUES (coalesce(nullif(current_setting('game.reason', true), ''), 'external'),
                NEW.id, NEW.gold - OLD.gold, NEW.food - OLD.food, NEW.industry - OLD.industry);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER balances AFTER INSERT OR UPDATE OF gold, food, industry ON countries
    FOR EACH ROW EXECUTE FUNCTION balance_event();

CREATE FUNCTION owner_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO events(kind, source, target, province)
    VALUES (CASE WHEN OLD.country_id IS NULL THEN 'settle' WHEN NEW.country_id IS NULL THEN 'release' ELSE 'capture' END,
            OLD.country_id, NEW.country_id, NEW.id);
    RETURN NEW;
END $$;
CREATE TRIGGER ownership AFTER UPDATE OF country_id ON provinces
    FOR EACH ROW WHEN (OLD.country_id IS DISTINCT FROM NEW.country_id) EXECUTE FUNCTION owner_event();

CREATE FUNCTION prevent_event_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'events are append-only';
END $$;
CREATE TRIGGER event_lock BEFORE UPDATE OR DELETE OR TRUNCATE ON events
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_event_change();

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
    UNIQUE(actor, request_key)
);
CREATE TRIGGER admin_action_lock BEFORE UPDATE OR DELETE OR TRUNCATE ON admin_actions
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_event_change();

CREATE FUNCTION mark_world_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE world SET revision = revision + 1;
    RETURN NEW;
END $$;
CREATE TRIGGER command_revision AFTER INSERT ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION mark_world_changed();
CREATE TRIGGER admin_revision AFTER INSERT ON admin_actions
    FOR EACH ROW EXECUTE FUNCTION mark_world_changed();

CREATE TABLE focuses (
    country_id bigint PRIMARY KEY REFERENCES countries,
    branch text NOT NULL CHECK (branch IN ('state','military','economy')),
    level integer NOT NULL CHECK (level BETWEEN 1 AND 4),
    due bigint NOT NULL
);

CREATE TABLE colonies (
    target integer PRIMARY KEY REFERENCES provinces,
    origin integer NOT NULL REFERENCES provinces,
    country_id bigint NOT NULL REFERENCES countries,
    due bigint NOT NULL
);

CREATE TABLE recruits (
    province integer REFERENCES provinces,
    country_id bigint NOT NULL REFERENCES countries,
    unit text NOT NULL CHECK (unit IN ('soldier','tank','cruiser')),
    quantity int NOT NULL CHECK (quantity BETWEEN 0 AND 20),
    progress integer NOT NULL DEFAULT 0,
    PRIMARY KEY(province, unit)
);

CREATE TABLE invites (
    code text PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    remaining integer NOT NULL CHECK (remaining BETWEEN 0 AND 10),
    expires_at timestamptz NOT NULL
);

CREATE TABLE applications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    actor bigint NOT NULL,
    expires bigint NOT NULL,
    UNIQUE(country_id, actor)
);

CREATE TABLE messages (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    actor bigint NOT NULL,
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 500),
    tick bigint NOT NULL,
    poll boolean NOT NULL DEFAULT false
);

CREATE TABLE votes (
    message_id bigint REFERENCES messages,
    actor bigint,
    yes boolean NOT NULL,
    PRIMARY KEY(message_id, actor)
);

CREATE TABLE alliances (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    tag text NOT NULL,
    leader bigint NOT NULL REFERENCES countries
);
CREATE UNIQUE INDEX alliance_names ON alliances(lower(name));
CREATE UNIQUE INDEX alliance_tags ON alliances(lower(tag));

CREATE TABLE allies (
    country_id bigint PRIMARY KEY REFERENCES countries,
    alliance_id bigint NOT NULL REFERENCES alliances ON DELETE CASCADE,
    joined bigint GENERATED ALWAYS AS IDENTITY
);

CREATE TABLE deposits (
    alliance_id bigint REFERENCES alliances ON DELETE CASCADE,
    country_id bigint REFERENCES countries,
    amount bigint NOT NULL CHECK (amount >= 0),
    PRIMARY KEY(alliance_id, country_id)
);

CREATE TABLE ally_invites (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    alliance_id bigint NOT NULL REFERENCES alliances ON DELETE CASCADE,
    target bigint NOT NULL REFERENCES countries,
    expires bigint NOT NULL,
    CONSTRAINT ally_invite_pair UNIQUE(alliance_id, target)
);

CREATE TABLE pacts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    a bigint NOT NULL REFERENCES countries,
    b bigint NOT NULL REFERENCES countries,
    kind text NOT NULL CHECK (kind IN ('war','peace','nap','trade_route')),
    active boolean NOT NULL DEFAULT false,
    expires bigint,
    duration int NOT NULL DEFAULT 0,
    working boolean NOT NULL DEFAULT false,
    CHECK (a <> b)
);
CREATE UNIQUE INDEX pact_pair ON pacts(least(a, b), greatest(a, b), kind);

CREATE FUNCTION pact(x bigint, y bigint, k text) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS(SELECT FROM pacts WHERE active AND kind = k AND least(a, b) = least(x, y) AND greatest(a, b) = greatest(x, y))
$$;

CREATE FUNCTION allied(x bigint, y bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS(SELECT FROM allies a JOIN allies b USING(alliance_id) WHERE a.country_id = x AND b.country_id = y)
$$;

CREATE TABLE contracts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author bigint NOT NULL REFERENCES countries,
    target bigint NOT NULL REFERENCES countries,
    terms jsonb NOT NULL,
    expires bigint NOT NULL,
    value bigint NOT NULL CHECK (value > 0),
    CHECK (author <> target)
);

CREATE TABLE groups_abroad (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner bigint NOT NULL REFERENCES countries,
    controller bigint NOT NULL REFERENCES countries,
    province integer NOT NULL REFERENCES provinces,
    units integer[] NOT NULL,
    moved_at bigint NOT NULL,
    return_at bigint
);

CREATE TABLE notices (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country_id bigint REFERENCES countries,
    tick bigint NOT NULL,
    body text NOT NULL,
    created_at timestamptz DEFAULT now()
);
CREATE INDEX notices_inbox ON notices(country_id, id DESC);

CREATE TABLE dispatches (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    notice bigint NOT NULL REFERENCES notices,
    chat bigint NOT NULL,
    attempts int NOT NULL DEFAULT 0,
    retry_at timestamptz NOT NULL DEFAULT now(),
    delivered_at timestamptz,
    UNIQUE(notice, chat)
);
CREATE INDEX pending_push ON dispatches(retry_at, id) WHERE delivered_at IS NULL;

CREATE TABLE reminders (
    slot timestamptz PRIMARY KEY
);
CREATE TRIGGER reminder_revision AFTER INSERT ON reminders
    FOR EACH ROW EXECUTE FUNCTION mark_world_changed();

CREATE FUNCTION turnover(actor bigint, at_tick bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT (
        coalesce((SELECT sum(gold) FROM events
            WHERE kind IN ('trade','world_trade','barter','lease') AND tick > at_tick - 8 AND tick <= at_tick
            AND (source = actor OR target = actor)), 0)
        + coalesce((SELECT sum(quantity * CASE resource WHEN 'food' THEN 100 ELSE 300 END)
            FROM market_orders WHERE country_id = actor AND status = 'open'), 0)
        + coalesce((SELECT sum(value) FROM contracts WHERE author = actor), 0)
    )::bigint
$$;

CREATE VIEW scores AS
SELECT c.id, c.name, c.color, c.flag, c.recruiting, c.underground, c.capital_id, c.is_bot,
    a.alliance_id,
    count(p.id)::int AS lands,
    count(*) FILTER (WHERE p.is_hub)::int AS hubs,
    coalesce(sum(p.population), 0)::bigint AS people,
    coalesce(sum(cardinality(p.buildings)), 0)::bigint AS buildings,
    (c.economy + c.military + c.state_level)::int AS levels,
    CASE WHEN c.underground THEN 0
         ELSE count(p.id) * 150
            + count(*) FILTER (WHERE p.is_hub) * 150
            + coalesce(sum(p.population * 5 + cardinality(p.buildings) * 20), 0)
            + (c.economy + c.military + c.state_level) * 75
    END::bigint AS points
FROM countries c
LEFT JOIN provinces p ON p.country_id = c.id
LEFT JOIN allies a ON a.country_id = c.id
WHERE c.archived_at IS NULL
GROUP BY c.id, a.alliance_id;

CREATE TABLE campaign_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tick bigint NOT NULL,
    actor bigint NOT NULL,
    country_id bigint,
    action text NOT NULL,
    details jsonb NOT NULL
);
CREATE TRIGGER campaign_history_lock BEFORE UPDATE OR DELETE OR TRUNCATE ON campaign_history
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_event_change();

CREATE TABLE ruins (
    province integer PRIMARY KEY REFERENCES provinces,
    former_id bigint NOT NULL UNIQUE REFERENCES countries,
    since bigint NOT NULL,
    expires bigint NOT NULL CHECK (expires = since + 15)
);

CREATE TABLE timelapse (
    tick bigint PRIMARY KEY,
    owners jsonb NOT NULL,
    countries jsonb NOT NULL
);

CREATE FUNCTION enqueue_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.country_id IS NULL THEN
        INSERT INTO dispatches(notice, chat) VALUES(NEW.id, 0);
    ELSE
        INSERT INTO dispatches(notice, chat)
        SELECT NEW.id, l.telegram_id
        FROM members m
        JOIN public.player_links l ON l.actor = m.tg_id
        JOIN public.profiles pr ON pr.id = m.tg_id
        WHERE m.country_id = NEW.country_id AND pr.notify_dm;
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER notice_queue AFTER INSERT ON notices
    FOR EACH ROW EXECUTE FUNCTION enqueue_notice();
