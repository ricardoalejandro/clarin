package database

const aiSuggestionsMigrationCheck = `WITH fields(rel,col,kind,mandatory) AS (VALUES
 ('ai_bot_chat_controls','suggesting_since','timestamptz',false),
 ('ai_bot_chat_controls','context_after','timestamptz',false),
 ('ai_agent_suggestions','account_id','uuid',true),
 ('ai_agent_suggestions','chat_id','uuid',true),
 ('ai_agent_suggestions','run_id','uuid',true),
 ('ai_agent_suggestions','id','uuid',true),
 ('ai_agent_suggestions','payload','bytea',true),
 ('ai_agent_suggestions','expires_at','timestamptz',true),
 ('ai_suggestion_costs','account_id','uuid',true),
 ('ai_suggestion_costs','run_id','uuid',true),
 ('ai_suggestion_costs','id','uuid',true),
 ('ai_suggestion_costs','requested_at','timestamptz',true)
)
SELECT NOT EXISTS(SELECT FROM fields WHERE NOT EXISTS(
    SELECT FROM pg_attribute WHERE attrelid=to_regclass(rel) AND attname=col
    AND NOT attisdropped AND attnotnull=mandatory AND atttypid=to_regtype(kind)))
AND NOT EXISTS (SELECT FROM (VALUES ('ai_suggestion_expiry'),('ai_suggestion_run'),('ai_suggestion_spend'),('ai_suggestion_cost_run')) x(idx)
 WHERE NOT EXISTS (SELECT FROM pg_index WHERE indexrelid=to_regclass(idx) AND indisvalid AND indisready))
AND (SELECT count(*)=3 FROM pg_constraint WHERE conrelid IN(to_regclass('ai_agent_suggestions'),to_regclass('ai_suggestion_costs'))
 AND contype='f' AND confdeltype='c' AND cardinality(conkey)=2 AND convalidated)
AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid IN(to_regclass('ai_agent_suggestions'),to_regclass('ai_suggestion_costs'))
 AND contype='p' AND cardinality(conkey)=2 AND convalidated)`
