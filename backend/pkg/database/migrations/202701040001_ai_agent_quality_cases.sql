-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Only synthetic questions and expected outcomes submitted by administrators.
-- No customer, chat, transcript, generated reply or published profile is linked.
CREATE TABLE ai_agent_quality_cases (
    account_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    question text NOT NULL,
    expected text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (account_id,bot_id,id),
    FOREIGN KEY (account_id,bot_id) REFERENCES ai_bots(account_id,id) ON DELETE CASCADE,
    CONSTRAINT ai_quality_question CHECK (char_length(question) BETWEEN 1 AND 600
      AND question !~ '^[[:space:]]|[[:space:]]$'),
    CONSTRAINT ai_quality_expected CHECK (expected IN ('answer','clarify','offer','off_topic','privacy','image'))
);

CREATE UNIQUE INDEX ai_quality_question_once ON ai_agent_quality_cases
    (account_id,bot_id,lower(regexp_replace(question,'[[:space:]]+',' ','g')));
