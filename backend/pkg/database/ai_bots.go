package database

// Verify the safety-critical defaults and index definitions, not just names.
// The previous binary can continue using the independent bot_flows tables.
const aiBotsMigrationCheck = `WITH required(rel,col,kind,required,initial) AS (VALUES
 ('ai_bot_credentials','ciphertext','bytea',false,NULL),
 ('ai_bot_credentials','revision','bigint',true,'0'),
 ('ai_bots','profile','jsonb',true,NULL),
 ('ai_bots','revision','bigint',true,'1'),
 ('ai_bots','tested_revision','bigint',false,NULL),
 ('ai_bots','tested_key_revision','bigint',false,NULL),
 ('ai_bots','tested_model','text',false,NULL),
 ('ai_bot_publications','profile','jsonb',true,NULL),
 ('ai_bot_publications','line_binding','text',true,NULL),
 ('ai_bot_publications','line_generation','text',true,NULL),
 ('ai_bot_publications','model','text',true,NULL),
 ('ai_bot_publications','activated_membership','uuid',false,NULL),
 ('ai_bot_publications','active','boolean',true,'false'),
 ('ai_bot_publications','audience','text',true,'''pilot''::text'),
 ('ai_bot_publications','daily_limit','integer',true,NULL),
 ('ai_bot_publications','pilot_phones','text[]',true,'''{}''::text[]'),
 ('ai_bot_runs','incoming_digest','bytea',false,NULL),
 ('ai_bot_runs','requested_at','timestamp with time zone',false,NULL),
 ('ai_bot_runs','hard_stop','boolean',true,'false'),
 ('ai_bot_chat_controls','peer_digest','bytea',true,NULL),
 ('ai_bot_chat_controls','paused','boolean',true,'false'),
 ('ai_bot_chat_controls','revision','bigint',true,'1'),
 ('ai_bot_chat_controls','resumed_at','timestamp with time zone',false,NULL),
 ('ai_bot_runs','state','text',true,'''queued''::text')
)
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
  WHERE a.attrelid=to_regclass(r.rel) AND a.attname=r.col AND NOT a.attisdropped
    AND format_type(a.atttypid,a.atttypmod)=r.kind AND a.attnotnull=r.required
    AND pg_get_expr(d.adbin,d.adrelid) IS NOT DISTINCT FROM r.initial))
 AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid='ai_bot_publications'::regclass
    AND contype='f' AND convalidated AND confdeltype='c'
    AND pg_get_constraintdef(oid) IN (
      'FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE',
      'FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE CASCADE'))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_bot_publications'::regclass
     AND conname='ai_bot_audience' AND convalidated AND pg_get_constraintdef(oid) LIKE '%cardinality(pilot_phones)%')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_bot_publications'::regclass
     AND convalidated AND pg_get_constraintdef(oid)='FOREIGN KEY (activated_membership) REFERENCES user_accounts(id) ON DELETE SET NULL')
 AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid='user_accounts'::regclass AND tgname='ai_bot_revoke_membership'
     AND tgenabled='O' AND tgfoid=to_regprocedure('clarin_ai_revoke_publication()'))
 AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid='users'::regclass AND tgname='ai_bot_disable_operator'
     AND tgenabled='O' AND tgfoid=to_regprocedure('clarin_ai_disable_operator()'))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_bot_chat_controls'::regclass AND convalidated
     AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, peer_digest)')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_bot_chat_controls'::regclass AND convalidated
     AND conname='ai_bot_resume_scope' AND pg_get_constraintdef(oid) LIKE '%publication_id%binding_revision%resumed_at%')
 AND EXISTS (SELECT FROM pg_index WHERE indrelid='chat_send_operations'::regclass AND indisvalid
     AND indexrelid=to_regclass('ai_bot_pending_human') AND pg_get_indexdef(indexrelid,2,true)='provider_chat_id')
 AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid='ai_bot_runs'::regclass
     AND contype='u' AND pg_get_constraintdef(oid) IN ('UNIQUE (account_id, incoming_id)','UNIQUE (account_id, incoming_digest)'))
 AND (SELECT count(DISTINCT pg_get_indexdef(indexrelid,2,true))=2 FROM pg_index WHERE indrelid='ai_bot_publications'::regclass AND indisvalid AND indisunique
     AND pg_get_expr(indpred,indrelid)='active' AND pg_get_indexdef(indexrelid,1,true)='account_id'
     AND pg_get_indexdef(indexrelid,2,true) IN ('line_phone','device_id') AND indnkeyatts=2)
 AND (SELECT count(*)=6 FROM pg_index WHERE indrelid='ai_bot_runs'::regclass AND indisvalid
     AND indexrelid IN (to_regclass('ai_bot_pending'),to_regclass('ai_bot_busy_chat'),to_regclass('ai_bot_conversation'),
                        to_regclass('ai_bot_activity'),to_regclass('ai_bot_budget'),to_regclass('ai_bot_retention')))`
