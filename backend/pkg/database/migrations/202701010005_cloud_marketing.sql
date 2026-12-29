-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Do not infer a marketing grant from old service or inbound opt-ins.
CREATE TABLE cloud_marketing_consents (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    phone varchar(30) NOT NULL,
    contact_id uuid NOT NULL,
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    source text NOT NULL CHECK (source IN ('website_form','in_person','phone_call','contract','imported_evidence')),
    proof_note text NOT NULL DEFAULT '' CHECK (char_length(proof_note) <= 500),
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,device_id,phone),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,phone) REFERENCES whatsapp_opt_ins(account_id,phone) ON DELETE CASCADE
);
CREATE INDEX cloud_marketing_contact ON cloud_marketing_consents(account_id,contact_id);
CREATE INDEX cloud_marketing_opt_in ON cloud_marketing_consents(account_id,phone);

-- Meta can report a preference before there is a CRM contact. The recipient
-- is the business-scoped user ID when present, otherwise the supplied wa_id.
-- No parent identifier, profile, description or original webhook is retained.
CREATE TABLE cloud_marketing_preferences (
    account_id uuid NOT NULL,
    device_id uuid NOT NULL,
    recipient text NOT NULL CHECK (char_length(recipient) BETWEEN 1 AND 135),
    wa_id varchar(30),
    stopped boolean NOT NULL,
    changed_at timestamptz NOT NULL,
    PRIMARY KEY (account_id,device_id,recipient),
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE
);
CREATE INDEX cloud_marketing_wa_id ON cloud_marketing_preferences(account_id,device_id,wa_id)
    WHERE wa_id IS NOT NULL;
