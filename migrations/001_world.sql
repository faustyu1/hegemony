CREATE TABLE world (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    tick bigint NOT NULL DEFAULT 0 CHECK (tick >= 0),
    geography jsonb NOT NULL
);
CREATE TABLE countries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 64),
    color text NOT NULL CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
    emblem text NOT NULL CHECK (char_length(emblem) <= 16),
    capital_id integer NOT NULL UNIQUE,
    gold bigint NOT NULL DEFAULT 60000 CHECK (gold >= 0),
    food bigint NOT NULL DEFAULT 12000 CHECK (food >= 0),
    industry bigint NOT NULL DEFAULT 4000 CHECK (industry >= 0),
    happiness integer NOT NULL DEFAULT 8000 CHECK (happiness BETWEEN 0 AND 10000),
    tax_rate integer NOT NULL DEFAULT 1500 CHECK (tax_rate BETWEEN 0 AND 5000),
    borders_open boolean NOT NULL DEFAULT true,
    quarantine integer NOT NULL DEFAULT 4 CHECK (quarantine BETWEEN 0 AND 4),
    report jsonb
);
CREATE UNIQUE INDEX country_names ON countries (lower(name));
CREATE TABLE members (
    tg_id bigint PRIMARY KEY,
    country_id bigint NOT NULL REFERENCES countries,
    role text NOT NULL CHECK (role IN ('owner','general','minister_foreign','minister_economy','citizen')),
    active_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX offices ON members(country_id,role) WHERE role <> 'citizen';
CREATE TABLE provinces (
    id integer PRIMARY KEY,
    country_id bigint REFERENCES countries,
    population integer NOT NULL DEFAULT 0 CHECK (population >= 0),
    soldiers integer NOT NULL DEFAULT 0 CHECK (soldiers BETWEEN 0 AND 20),
    growth integer NOT NULL DEFAULT 0 CHECK (growth BETWEEN 0 AND 99),
    buildings text[] NOT NULL DEFAULT '{}' CHECK (cardinality(buildings) <= 5),
    UNIQUE(id,country_id)
);
ALTER TABLE countries ADD CONSTRAINT owns_capital FOREIGN KEY (capital_id,id)
    REFERENCES provinces(id,country_id) DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tick bigint NOT NULL,
    tg_id bigint NOT NULL,
    key text NOT NULL,
    action text NOT NULL,
    fingerprint bytea NOT NULL,
    receipt jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tg_id,key)
);
CREATE TABLE tick_reports (
    tick bigint NOT NULL,
    country_id bigint NOT NULL REFERENCES countries,
    details jsonb NOT NULL,
    PRIMARY KEY (tick,country_id)
);
