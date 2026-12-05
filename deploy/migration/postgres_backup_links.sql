-- On the isolated rehearsal only. The client receives schema names and counts.
-- Historical payloads may hold JSON encoded as text or include escaped slashes.
\set VERBOSITY verbose
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL max_parallel_workers_per_gather=0;
SET LOCAL statement_timeout='300s';
SET LOCAL lock_timeout='3s';
WITH application_tables AS (
    SELECT DISTINCT c.table_name FROM information_schema.columns c
    JOIN information_schema.tables t USING (table_schema,table_name)
    WHERE c.table_schema='public' AND t.table_type='BASE TABLE' AND c.table_name !~ '^whatsmeow_'
      AND (c.table_name ~ 'message|chat|campaign|attachment|media|storage|catalog'
           OR c.column_name ~ 'object_key|bucket|attachment|media_url')
), fields AS (
    SELECT c.table_name,c.column_name,c.ordinal_position,c.data_type,
       CASE WHEN c.table_name='messages' AND c.column_name IN ('body','quoted_body','poll_question','contact_vcard')
                  OR c.table_name='chats' AND c.column_name='last_message'
                  OR c.table_name='eros_messages' AND c.column_name IN ('content','body')
                  OR c.column_name IN ('message_template','caption','comment','comment_text') THEN 'user_text'
            WHEN c.data_type IN ('json','jsonb','ARRAY') THEN 'structured'
            WHEN c.column_name ~ '(url|uri|bucket|object_key|storage_key|path)' THEN 'locator'
            ELSE 'other_text' END AS field_kind
    FROM information_schema.columns c JOIN application_tables t USING(table_name)
    WHERE c.table_schema='public' AND (c.data_type IN ('text','character varying','character','json','jsonb')
             OR (c.data_type='ARRAY' AND c.udt_name IN ('_text','_varchar','_json','_jsonb')))
)
SELECT format($scan$
    SELECT json_build_array('scope',%L,%s,%s,%s);
    WITH candidates AS MATERIALIZED (
      SELECT fields.field,fields.kind,lower(replace(replace(replace(replace(replace(fields.value,chr(92)||'/', '/'),
          chr(92)||chr(34),chr(34)),chr(92)||'u002f','/'),'%%2F','/'),'%%2f','/')) AS s
      FROM public.%I AS source
      CROSS JOIN LATERAL (VALUES %s) fields(field,kind,value)
      WHERE fields.value ILIKE '%%backups%%'
    )
    SELECT json_build_array('count',%L,field,kind,count(*),
        count(*) FILTER(WHERE s ~ 's3://backups($|[/#?&[:space:]"<>])'),
        count(*) FILTER(WHERE s ~ 'https?://(media\.clarin\.naperu\.cloud|minio\.clarin\.naperu\.cloud|clarin-media-preview-[a-z0-9.-]+\.sslip\.io|clarin-minio|minio|localhost|127\.0\.0\.1|[0-9.]+:9000|s3([.-][a-z0-9.-]+)?\.amazonaws\.com)(:[0-9]+)?/([^?#[:space:]"<>]*/)?backups($|[/#?&[:space:]"<>])'),
        count(*) FILTER(WHERE s ~ 'https?://backups\.[a-z0-9.-]+(:[0-9]+)?($|[/#?[:space:]"<>])'),
        count(*) FILTER(WHERE (field ~ 'bucket' AND btrim(s)='backups')
              OR s ~ '"([a-z0-9_-]*bucket(name|_name)?)"[[:space:]]*:[[:space:]]*"backups"'
              OR s ~ '[?&](bucket|bucketname|bucket_name)=backups($|[&#[:space:]"<>])'),
        count(*) FILTER(WHERE s ~ 'https?://[^/?#[:space:]"<>]+/([^?#[:space:]"<>]*/)?backups($|[/#?&[:space:]"<>])'),
        count(*) FILTER(WHERE s ~ '(^|[[:space:]"(])/?backups/|/api/[^[:space:]"<>]*/backups/|"(object_key|key|path)"[[:space:]]*:[[:space:]]*"/?backups/'))
    FROM candidates GROUP BY field,kind ORDER BY field
    $scan$,
    table_name,count(*),count(*) FILTER(WHERE data_type IN ('json','jsonb')),count(*) FILTER(WHERE data_type='ARRAY'),
    table_name,string_agg(format('(%L,%L,source.%I::text)',column_name,field_kind,column_name),',' ORDER BY ordinal_position),
    table_name)
FROM fields GROUP BY table_name ORDER BY table_name
\gexec
ROLLBACK;
