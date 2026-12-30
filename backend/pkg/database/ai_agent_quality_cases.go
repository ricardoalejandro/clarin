package database

const aiAgentQualityCasesMigrationCheck = `WITH required(col,kind,initial) AS (VALUES
 ('account_id','uuid',NULL),('bot_id','uuid',NULL),('id','uuid','gen_random_uuid()'),
 ('question','text',NULL),('expected','text',NULL),
 ('created_at','timestamp with time zone','clock_timestamp()'))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
  WHERE a.attrelid=to_regclass('ai_agent_quality_cases') AND a.attname=r.col
    AND NOT a.attisdropped AND a.attnotnull AND format_type(a.atttypid,a.atttypmod)=r.kind
    AND pg_get_expr(d.adbin,d.adrelid) IS NOT DISTINCT FROM r.initial))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_quality_cases') AND convalidated
     AND contype='p' AND pg_get_constraintdef(oid)='PRIMARY KEY (account_id, bot_id, id)')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_quality_cases') AND convalidated
     AND contype='f' AND pg_get_constraintdef(oid)='FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_quality_cases') AND convalidated
     AND contype='c' AND conname='ai_quality_question' AND
         pg_get_constraintdef(oid) = $expr$CHECK ((((char_length(question) >= 1) AND (char_length(question) <= 600)) AND (question !~ '^[[:space:]]|[[:space:]]$'::text)))$expr$)
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_quality_cases') AND convalidated
     AND contype='c' AND conname='ai_quality_expected' AND
         pg_get_constraintdef(oid) = $expr$CHECK ((expected = ANY (ARRAY['answer'::text, 'clarify'::text, 'offer'::text, 'off_topic'::text, 'privacy'::text, 'image'::text])))$expr$)
 AND EXISTS (SELECT FROM pg_index WHERE indrelid=to_regclass('ai_agent_quality_cases') AND indexrelid=to_regclass('ai_quality_question_once')
     AND indisvalid AND indisunique AND indnkeyatts=3 AND indpred IS NULL
     AND pg_get_indexdef(indexrelid,1,true)='account_id' AND pg_get_indexdef(indexrelid,2,true)='bot_id'
     AND pg_get_indexdef(indexrelid,3,true) = $expr$lower(regexp_replace(question, '[[:space:]]+'::text, ' '::text, 'g'::text))$expr$)`
