package database

const metaStudioCheck = `SELECT
 (SELECT count(*)=3 FROM pg_constraint WHERE contype='f' AND convalidated AND confdeltype='c'
     AND conrelid IN ('meta_studio_connections'::regclass,'meta_studio_logins'::regclass,'meta_studio_operations'::regclass)
     AND confrelid='user_accounts'::regclass AND pg_get_constraintdef(oid) LIKE 'FOREIGN KEY (user_id, account_id) REFERENCES user_accounts(user_id, account_id)%')
 AND (SELECT count(*)=3 FROM pg_index WHERE indisprimary AND indisvalid AND indrelid IN ('meta_studio_connections'::regclass,'meta_studio_logins'::regclass,'meta_studio_operations'::regclass))
 AND (SELECT count(*)=3 FROM pg_index WHERE indisvalid AND indpred IS NOT NULL
    AND indexrelid IN ('meta_studio_agenda'::regclass,'meta_studio_queue'::regclass,'meta_studio_inflight'::regclass))
 AND (SELECT count(*)=4 FROM pg_attribute WHERE attrelid='meta_studio_operations'::regclass
   AND attname IN ('title','content','progress','result') AND NOT attisdropped AND atttypid='bytea'::regtype
   AND (attname IN ('progress','result') OR attnotnull))
 AND EXISTS(SELECT FROM information_schema.columns WHERE table_schema=current_schema()
   AND table_name='meta_studio_operations' AND column_name='awaiting_confirmation' AND data_type='boolean' AND is_nullable='NO' AND column_default='false')
 AND (SELECT count(*)=2 FROM pg_attribute WHERE attrelid='meta_studio_connections'::regclass AND attname IN ('secret','catalog')
   AND attnotnull AND NOT attisdropped AND atttypid='bytea'::regtype)
 AND (SELECT count(*)=1 FROM information_schema.columns WHERE table_schema=current_schema()
  AND table_name='meta_studio_connections' AND column_name='can_write' AND is_nullable='NO' AND column_default='false')
 AND (SELECT count(*)=1 FROM information_schema.columns WHERE table_schema=current_schema()
  AND table_name='meta_studio_operations' AND column_name='state' AND is_nullable='NO' AND column_default='''draft''::text')
 AND (SELECT count(*)=1 FROM pg_index WHERE indisvalid AND indisunique AND indrelid='meta_studio_logins'::regclass AND pg_get_indexdef(indexrelid) LIKE '%(nonce_hash)%')`
