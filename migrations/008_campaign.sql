ALTER TABLE world ADD COLUMN final_ranking jsonb,
 ADD COLUMN event text NOT NULL DEFAULT '', ADD COLUMN event_until bigint NOT NULL DEFAULT 0;
ALTER TABLE countries DROP CONSTRAINT active_capital,
 ADD COLUMN recruiting boolean NOT NULL DEFAULT false,
 ADD COLUMN economy smallint NOT NULL DEFAULT 0 CHECK(economy BETWEEN 0 AND 4),
 ADD COLUMN military smallint NOT NULL DEFAULT 0 CHECK(military BETWEEN 0 AND 4),
 ADD COLUMN state_level smallint NOT NULL DEFAULT 0 CHECK(state_level BETWEEN 0 AND 4),
 ADD COLUMN relocations smallint NOT NULL DEFAULT 0 CHECK(relocations BETWEEN 0 AND 2),
 ADD COLUMN sick_until bigint NOT NULL DEFAULT 0,
 ADD COLUMN underground boolean NOT NULL DEFAULT false,
 ADD COLUMN resistance integer NOT NULL DEFAULT 0 CHECK(resistance BETWEEN 0 AND 8),
 ADD CONSTRAINT active_capital CHECK ((archived_at IS NULL AND NOT underground)=(capital_id IS NOT NULL));
ALTER TABLE provinces ADD COLUMN tanks integer NOT NULL DEFAULT 0 CHECK(tanks BETWEEN 0 AND 3),
 ADD COLUMN cruisers integer NOT NULL DEFAULT 0 CHECK(cruisers BETWEEN 0 AND 2),
 ADD COLUMN radiation bigint NOT NULL DEFAULT 0,
 ADD COLUMN moved integer[] NOT NULL DEFAULT '{0,0,0}';
CREATE TABLE frontiers(a integer REFERENCES provinces,b integer REFERENCES provinces,
 river boolean NOT NULL,bridge boolean NOT NULL DEFAULT false, PRIMARY KEY(a,b), CHECK (a<b),CHECK(NOT bridge OR river));
INSERT INTO frontiers(a,b,river)
 SELECT (edge->>'a')::int,(edge->>'b')::int,(edge->>'river')::boolean FROM world,
 jsonb_array_elements(geography->'borders') edge;
