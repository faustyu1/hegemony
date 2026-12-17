-- Player Telegram metadata & global bans
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS telegram_username text NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS has_avatar boolean NOT NULL DEFAULT false;
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS is_premium boolean NOT NULL DEFAULT false;
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS language_code text NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS banned boolean NOT NULL DEFAULT false;
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS ban_reason text NOT NULL DEFAULT '';
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS banned_at timestamptz;
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();

-- Backfill display_name from telegram_username where missing
UPDATE profiles
SET display_name = '@' || telegram_username
WHERE telegram_username <> '' AND (display_name = '' OR display_name LIKE 'Игрок %');

-- Room anti-bot join filter settings
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS anti_bot jsonb NOT NULL DEFAULT '{}'::jsonb;
