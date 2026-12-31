-- +goose Up
SET LOCAL lock_timeout = '5s';

-- NULL retains the original single interval and the original single choice.
-- Bounded aggregates live on account-scoped rows and change with their revision.
ALTER TABLE events ADD COLUMN session_dates jsonb,
    ADD CONSTRAINT events_session_dates_bound CHECK (
        jsonb_typeof(session_dates) = 'array' AND jsonb_array_length(session_dates) BETWEEN 1 AND 8
    );

ALTER TABLE ai_chat_requests ADD COLUMN extra_dates jsonb,
    ADD CONSTRAINT ai_chat_requests_extra_dates_bound CHECK (
        jsonb_typeof(extra_dates) = 'array' AND jsonb_array_length(extra_dates) BETWEEN 1 AND 7
    );

-- Optional permission to use this verified channel for this request only.
-- NULL means unanswered. Neither an affirmative nor a refusal stores a phone.
ALTER TABLE ai_chat_requests ADD COLUMN channel_consent boolean;
