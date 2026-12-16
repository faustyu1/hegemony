-- Attribute changes made outside a command to the current world day.
CREATE FUNCTION event_tick() RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT coalesce(nullif(current_setting('game.tick',true),'')::bigint, tick) FROM world
$$;
ALTER TABLE events ALTER COLUMN tick SET DEFAULT event_tick();
CREATE INDEX buyer_turnover ON events(source,tick) WHERE kind='trade';
CREATE INDEX seller_turnover ON events(target,tick) WHERE kind='trade';
CREATE INDEX country_orders ON market_orders(country_id) WHERE status='open';

-- Both trading directions count. Open orders consume capacity immediately.
CREATE FUNCTION turnover(actor bigint, at_tick bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT (
        coalesce((SELECT sum(gold) FROM events
            WHERE kind='trade' AND tick > at_tick - 8 AND tick <= at_tick
            AND (source=actor OR target=actor)),0)
        + coalesce((SELECT sum(quantity * CASE resource WHEN 'food' THEN 100 ELSE 300 END)
            FROM market_orders WHERE country_id=actor AND status='open'),0)
    )::bigint
$$;
