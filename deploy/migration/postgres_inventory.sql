-- psql -X -qAt, already inside a read-only repeatable-read transaction.
-- All output stays private. Row references and per-account distributions are
-- fingerprinted in PostgreSQL; no customer row or session payload is exported.
SET LOCAL search_path=pg_catalog, public;
SELECT json_build_array('database',pg_encoding_to_char(encoding),datcollate,datctype,datlocprovider,
                         datcollversion,pg_database_collation_actual_version(oid),pg_get_userbyid(datdba),datacl)
FROM pg_database WHERE datname=current_database();
SELECT json_build_array('extension',extname,extversion) FROM pg_extension;
SELECT json_build_array('relation',n.nspname,c.relname,c.relkind,c.relrowsecurity,c.relforcerowsecurity,
                         pg_get_userbyid(c.relowner),c.relacl,c.relpersistence)
FROM pg_class c JOIN pg_namespace n ON c.relnamespace=n.oid
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema' AND c.relkind IN ('r','p','v','m','S');
SELECT json_build_array('column',n.nspname,c.relname,a.attname,format_type(a.atttypid,a.atttypmod),
                         a.attnotnull,a.attidentity,a.attgenerated,pg_get_expr(d.adbin,d.adrelid))
FROM pg_attribute a JOIN pg_class c ON a.attrelid=c.oid JOIN pg_namespace n ON c.relnamespace=n.oid
LEFT JOIN pg_attrdef d ON (d.adrelid,d.adnum)=(a.attrelid,a.attnum)
WHERE a.attnum>0 AND NOT a.attisdropped AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
  AND c.relkind IN ('r','p','v','m');
SELECT json_build_array('constraint',n.nspname,c.relname,t.conname,pg_get_constraintdef(t.oid),t.convalidated)
FROM pg_constraint t JOIN pg_class c ON c.oid=t.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema';
SELECT json_build_array('index',n.nspname,c.relname,pg_get_indexdef(i.indexrelid),i.indisvalid,i.indisready)
FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema';
SELECT json_build_array('trigger',n.nspname,c.relname,t.tgname,pg_get_triggerdef(t.oid),t.tgenabled)
FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE NOT t.tgisinternal AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema';
SELECT json_build_array('function',n.nspname,p.proname,pg_get_function_identity_arguments(p.oid),
                         md5(pg_get_functiondef(p.oid)),pg_get_userbyid(p.proowner),p.proacl)
FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema' AND p.prokind IN ('f','p');
SELECT json_build_array('sequence',schemaname,sequencename,sequenceowner,data_type,start_value,
                         min_value,max_value,increment_by,cycle,cache_size) FROM pg_sequences;
-- Compare the safety of the next serial/identity value without calling nextval.
-- last_value itself is nontransactional and can advance during an online snapshot.
SELECT format('SELECT json_build_array(''sequence_safe'',%L,coalesce((SELECT CASE WHEN is_called THEN last_value::numeric + %s ELSE last_value END FROM %I.%I) %s (SELECT %s(%I) FROM %I.%I),true))',
              sn.nspname||'.'||s.relname, q.seqincrement,sn.nspname,s.relname,
              CASE WHEN q.seqincrement>0 THEN '>' ELSE '<' END,
              CASE WHEN q.seqincrement>0 THEN 'max' ELSE 'min' END,a.attname,tn.nspname,t.relname)
FROM pg_sequence q JOIN pg_class s ON s.oid=q.seqrelid JOIN pg_namespace sn ON sn.oid=s.relnamespace
JOIN pg_depend d ON d.classid='pg_class'::regclass AND d.objid=s.oid AND d.deptype IN ('a','i')
JOIN pg_class t ON d.refclassid='pg_class'::regclass AND t.oid=d.refobjid
JOIN pg_namespace tn ON tn.oid=t.relnamespace JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=d.refobjsubid
WHERE NOT q.seqcycle
\gexec
SELECT json_build_array('view',schemaname,viewname,md5(definition)) FROM pg_views
WHERE schemaname !~ '^pg_' AND schemaname <> 'information_schema';
WITH relations AS (
  SELECT c.oid,format('%I.%I',n.nspname,c.relname) AS qualified
  FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
  WHERE c.relkind IN ('r','p') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
), keys AS (
  SELECT r.oid,r.qualified,string_agg(format('t.%I',a.attname),',' ORDER BY a.attname)
              FILTER (WHERE a.attname IS NOT NULL) AS columns
  FROM relations r LEFT JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped
  AND (a.attname IN ('id','account_id','contact_id','chat_id','lead_id') OR EXISTS
       (SELECT FROM pg_constraint k WHERE k.conrelid=a.attrelid AND k.contype IN ('p','f')
         AND a.attnum=ANY(k.conkey)))
  GROUP BY r.oid,r.qualified
)
SELECT format('SELECT json_build_array(''rows'',%L,count(*),%s) FROM %s t',
              qualified,CASE WHEN columns IS NULL THEN 'null' ELSE
                format('coalesce(sum(hashtextextended(ROW(%s)::text,0)::numeric),0)',columns) END, qualified)
FROM keys ORDER BY qualified
\gexec
SELECT format('SELECT json_build_array(''accounts'',%L,md5(coalesce(string_agg(account_key||'':''||n,'','' ORDER BY account_key),''''))) FROM (SELECT coalesce(account_id::text,''~'') account_key,count(*)::text n FROM %I.%I GROUP BY account_id) s',
              n.nspname||'.'||c.relname,n.nspname,c.relname)
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_attribute a ON a.attrelid=c.oid
WHERE c.relkind IN ('r','p') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
  AND a.attname='account_id' AND NOT a.attisdropped ORDER BY n.nspname,c.relname
\gexec
SELECT json_build_array('lead_contact_mismatches', count(*)) FROM public.leads l
LEFT JOIN public.contacts c ON c.id=l.contact_id AND c.account_id=l.account_id
WHERE l.contact_id IS NOT NULL AND c.id IS NULL;
SELECT json_build_array('chat_contact_mismatches', count(*)) FROM public.chats h
LEFT JOIN public.contacts c ON c.id=h.contact_id AND c.account_id=h.account_id
WHERE h.contact_id IS NOT NULL AND c.id IS NULL;
