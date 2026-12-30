package database

const cloudCoexistenceCheck = `SELECT
    EXISTS(SELECT FROM pg_index WHERE indexrelid='cloud_private_address'::regclass AND indisunique AND indisvalid AND indpred IS NOT NULL
         AND pg_get_indexdef(indexrelid) LIKE '%(account_id, device_id, waba_id, peer_jid)%') AND
    EXISTS(SELECT FROM pg_constraint WHERE conrelid='cloud_peer_addresses'::regclass AND contype='p'
        AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, device_id, waba_id, bsuid)') AND
    EXISTS(SELECT FROM pg_attribute WHERE attrelid='cloud_peer_addresses'::regclass AND attname='retired_at'
        AND NOT attisdropped AND NOT attnotnull AND atttypid='timestamptz'::regtype) AND
    EXISTS(SELECT FROM pg_attribute WHERE attrelid='chats'::regclass AND attname='cloud_address_retired_at'
        AND NOT attisdropped AND NOT attnotnull AND atttypid='timestamptz'::regtype) AND
    EXISTS(SELECT FROM pg_constraint WHERE conrelid='cloud_retired_phones'::regclass AND contype='p'
        AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, device_id, waba_id, peer_jid)') AND
    EXISTS(SELECT FROM pg_trigger WHERE tgrelid='chats'::regclass AND tgname='cloud_guard_phone_insert'
        AND tgenabled IN ('O','A') AND NOT tgisinternal AND tgfoid='clarin_guard_cloud_phone()'::regprocedure) AND
    (SELECT count(*)=5 FROM pg_constraint WHERE contype='f' AND convalidated AND confdeltype='c'
        AND conrelid IN ('cloud_coexistence'::regclass,'cloud_sync_requests'::regclass,'cloud_sync_batches'::regclass,'cloud_peer_addresses'::regclass,'cloud_retired_phones'::regclass)
        AND array_length(conkey,1)=2)
    AND (SELECT count(*)=2 FROM pg_attribute WHERE attrelid='messages'::regclass AND NOT attisdropped
        AND ((attname='cloud_media_id' AND atttypid='text'::regtype) OR
             (attname='cloud_mutation_at' AND atttypid='timestamptz'::regtype)))
    AND (SELECT count(*)=2 FROM pg_index WHERE indisvalid AND indpred IS NOT NULL
         AND indexrelid IN ('cloud_sync_pending'::regclass,'cloud_sync_due'::regclass))
    AND EXISTS(SELECT FROM pg_index WHERE indisunique AND indisvalid AND indrelid='cloud_sync_batches'::regclass
      AND pg_get_indexdef(indexrelid) LIKE '%(account_id, device_id, generation, fingerprint)%')
    AND EXISTS(SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='cloud_coexistence'
       AND column_name='lifecycle' AND is_nullable='NO' AND column_default='''connected''::text')`
