-- Run only on the isolated restored database, under the PostgreSQL migration
-- CPU budget. Rows contain aggregate counts for URL fields, never actual URLs.
\set ON_ERROR_STOP on
BEGIN READ ONLY;
SET LOCAL max_parallel_workers_per_gather=0;
SET LOCAL statement_timeout='90s';
SELECT format(
  'SELECT %L AS source_table, count(*) FILTER (WHERE %s) AS authenticated_media_refs, '
  'count(*) FILTER (WHERE %s) AS historical_media_host_refs, '
  'count(*) FILTER (WHERE %s) AS signed_minio_refs, '
  'count(*) FILTER (WHERE %s) AS backup_bucket_path_refs FROM %I.%I',
  table_name,
  string_agg(format('%I LIKE %L',column_name,'%/api/media/%'),' OR ' ORDER BY ordinal_position),
  string_agg(format('%I ILIKE %L',column_name,'%://media.clarin.naperu.cloud/%'),' OR ' ORDER BY ordinal_position),
  string_agg(format('(%1$I ~* %2$L AND %1$I ~* %3$L)',column_name,
      '(/clarin-media(-private)?/|://(media|minio)\.clarin\.naperu\.cloud/)',
      '[?&](X-Amz-Signature|Signature)='),' OR ' ORDER BY ordinal_position),
  string_agg(format('%I ILIKE %L',column_name,'%://%.clarin.naperu.cloud/backups/%'),' OR ' ORDER BY ordinal_position),
  table_schema,table_name
)
FROM information_schema.columns
WHERE table_schema='public' AND data_type IN ('text','character varying')
  AND (column_name ~ '(^|_)(url|uri)$' OR column_name IN ('url','avatar','photo','thumbnail'))
GROUP BY table_schema,table_name ORDER BY table_name
\gexec
ROLLBACK;
