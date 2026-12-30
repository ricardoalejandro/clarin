package database

// An incomplete lifecycle or an unscoped inventory FK could leak a private
// object after an interrupted upload. Fail deployment before serving traffic.
const aiAgentImagesMigrationCheck = `WITH required(col,kind,mandatory) AS (VALUES
 ('id','uuid',true), ('account_id','uuid',true), ('user_id','uuid',true), ('media_asset_id','uuid',true),
 ('filename','text',true), ('extension','text',true), ('digest','bytea',true),
 ('thumbnail','bytea',true),
 ('status','text',true), ('created_at','timestamp with time zone',true),
 ('cleanup_after','timestamp with time zone',false))
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a WHERE a.attrelid=to_regclass('ai_agent_images') AND a.attname=r.col
    AND NOT a.attisdropped AND a.attnotnull=r.mandatory AND format_type(a.atttypid,a.atttypmod)=r.kind))
 AND (SELECT count(*)=2 FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
   WHERE a.attrelid=to_regclass('ai_agent_images') AND NOT a.attisdropped
   AND ((a.attname='status' AND pg_get_expr(d.adbin,d.adrelid)='''uploading''::text')
    OR (a.attname='cleanup_after' AND pg_get_expr(d.adbin,d.adrelid)='(now() + ''01:00:00''::interval)')))
 AND (SELECT count(*)=5 FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_images') AND convalidated
   AND pg_get_constraintdef(oid) IN ('PRIMARY KEY (id)', 'UNIQUE (account_id, media_asset_id)',
     'FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE',
     'UNIQUE (account_id, digest)',
     'FOREIGN KEY (account_id, media_asset_id) REFERENCES media_assets(account_id, id)'))
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_images') AND convalidated
   AND conname='ai_image_lifecycle' AND pg_get_constraintdef(oid) LIKE '%ready%cleanup_after IS NULL%uploading%cleanup_after IS NOT NULL%')
 AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('ai_agent_images') AND tgenabled='O'
   AND tgname='clarin_storage_inventory_change' AND tgfoid=to_regprocedure('clarin_storage_inventory_source_change()'))
 AND EXISTS (SELECT FROM pg_index WHERE indrelid=to_regclass('ai_agent_images') AND indisvalid
   AND indexrelid=to_regclass('ai_image_cleanup') AND pg_get_indexdef(indexrelid,1,true)='cleanup_after'
   AND pg_get_expr(indpred,indrelid)='(cleanup_after IS NOT NULL)')
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_agent_images') AND convalidated
   AND pg_get_constraintdef(oid) LIKE '%octet_length(digest) = 32%')`
