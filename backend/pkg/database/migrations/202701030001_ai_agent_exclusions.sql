-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Independent of draft revision and publication. An empty list also has
-- a stable revision after removal, so a stale tab cannot re-add a number.
ALTER TABLE ai_bots ADD COLUMN exclusion_version uuid;

CREATE TABLE ai_agent_exclusions (
    account_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    phone text NOT NULL CHECK (phone ~ '^[1-9][0-9]{6,14}$'),
    blocked boolean NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (account_id,bot_id,phone),
    FOREIGN KEY (account_id,bot_id) REFERENCES ai_bots(account_id,id) ON DELETE CASCADE
);
-- A removed entry temporarily fences older queue, handoff and burst inputs.
CREATE INDEX ai_agent_exclusion_expiry ON ai_agent_exclusions(changed_at) WHERE NOT blocked;
