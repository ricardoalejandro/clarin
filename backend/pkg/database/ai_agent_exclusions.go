package database

const aiAgentExclusionsMigrationCheck = `WITH required(rel,col,kind,mandatory,initial) AS (VALUES
 ('ai_bots','exclusion_version','uuid',false,NULL),
 ('ai_agent_exclusions','account_id','uuid',true,NULL),
 ('ai_agent_exclusions','bot_id','uuid',true,NULL),
 ('ai_agent_exclusions','phone','text',true,NULL),
 ('ai_agent_exclusions','blocked','boolean',true,NULL),
 ('ai_agent_exclusions','changed_at','timestamp with time zone',true,'clock_timestamp()'))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
  WHERE a.attrelid=to_regclass(r.rel) AND a.attname=r.col AND NOT a.attisdropped
    AND format_type(a.atttypid,a.atttypmod)=r.kind AND a.attnotnull=r.mandatory
    AND pg_get_expr(d.adbin,d.adrelid) IS NOT DISTINCT FROM r.initial))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_exclusions'::regclass AND convalidated
     AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, bot_id, phone)')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_exclusions'::regclass AND convalidated
     AND contype='f' AND pg_get_constraintdef(oid)='FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='ai_agent_exclusions'::regclass AND convalidated
     AND contype='c' AND pg_get_constraintdef(oid) LIKE '%phone%^[1-9][0-9]{6,14}$%')
 AND EXISTS (SELECT FROM pg_index WHERE indrelid='ai_agent_exclusions'::regclass AND indisvalid
     AND indexrelid=to_regclass('ai_agent_exclusion_expiry') AND pg_get_indexdef(indexrelid,1,true)='changed_at'
     AND indnkeyatts=1 AND pg_get_expr(indpred,indrelid)='(NOT blocked)')`
