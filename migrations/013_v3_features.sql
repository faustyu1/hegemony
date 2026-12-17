-- Global v3 additions (public schema)
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS notify_dm boolean NOT NULL DEFAULT true;
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS bots_count integer NOT NULL DEFAULT 0 CHECK (bots_count BETWEEN 0 AND 12);

-- Upgrade legacy public world schema (and same SQL is applied to existing room_% schemas)
ALTER TABLE countries ADD COLUMN IF NOT EXISTS is_bot boolean NOT NULL DEFAULT false;
ALTER TABLE countries ADD COLUMN IF NOT EXISTS ready_tick bigint NOT NULL DEFAULT 0;
ALTER TABLE provinces ADD COLUMN IF NOT EXISTS is_hub boolean NOT NULL DEFAULT false;

UPDATE provinces p
SET is_hub = true
FROM world, jsonb_array_elements(geography->'provinces') g
WHERE p.id = (g->>'id')::int AND g->>'modifier' = 'grand_hub' AND NOT p.is_hub;

CREATE TABLE IF NOT EXISTS timelapse (
    tick bigint PRIMARY KEY,
    owners jsonb NOT NULL,
    countries jsonb NOT NULL
);

DROP VIEW IF EXISTS scores;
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

CREATE OR REPLACE FUNCTION turnover(actor bigint, at_tick bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT (
        coalesce((SELECT sum(gold) FROM events
            WHERE kind IN ('trade','world_trade','barter','lease') AND tick > at_tick - 8 AND tick <= at_tick
            AND (source = actor OR target = actor)), 0)
        + coalesce((SELECT sum(quantity * CASE resource WHEN 'food' THEN 100 ELSE 300 END)
            FROM market_orders WHERE country_id = actor AND status = 'open'), 0)
        + coalesce((SELECT sum(value) FROM contracts WHERE author = actor), 0)
    )::bigint
$$;

CREATE OR REPLACE FUNCTION enqueue_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.country_id IS NULL THEN
        INSERT INTO dispatches(notice, chat) VALUES(NEW.id, 0);
    ELSE
        INSERT INTO dispatches(notice, chat)
        SELECT NEW.id, l.telegram_id
        FROM members m
        JOIN player_links l ON l.actor = m.tg_id
        JOIN profiles pr ON pr.id = m.tg_id
        WHERE m.country_id = NEW.country_id AND pr.notify_dm;
    END IF;
    RETURN NEW;
END $$;
