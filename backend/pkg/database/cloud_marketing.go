package database

const cloudMarketingCheck = `SELECT
    EXISTS (SELECT FROM pg_constraint WHERE conrelid='cloud_marketing_consents'::regclass
      AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, device_id, phone)')
    AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='cloud_marketing_preferences'::regclass
      AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, device_id, recipient)')
    AND (SELECT count(*)=4 FROM pg_constraint WHERE contype='f' AND confdeltype='c' AND convalidated
      AND conrelid IN ('cloud_marketing_consents'::regclass,'cloud_marketing_preferences'::regclass)
      AND array_length(conkey,1)=2)
    AND (SELECT count(*)=3 FROM pg_index WHERE indisvalid AND indisready AND indislive
      AND indexrelid IN ('cloud_marketing_wa_id'::regclass,'cloud_marketing_contact'::regclass,'cloud_marketing_opt_in'::regclass))
    AND (SELECT count(*)=6 FROM pg_attribute WHERE attnotnull AND NOT attisdropped AND (
      (attrelid='cloud_marketing_preferences'::regclass AND ((attname='changed_at' AND atttypid='timestamptz'::regtype)
          OR (attname='stopped' AND atttypid='bool'::regtype))) OR
      (attrelid='cloud_marketing_consents'::regclass AND ((attname='confirmed_at' AND atttypid='timestamptz'::regtype)
          OR (attname IN ('source','proof_note') AND atttypid='text'::regtype)
          OR (attname='contact_id' AND atttypid='uuid'::regtype)))))`
