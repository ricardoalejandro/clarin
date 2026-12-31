package database

// Keep these postconditions usable by an older reader during a rolling upgrade.
const aiChatRequestsMigrationCheck = `WITH required(rel,col,kind,mandatory) AS (VALUES
 ('ai_chat_requests','account_id','uuid',true),
 ('ai_chat_requests','id','uuid',true),
 ('ai_chat_requests','scope_id','bytea',true),
 ('ai_chat_requests','bot_id','uuid',true),
 ('ai_chat_requests','publication_id','uuid',true),
 ('ai_chat_requests','device_id','uuid',true),
 ('ai_chat_requests','chat_id','uuid',true),
 ('ai_chat_requests','contact_id','uuid',true),
 ('ai_chat_requests','binding_revision','bigint',true),
 ('ai_chat_requests','group_id','uuid',true),
 ('ai_chat_requests','activity_key','text',true),
 ('ai_chat_requests','activity_name','text',true),
 ('ai_chat_requests','session_id','text',true),
 ('ai_chat_requests','session_label','text',true),
 ('ai_chat_requests','role','text',true),
 ('ai_chat_requests','fields','jsonb',true),
 ('ai_chat_requests','offered','text[]',true),
 ('ai_chat_requests','declined','text[]',true),
 ('ai_chat_requests','sources','jsonb',true),
 ('ai_chat_requests','policy_key','text',true),
 ('ai_chat_requests','state','text',true),
 ('ai_chat_requests','kind','text',true),
 ('ai_chat_requests','revision','bigint',true),
 ('ai_chat_requests','created_at','timestamptz',true),
 ('ai_chat_requests','updated_at','timestamptz',true),
 ('ai_chat_requests','expires_at','timestamptz',false),
 ('ai_chat_requests','reviewed_at','timestamptz',false),
 ('ai_chat_requests','reviewed_by','uuid',false),
 ('ai_chat_requests','notice_run_id','uuid',false),
 ('ai_chat_requests','notice_state','text',true),
 ('ai_chat_requests','notice_outgoing_id','uuid',false),
 ('ai_chat_request_effects','account_id','uuid',true),
 ('ai_chat_request_effects','scope_id','bytea',true),
 ('ai_chat_request_effects','incoming_id','uuid',true),
 ('ai_chat_request_effects','request_id','uuid',true),
 ('ai_chat_request_effects','slot','smallint',true),
 ('ai_chat_request_effects','resulting_revision','bigint',true),
 ('ai_chat_request_reviews','account_id','uuid',true),
 ('ai_chat_request_reviews','request_id','uuid',true),
 ('ai_chat_request_reviews','operation_id','uuid',true),
 ('ai_chat_request_reviews','reviewed_by','uuid',true),
 ('ai_chat_request_reviews','reviewed_at','timestamptz',true),
 ('ai_chat_request_reviews','resulting_revision','bigint',true),
 ('ai_chat_request_reviews','resulting_pending_count','integer',true),
 ('ai_agent_context','account_id','uuid',true),
 ('ai_agent_context','bot_id','uuid',true),
 ('ai_agent_context','chat_id','uuid',true),
 ('ai_agent_context','scope_id','bytea',true),
 ('ai_agent_context','cleared_at','timestamptz',false),
 ('ai_agent_context','introduced_at','timestamptz',false),
 ('ai_agent_context','run_id','uuid',false),
 ('ai_agent_context','question','text',true),
 ('ai_agent_context','question_at','timestamptz',false),
 ('ai_agent_context','outgoing_id','uuid',false),
 ('ai_agent_context','publication_id','uuid',false),
 ('ai_agent_context','revision','bigint',true),
 ('ai_agent_handoffs','account_id','uuid',true),
 ('ai_agent_handoffs','peer_digest','bytea',true),
 ('ai_agent_handoffs','chat_id','uuid',true),
 ('ai_agent_handoffs','started_at','timestamptz',true),
 ('ai_agent_handoffs','run_id','uuid',true),
 ('ai_agent_handoffs','notice','text',true),
 ('ai_agent_handoffs','outgoing_id','uuid',false)),
 guards(rel,definition) AS (VALUES
 ('ai_chat_requests','PRIMARY KEY (account_id, id)'),
 ('ai_chat_request_effects','PRIMARY KEY (account_id, scope_id, incoming_id, slot)'),
 ('ai_chat_request_reviews','PRIMARY KEY (account_id, operation_id)'),
 ('ai_agent_context','PRIMARY KEY (account_id, scope_id)'),
 ('ai_agent_handoffs','PRIMARY KEY (account_id, peer_digest)'),
 ('ai_chat_requests','FOREIGN KEY (account_id, chat_id) REFERENCES chats(account_id, id) ON DELETE CASCADE'),
 ('ai_chat_requests','FOREIGN KEY (account_id, contact_id) REFERENCES contacts(account_id, id) ON DELETE CASCADE'),
 ('ai_chat_requests','FOREIGN KEY (account_id, device_id) REFERENCES devices(account_id, id) ON DELETE CASCADE'),
 ('ai_chat_request_effects','FOREIGN KEY (account_id, scope_id, request_id) REFERENCES ai_chat_requests(account_id, scope_id, id) ON DELETE CASCADE'),
 ('ai_chat_request_reviews','FOREIGN KEY (account_id, request_id) REFERENCES ai_chat_requests(account_id, id) ON DELETE CASCADE'),
 ('ai_agent_context','FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE'),
 ('ai_agent_context','FOREIGN KEY (account_id, chat_id) REFERENCES chats(account_id, id) ON DELETE CASCADE'),
 ('ai_agent_handoffs','FOREIGN KEY (account_id, chat_id) REFERENCES chats(account_id, id) ON DELETE CASCADE')),
 indexes(idx,rel) AS (VALUES
 ('ai_chat_requests_primary','ai_chat_requests'),
 ('ai_chat_requests_pending','ai_chat_requests'),
 ('ai_chat_requests_queue','ai_chat_requests'),
 ('ai_chat_requests_context','ai_chat_requests'),
 ('ai_chat_requests_expiry','ai_chat_requests'),
 ('ai_chat_requests_notices','ai_chat_requests'),
 ('ai_chat_requests_contacts','ai_chat_requests'),
 ('ai_chat_requests_devices','ai_chat_requests'),
 ('ai_chat_request_effects_person','ai_chat_request_effects'),
 ('ai_chat_request_reviews_person','ai_chat_request_reviews'),
 ('ai_agent_context_by_chat','ai_agent_context'),
 ('ai_agent_context_by_bot','ai_agent_context'),
 ('ai_agent_context_by_run','ai_agent_context'),
 ('ai_agent_handoffs_by_chat','ai_agent_handoffs'),
 ('ai_agent_handoffs_by_run','ai_agent_handoffs'))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a WHERE a.attrelid=to_regclass(r.rel) AND a.attname=r.col
    AND NOT a.attisdropped AND a.attnotnull=r.mandatory AND a.atttypid=r.kind::regtype))
 AND NOT EXISTS (
  SELECT FROM guards g WHERE NOT EXISTS (
   SELECT FROM pg_constraint c WHERE c.conrelid=to_regclass(g.rel)
    AND c.contype IN ('p','f') AND c.convalidated AND pg_get_constraintdef(c.oid)=g.definition))
 AND NOT EXISTS (
  SELECT FROM indexes r WHERE NOT EXISTS (
   SELECT FROM pg_index i WHERE i.indrelid=to_regclass(r.rel) AND i.indexrelid=to_regclass(r.idx)
    AND i.indisvalid AND i.indisready))
 AND EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass('ai_bot_publications') AND attname='allow_private_ids'
             AND NOT attisdropped AND attnotnull AND atttypid='boolean'::regtype)
 AND EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass('messages') AND attname='ai_exclude_recall'
             AND NOT attisdropped AND attnotnull AND atttypid='boolean'::regtype)
 AND EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass('chats') AND attname='ai_recall_after'
             AND NOT attisdropped AND atttypid='timestamptz'::regtype)
 AND EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass('chats') AND tgname='clarin_reset_chat_recall_scope'
             AND tgenabled='O' AND NOT tgisinternal AND tgfoid=to_regprocedure('clarin_reset_chat_recall_scope()'))`