CREATE VIEW neighbors AS SELECT a AS src,b AS dst,river,bridge FROM frontiers UNION ALL SELECT b,a,river,bridge FROM frontiers;
CREATE TABLE focuses(country_id bigint PRIMARY KEY REFERENCES countries,branch text NOT NULL CHECK(branch IN ('state','military','economy')),level integer NOT NULL CHECK(level BETWEEN 1 AND 4),due bigint NOT NULL);
CREATE TABLE colonies(target integer PRIMARY KEY REFERENCES provinces,origin integer NOT NULL REFERENCES provinces,country_id bigint NOT NULL REFERENCES countries,due bigint NOT NULL);
CREATE TABLE recruits(province integer REFERENCES provinces,country_id bigint NOT NULL REFERENCES countries,unit text NOT NULL CHECK(unit IN ('soldier','tank','cruiser')),quantity int NOT NULL CHECK(quantity BETWEEN 0 AND 20),progress integer NOT NULL DEFAULT 0,PRIMARY KEY(province,unit));
CREATE TABLE invites(code text PRIMARY KEY,country_id bigint NOT NULL REFERENCES countries,remaining integer NOT NULL CHECK(remaining BETWEEN 0 AND 10),expires_at timestamptz NOT NULL);
CREATE TABLE applications(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,country_id bigint NOT NULL REFERENCES countries,actor bigint NOT NULL,expires bigint NOT NULL,UNIQUE(country_id,actor));
CREATE TABLE messages(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,country_id bigint NOT NULL REFERENCES countries,actor bigint NOT NULL,body text NOT NULL CHECK(char_length(body) BETWEEN 1 AND 500),tick bigint NOT NULL,poll boolean NOT NULL DEFAULT false);
CREATE TABLE votes(message_id bigint REFERENCES messages,actor bigint,yes boolean NOT NULL,PRIMARY KEY(message_id,actor));
CREATE TABLE alliances(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,name text NOT NULL,tag text NOT NULL,leader bigint NOT NULL REFERENCES countries);
CREATE UNIQUE INDEX alliance_names ON alliances(lower(name));
CREATE UNIQUE INDEX alliance_tags ON alliances(lower(tag));
CREATE TABLE allies(country_id bigint PRIMARY KEY REFERENCES countries,alliance_id bigint NOT NULL REFERENCES alliances ON DELETE CASCADE,joined bigint GENERATED ALWAYS AS IDENTITY);
CREATE TABLE deposits(alliance_id bigint REFERENCES alliances ON DELETE CASCADE,country_id bigint REFERENCES countries,amount bigint NOT NULL CHECK(amount>=0),PRIMARY KEY(alliance_id,country_id));
CREATE TABLE ally_invites(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, alliance_id bigint NOT NULL REFERENCES alliances ON DELETE CASCADE,target bigint NOT NULL UNIQUE REFERENCES countries,expires bigint NOT NULL);
CREATE TABLE pacts(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,a bigint NOT NULL REFERENCES countries,b bigint NOT NULL REFERENCES countries,kind text NOT NULL CHECK(kind IN ('war','peace','nap','trade_route')),active boolean NOT NULL DEFAULT false,expires bigint, duration int NOT NULL DEFAULT 0,CHECK(a<>b));
CREATE UNIQUE INDEX pact_pair ON pacts(least(a,b),greatest(a,b),kind);
CREATE FUNCTION pact(x bigint,y bigint,k text) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM pacts WHERE active AND kind=k AND least(a,b)=least(x,y) AND greatest(a,b)=greatest(x,y))
$$;
CREATE FUNCTION allied(x bigint,y bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM allies a JOIN allies b USING(alliance_id) WHERE a.country_id=x AND b.country_id=y)
$$;
CREATE TABLE contracts(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,author bigint NOT NULL REFERENCES countries,target bigint NOT NULL REFERENCES countries,terms jsonb NOT NULL,expires bigint NOT NULL,value bigint NOT NULL CHECK(value>0),CHECK(author<>target));
CREATE TABLE groups_abroad(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,owner bigint NOT NULL REFERENCES countries,controller bigint NOT NULL REFERENCES countries,province integer NOT NULL REFERENCES provinces,units integer[] NOT NULL,moved_at bigint NOT NULL,return_at bigint);
CREATE TABLE notices(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,country_id bigint REFERENCES countries,tick bigint NOT NULL,body text NOT NULL,created_at timestamptz DEFAULT now());
CREATE INDEX notices_inbox ON notices(country_id,id DESC);
CREATE TABLE dispatches(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,notice bigint NOT NULL REFERENCES notices,chat bigint NOT NULL,attempts int NOT NULL DEFAULT 0,retry_at timestamptz NOT NULL DEFAULT now(),delivered_at timestamptz,UNIQUE(notice,chat));
CREATE TABLE reminders(slot timestamptz PRIMARY KEY);
CREATE TABLE player_links(actor bigint PRIMARY KEY REFERENCES profiles,telegram_id bigint UNIQUE NOT NULL);
CREATE OR REPLACE FUNCTION turnover(actor bigint, at_tick bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT (
        coalesce((SELECT sum(gold) FROM events
            WHERE kind IN ('trade','barter','lease') AND tick > at_tick - 8 AND tick <= at_tick
            AND (source=actor OR target=actor)),0)
        + coalesce((SELECT sum(quantity * CASE resource WHEN 'food' THEN 100 ELSE 300 END)
            FROM market_orders WHERE country_id=actor AND status='open'),0)
        + coalesce((SELECT sum(value) FROM contracts WHERE author=actor),0)
    )::bigint
$$;
CREATE VIEW scores AS SELECT c.id,c.name,c.color,c.flag,c.recruiting,c.underground,c.capital_id,
 a.alliance_id,count(p.id)::int AS lands,coalesce(sum(p.population),0)::bigint AS people,
 coalesce(sum(cardinality(p.buildings)),0)::bigint AS buildings,
 (c.economy+c.military+c.state_level)::int AS levels,
 CASE WHEN c.underground THEN 0 ELSE count(p.id)*100+coalesce(sum(p.population*10+cardinality(p.buildings)*25),0)+(c.economy+c.military+c.state_level)*50 END::bigint AS points
 FROM countries c LEFT JOIN provinces p ON p.country_id=c.id LEFT JOIN allies a ON a.country_id=c.id
 WHERE c.archived_at IS NULL GROUP BY c.id,a.alliance_id;
CREATE TABLE campaign_history(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,tick bigint NOT NULL,actor bigint NOT NULL,country_id bigint,action text NOT NULL,details jsonb NOT NULL);
CREATE TRIGGER campaign_history_lock BEFORE UPDATE OR DELETE OR TRUNCATE ON campaign_history FOR EACH STATEMENT EXECUTE FUNCTION prevent_event_change();
ALTER TABLE pacts ADD COLUMN working boolean NOT NULL DEFAULT false;
CREATE FUNCTION enqueue_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.country_id IS NULL THEN
  INSERT INTO dispatches(notice,chat) VALUES(NEW.id,0);
 ELSE
  INSERT INTO dispatches(notice,chat) SELECT NEW.id,l.telegram_id FROM members m JOIN player_links l ON l.actor=m.tg_id WHERE m.country_id=NEW.country_id;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER notice_queue AFTER INSERT ON notices FOR EACH ROW EXECUTE FUNCTION enqueue_notice();
CREATE INDEX pending_push ON dispatches(retry_at,id) WHERE delivered_at IS NULL;
