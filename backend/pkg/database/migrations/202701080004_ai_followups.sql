-- +goose Up
SET LOCAL lock_timeout = '5s';

-- One topic per verified chat and publication. The original text, evidence,
-- contact fields and proposed answers stay out of the scheduling table.
CREATE TABLE ai_agent_followups (
    account_id uuid NOT NULL,
    publication_id uuid NOT NULL,
    chat_id uuid NOT NULL,
    run_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    version uuid NOT NULL DEFAULT gen_random_uuid(),
    activity text NOT NULL,
    session_key text NOT NULL,
    title text NOT NULL,
    status text NOT NULL CHECK (status IN ('waiting','incomplete','accepted','declined','closed','other','unanswered')),
    reason text NOT NULL,
    attempts smallint NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    last_sent uuid,
    worker_id uuid,
    due_at timestamptz,
    expires_at timestamptz NOT NULL,
    once_only boolean NOT NULL,
    authorized_by uuid,
    timeline jsonb NOT NULL DEFAULT '[]'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,id),
    UNIQUE(account_id,publication_id,chat_id,activity),
    FOREIGN KEY(account_id,run_id) REFERENCES ai_bot_runs(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY(account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
    CHECK (due_at IS NULL OR (status IN ('waiting','incomplete') AND due_at<expires_at AND worker_id IS NULL))
);
CREATE INDEX ai_follow_due ON ai_agent_followups(due_at,id) WHERE due_at IS NOT NULL;
CREATE INDEX ai_follow_expiry ON ai_agent_followups(expires_at);
CREATE INDEX ai_follow_source ON ai_agent_followups(account_id,run_id);
CREATE INDEX ai_follow_chat ON ai_agent_followups(account_id,chat_id);
CREATE INDEX ai_follow_busy ON ai_agent_followups(updated_at) WHERE worker_id IS NOT NULL;
