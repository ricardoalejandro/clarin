package database

const aiAgentMemoryMigrationCheck = `WITH required(rel,col,kind,required,initial) AS (VALUES
 ('ai_bot_runs','knowledge_version','text',true,'''''::text'),
 ('ai_agent_memory','account_id','uuid',true,NULL),
 ('ai_agent_memory','bot_id','uuid',true,NULL),
 ('ai_agent_memory','scope_digest','bytea',true,NULL),
 ('ai_agent_memory','version','uuid',true,'gen_random_uuid()'),
 ('ai_agent_memory','language','text',true,'''''::text'),
 ('ai_agent_memory','tone','text',true,'''''::text'),
 ('ai_agent_memory','detail','text',true,'''''::text'),
 ('ai_agent_memory','preferred_day','text',true,'''''::text'),
 ('ai_agent_memory','event_id','uuid',false,NULL),
 ('ai_agent_memory','source','text',true,'''''::text'),
 ('ai_agent_memory','updated_at','timestamp with time zone',false,NULL),
 ('ai_agent_memory','expires_at','timestamp with time zone',true,NULL),
 ('ai_agent_memory','context_after','timestamp with time zone',false,NULL))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
  WHERE a.attrelid=to_regclass(r.rel) AND a.attname=r.col AND NOT a.attisdropped
    AND format_type(a.atttypid,a.atttypmod)=r.kind AND a.attnotnull=r.required
    AND pg_get_expr(d.adbin,d.adrelid) IS NOT DISTINCT FROM r.initial))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_memory'::regclass AND convalidated
     AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, bot_id, scope_digest)')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_memory'::regclass AND convalidated
     AND contype='f' AND pg_get_constraintdef(oid)='FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_memory'::regclass AND convalidated
     AND conname='ai_agent_memory_retention' AND pg_get_constraintdef(oid) LIKE '%context_after%expires_at%updated_at%720%')
 AND (SELECT count(*)=6 FROM pg_constraint WHERE conrelid='ai_agent_memory'::regclass AND convalidated AND contype='c'
     AND CASE conname
       WHEN 'ai_agent_memory_scope_digest_check' THEN pg_get_constraintdef(oid) LIKE '%octet_length(scope_digest) = 32%'
       WHEN 'ai_agent_memory_language_check' THEN pg_get_constraintdef(oid) LIKE '%language = ANY%es%en%pt%fr%'
       WHEN 'ai_agent_memory_tone_check' THEN pg_get_constraintdef(oid) LIKE '%tone = ANY%formal%informal%'
       WHEN 'ai_agent_memory_detail_check' THEN pg_get_constraintdef(oid) LIKE '%detail = ANY%brief%detailed%'
       WHEN 'ai_agent_memory_preferred_day_check' THEN pg_get_constraintdef(oid) LIKE '%preferred_day = ANY%monday%tuesday%wednesday%thursday%friday%saturday%sunday%'
       WHEN 'ai_agent_memory_source_check' THEN pg_get_constraintdef(oid) LIKE '%source = ANY%customer%team%'
       ELSE false END)
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_bot_runs'::regclass AND convalidated AND contype='c'
     AND conname='ai_bot_runs_knowledge_version_check' AND pg_get_constraintdef(oid) LIKE '%knowledge_version%[0-9a-f]{64}%')
 AND EXISTS (SELECT FROM pg_index WHERE indrelid='ai_agent_memory'::regclass AND indisvalid
     AND indexrelid=to_regclass('ai_agent_memory_expiry') AND pg_get_indexdef(indexrelid,1,true)='expires_at'
     AND indnkeyatts=1 AND indpred IS NULL)`
