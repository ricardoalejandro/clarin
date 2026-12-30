-- +goose Up
SET LOCAL lock_timeout = '5s';

-- One operational code on the existing short-lived run. No messages,
-- credentials, provider errors or attachment contents are copied here.
ALTER TABLE ai_bot_runs
  ADD COLUMN reply_fallback text NOT NULL DEFAULT '',
  ADD CONSTRAINT ai_run_reply_fallback CHECK (reply_fallback IN ('','model','image','limit'));
