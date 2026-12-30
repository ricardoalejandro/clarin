-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The account row already serializes spending. Limit changes have their own
-- revision so they never invalidate the key or a previously tested profile.
-- Preserve the existing budget for every account until an admin changes it.
ALTER TABLE ai_bot_credentials
  ADD COLUMN limits_revision bigint NOT NULL DEFAULT 0,
  ADD COLUMN account_daily_limit integer NOT NULL DEFAULT 1000,
  ADD COLUMN private_daily_limit integer NOT NULL DEFAULT 1000,
  ADD COLUMN account_minute_limit integer NOT NULL DEFAULT 20,
  ADD COLUMN private_minute_limit integer NOT NULL DEFAULT 5,
  ADD COLUMN chat_ten_minutes_limit integer NOT NULL DEFAULT 8,
  ADD CONSTRAINT ai_limits_revision CHECK (limits_revision >= 0),
  ADD CONSTRAINT ai_limits_account_daily CHECK (account_daily_limit BETWEEN 1 AND 100000),
  ADD CONSTRAINT ai_limits_private_daily CHECK (private_daily_limit BETWEEN 1 AND 100000),
  ADD CONSTRAINT ai_limits_account_minute CHECK (account_minute_limit BETWEEN 1 AND 1000),
  ADD CONSTRAINT ai_limits_private_minute CHECK (private_minute_limit BETWEEN 1 AND 1000),
  ADD CONSTRAINT ai_limits_chat_ten_minutes CHECK (chat_ten_minutes_limit BETWEEN 1 AND 1000),
  ADD CONSTRAINT ai_limits_shared_daily CHECK (private_daily_limit <= account_daily_limit),
  ADD CONSTRAINT ai_limits_shared_minute CHECK (private_minute_limit <= account_minute_limit);

-- Widen only the allowed range. Do not change the published limits,
-- activation state, audience, or the publication IDs used by active chats.
ALTER TABLE ai_bot_publications
  DROP CONSTRAINT ai_bot_publications_daily_limit_check,
  ADD CONSTRAINT ai_limits_publication_daily CHECK (daily_limit BETWEEN 1 AND 100000);
