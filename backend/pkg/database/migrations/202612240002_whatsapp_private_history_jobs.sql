-- +goose Up
SET LOCAL lock_timeout = '5s';

-- No message bodies, JIDs, phone numbers, session credentials or provider
-- payloads. Only roots actually visited by an eligible transfer are queued.
CREATE TABLE whatsapp_private_history_jobs (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    epoch_id uuid NOT NULL,
    session_generation bigint NOT NULL,
    owner_id uuid NOT NULL,
    chat_id uuid NOT NULL,
    evidence_version bigint NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN (
       'pending','running','retry','project','publishing','recovered','linked',
       'insufficient','empty','ambiguous','conflict','no_candidate','expired','failed','projection_failed'
    )),
    attempts integer NOT NULL DEFAULT 0,
    projection_attempts integer NOT NULL DEFAULT 0,
    last_error_code text NOT NULL DEFAULT '',
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_id uuid,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,device_id,epoch_id,session_generation,owner_id,chat_id,evidence_version),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,owner_id) REFERENCES whatsapp_conversation_owners(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
    CHECK ((lease_id IS NOT NULL) = (state IN ('running','publishing')))
);

CREATE INDEX whatsapp_private_history_jobs_due
    ON whatsapp_private_history_jobs (account_id,device_id,next_attempt_at,chat_id)
    WHERE state IN ('pending','running','retry','project','publishing');
CREATE INDEX whatsapp_private_history_jobs_lease
    ON whatsapp_private_history_jobs (account_id,device_id,lease_id)
    WHERE lease_id IS NOT NULL;
