-- +goose Up
SET LOCAL lock_timeout = '5s';

-- One enrolment per account and Cloud device. Reauthorizing a token alone
-- must never trigger a second, billable or irreversible provider action.
CREATE TABLE cloud_coexistence (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    generation uuid NOT NULL DEFAULT gen_random_uuid(),
    enrolled_at timestamptz NOT NULL DEFAULT now(),
    lifecycle text NOT NULL DEFAULT 'connected' CHECK(lifecycle IN ('connected','paused','offboarded','reconnect')),
    lifecycle_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,device_id),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
);
CREATE TABLE cloud_sync_requests (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    generation uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('smb_app_state_sync','history')),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN
      ('pending','requesting','accepted','receiving','complete','declined','failed','unknown','expired')),
    request_id text NOT NULL DEFAULT '',
    progress integer NOT NULL DEFAULT 0 CHECK (progress BETWEEN 0 AND 100),
    received bigint NOT NULL DEFAULT 0,
    skipped bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,device_id,generation,kind),
    FOREIGN KEY (account_id,device_id) REFERENCES cloud_coexistence ON DELETE CASCADE
);
CREATE INDEX cloud_sync_pending ON cloud_sync_requests(updated_at) WHERE state IN ('pending','requesting');

-- Incoming snapshots can be much larger than one webhook execution window.
-- Retain just the fingerprint after processing, erase ciphertext on completion.
CREATE TABLE cloud_sync_batches (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    generation uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('smb_app_state_sync','history','mutation')),
    fingerprint text NOT NULL,
    payload bytea,
    attempts integer NOT NULL DEFAULT 0,
    state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','processing','done','failed')),
    lease uuid,
    available_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(account_id,device_id,generation,fingerprint),
    FOREIGN KEY (account_id,device_id) REFERENCES cloud_coexistence ON DELETE CASCADE,
    CHECK((state IN ('pending','processing')) = (payload IS NOT NULL))
);
CREATE INDEX cloud_sync_due ON cloud_sync_batches(available_at,id) WHERE state IN ('pending','processing');
CREATE INDEX cloud_sync_expiry ON cloud_sync_batches(created_at);

-- No remote URL or bearer token is stored with a message.
ALTER TABLE messages ADD COLUMN cloud_media_id text, ADD COLUMN cloud_mutation_at timestamptz;


-- A business-scoped ID can be the only address on an incoming webhook.
-- Never treat its numeric portion as a phone number, nor as a QR identity.
CREATE TABLE cloud_peer_addresses (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    waba_id text NOT NULL,
    bsuid text NOT NULL,
    peer_jid text NOT NULL,
    retired_at timestamptz,
    PRIMARY KEY(account_id,device_id,waba_id,bsuid),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX cloud_private_address ON cloud_peer_addresses(account_id,device_id,waba_id,peer_jid)
    WHERE peer_jid LIKE '%@bsuid';

-- Preserve the transcript but never reuse the authority or the 24 h window
-- of a former recipient when WhatsApp reports an address change.
ALTER TABLE chats ADD COLUMN cloud_address_retired_at timestamptz;

-- A number-change notice may precede the first message and need not carry
-- a BSUID. Keep its evidence independent of chat and contact retention.
CREATE TABLE cloud_retired_phones (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    waba_id text NOT NULL,
    peer_jid text NOT NULL,
    retired_at timestamptz NOT NULL,
    PRIMARY KEY(account_id,device_id,waba_id,peer_jid),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
);

-- Fence a concurrent upsert that resolved its phone just before retirement.
-- The lock key and seed match RetireAddress. QR chats never enter this path.
-- +goose StatementBegin
CREATE FUNCTION clarin_guard_cloud_phone() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(NEW.device_id::text || '|' || NEW.jid, 71309));
    IF EXISTS (
        SELECT FROM cloud_retired_phones p
        JOIN devices d ON d.account_id=p.account_id AND d.id=p.device_id AND d.waba_id=p.waba_id
        WHERE p.account_id=NEW.account_id AND p.device_id=NEW.device_id AND p.peer_jid=NEW.jid
    ) THEN
        RAISE EXCEPTION 'Cloud address retired' USING ERRCODE='23514', CONSTRAINT='cloud_phone_retired';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER cloud_guard_phone_insert BEFORE INSERT ON chats
    FOR EACH ROW WHEN (NEW.channel_key='whatsapp_cloud_api:' || NEW.device_id::text AND NEW.jid LIKE '%@s.whatsapp.net')
    EXECUTE FUNCTION clarin_guard_cloud_phone();
