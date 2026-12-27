-- +goose Up
SET LOCAL lock_timeout = '5s';
-- A user-supplied handle is not a routing address or a unique identifier.
ALTER TABLE contacts ADD COLUMN whatsapp_username varchar(35);
CREATE INDEX contacts_whatsapp_username_search ON contacts (account_id,lower(whatsapp_username) text_pattern_ops)
    WHERE whatsapp_username IS NOT NULL;
