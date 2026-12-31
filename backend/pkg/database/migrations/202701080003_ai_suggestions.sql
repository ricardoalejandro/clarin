-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Legacy workers see an ordinary manual hold and cannot send a suggestion.
ALTER TABLE ai_bot_chat_controls
    ADD COLUMN suggesting_since timestamptz,
    ADD COLUMN context_after timestamptz;

-- A human resume resets conversation memory. Switching only the review
-- requirement must invalidate older pending sends without losing sent turns.
UPDATE ai_bot_chat_controls SET context_after=resumed_at WHERE resumed_at IS NOT NULL;

-- A draft is not a WhatsApp message, a contact request, or an approved send.
-- Each regeneration replaces its unique review token. The plaintext only
-- exists in the worker and the authorized operator's private response.
CREATE TABLE ai_agent_suggestions (
    account_id uuid NOT NULL,
    run_id uuid NOT NULL,
    id uuid NOT NULL,
    chat_id uuid NOT NULL,
    payload bytea NOT NULL CHECK (octet_length(payload) BETWEEN 32 AND 131072),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY(account_id,chat_id),
    UNIQUE(account_id,id),
    FOREIGN KEY(account_id,run_id) REFERENCES ai_bot_runs(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY(account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_suggestion_expiry ON ai_agent_suggestions(expires_at);
CREATE INDEX ai_suggestion_run ON ai_agent_suggestions(account_id,run_id);

-- Preserve all billable reservations when reusing an incoming run. Retention
-- follows ai_bot_runs. No copy of the customer's message is kept here.
CREATE TABLE ai_suggestion_costs (
    account_id uuid NOT NULL,
    run_id uuid NOT NULL,
    id uuid NOT NULL,
    requested_at timestamptz NOT NULL,
    PRIMARY KEY(account_id,id),
    FOREIGN KEY(account_id,run_id) REFERENCES ai_bot_runs(account_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_suggestion_spend ON ai_suggestion_costs(account_id,requested_at DESC);
CREATE INDEX ai_suggestion_cost_run ON ai_suggestion_costs(account_id,run_id);
