-- Initialized once, before the HTTP listeners and scheduler start.
ALTER TABLE world ADD COLUMN next_tick_at timestamptz;