const aiAgentCatalogMigrationCheck = `WITH required(rel,col,kind,mandatory) AS (VALUES
 ('ai_agent_imports','account_id','uuid',true),
 ('ai_agent_imports','operation_id','uuid',true),
 ('ai_agent_imports','user_id','uuid',true),
 ('ai_agent_imports','bot_id','uuid',true),
 ('ai_agent_imports','revision','bigint',true),
 ('ai_agent_imports','fingerprint','text',true),
 ('ai_agent_imports','template','text',true),
 ('ai_agent_imports','source_rows','jsonb',true),
 ('ai_agent_imports','created_at','timestamptz',true)),
 guards(rel,definition) AS (VALUES
 ('ai_agent_imports','PRIMARY KEY (account_id, operation_id)'),
 ('ai_agent_imports','FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE')),
 indexes(idx,rel) AS (VALUES
 ('ai_agent_imports_bot_idx','ai_agent_imports'))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a WHERE a.attrelid=to_regclass(r.rel) AND a.attname=r.col
    AND NOT a.attisdropped AND a.attnotnull=r.mandatory AND a.atttypid=r.kind::regtype))
 AND NOT EXISTS (
  SELECT FROM guards g WHERE NOT EXISTS (
   SELECT FROM pg_constraint c WHERE c.conrelid=to_regclass(g.rel)
    AND c.contype IN ('p','f') AND c.convalidated AND pg_get_constraintdef(c.oid)=g.definition))
 AND NOT EXISTS (
  SELECT FROM indexes r WHERE NOT EXISTS (
   SELECT FROM pg_index i WHERE i.indrelid=to_regclass(r.rel) AND i.indexrelid=to_regclass(r.idx)
    AND i.indisvalid AND i.indisready))
 AND EXISTS (SELECT FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
   WHERE a.attrelid=to_regclass('accounts') AND a.attname='ai_nueva_acropolis_enabled' AND a.attnotnull
     AND a.atttypid='boolean'::regtype AND pg_get_expr(d.adbin,d.adrelid)='false' AND NOT a.attisdropped)`
