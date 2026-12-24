-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Do not copy whatsmeow_lid_map. Its rows have no tenant provenance.
CREATE TABLE whatsapp_transport_pairs (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    session_generation bigint NOT NULL CHECK (session_generation > 0),
    pn_jid text NOT NULL CHECK (pn_jid ~ '^[0-9]{1,32}@s[.]whatsapp[.]net$'),
    lid_jid text NOT NULL CHECK (lid_jid ~ '^[0-9]{1,32}@lid$'),
    PRIMARY KEY (account_id,device_id,session_generation,pn_jid),
    UNIQUE (account_id,device_id,session_generation,lid_jid),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
);

-- Only a native sender from an inbound private stanza. Never backfill from aliases.
ALTER TABLE messages ADD COLUMN wa_inbound_lid text;
