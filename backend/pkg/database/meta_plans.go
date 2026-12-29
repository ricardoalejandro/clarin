package database

const metaPlansCheck = `SELECT
 EXISTS(SELECT FROM pg_constraint WHERE conrelid='meta_studio_plans'::regclass AND contype='p'
   AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, user_id, id)')
 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='meta_studio_plans'::regclass AND convalidated
   AND confrelid='user_accounts'::regclass AND confdeltype='c'
   AND pg_get_constraintdef(oid) LIKE 'FOREIGN KEY (user_id, account_id) REFERENCES user_accounts(user_id, account_id)%')
 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid='meta_studio_operations'::regclass AND convalidated
   AND confrelid='meta_studio_plans'::regclass AND confdeltype='a'
   AND pg_get_constraintdef(oid) LIKE 'FOREIGN KEY (account_id, user_id, plan_id) REFERENCES meta_studio_plans(account_id, user_id, id)%')
 AND EXISTS(SELECT FROM pg_attribute WHERE attrelid='meta_studio_plans'::regclass AND attname='brief'
   AND attnotnull AND NOT attisdropped AND atttypid='bytea'::regtype)
 AND EXISTS(SELECT FROM pg_attribute WHERE attrelid='meta_studio_operations'::regclass AND attname='plan_id'
   AND NOT attnotnull AND NOT attisdropped AND atttypid='uuid'::regtype AND NOT atthasdef)
 AND EXISTS(SELECT FROM pg_index WHERE indexrelid='meta_studio_plan_list'::regclass AND indisvalid
   AND pg_get_indexdef(indexrelid) LIKE '%(account_id, user_id, created_at DESC, id DESC)%')
 AND EXISTS(SELECT FROM pg_index WHERE indexrelid='meta_studio_plan_items'::regclass AND indisvalid AND indpred IS NOT NULL
   AND pg_get_indexdef(indexrelid) LIKE '%(account_id, user_id, plan_id, updated_at DESC, id DESC)%')`
