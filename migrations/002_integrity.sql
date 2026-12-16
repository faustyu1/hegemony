CREATE UNIQUE INDEX country_colors ON countries (lower(color));
ALTER TABLE countries ADD COLUMN flag text NOT NULL DEFAULT 'stripe'
    CHECK (flag IN ('stripe','cross','diamond','diagonal'));
ALTER TABLE countries ALTER COLUMN emblem SET DEFAULT '';
CREATE TABLE profiles (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    digest bytea UNIQUE NOT NULL
);
-- Keep legacy player ids reserved.
SELECT setval(pg_get_serial_sequence('profiles','id'), greatest(1,coalesce(max(tg_id),0)+1), false) FROM members;

CREATE TABLE market_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    side text NOT NULL CHECK (side IN ('buy','sell')),
    resource text NOT NULL CHECK (resource IN ('food','industry')),
    quantity integer NOT NULL CHECK (quantity BETWEEN 1 AND 100),
    expires_tick bigint NOT NULL,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','filled','cancelled','expired'))
);
CREATE INDEX order_book ON market_orders(resource,quantity,side,id) WHERE status='open';

CREATE TABLE events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tick bigint NOT NULL DEFAULT coalesce(nullif(current_setting('game.tick',true),'')::bigint,0),
    command text NOT NULL DEFAULT coalesce(nullif(current_setting('game.command',true),''),'external'),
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
CREATE INDEX recent_events ON events(tick,kind);
INSERT INTO events(kind,target,gold,food,industry,tick)
    SELECT 'opening',id,gold,food,industry,(SELECT tick FROM world) FROM countries;
INSERT INTO events(kind,target,province,tick)
    SELECT 'settle',country_id,id,(SELECT tick FROM world) FROM provinces WHERE country_id IS NOT NULL;

CREATE FUNCTION balance_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' THEN
        INSERT INTO events(kind,target,gold,food,industry) VALUES ('opening',NEW.id,NEW.gold,NEW.food,NEW.industry);
    ELSIF (NEW.gold,NEW.food,NEW.industry) IS DISTINCT FROM (OLD.gold,OLD.food,OLD.industry) THEN
        INSERT INTO events(kind,target,gold,food,industry)
        VALUES (coalesce(nullif(current_setting('game.reason',true),''),'external'),
                NEW.id,NEW.gold-OLD.gold,NEW.food-OLD.food,NEW.industry-OLD.industry);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER balances AFTER INSERT OR UPDATE OF gold,food,industry ON countries
    FOR EACH ROW EXECUTE FUNCTION balance_event();

CREATE FUNCTION owner_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO events(kind,source,target,province)
    VALUES (CASE WHEN OLD.country_id IS NULL THEN 'settle' WHEN NEW.country_id IS NULL THEN 'release' ELSE 'capture' END,
            OLD.country_id,NEW.country_id,NEW.id);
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
