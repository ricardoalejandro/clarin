-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Never promote an old submission or infer permission to contact a person.
-- Review by staff and the local commitment to the participant are separate.
ALTER TABLE ai_chat_requests
    ADD COLUMN reserved boolean NOT NULL DEFAULT false,
    ADD COLUMN manual_reminder boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT ai_request_reservation_valid CHECK (
        (NOT manual_reminder OR reserved) AND
        (NOT reserved OR (state <> 'draft' AND session_id <> '' AND fields ? 'participation_date'))
    );
