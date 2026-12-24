#!/usr/bin/env bash
# Post-deployment check for one account. Never print addresses or OAuth data.
set -euo pipefail
mode=docker
if [[ ${1:-} == --psql ]]; then mode=psql; shift; fi
uuid='^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$'
if [[ $# != 1 || ! ${1:-} =~ $uuid ]]; then
  echo 'Uso: bash scripts/qa/check-whatsapp-dot.sh [--psql] UUID_CUENTA' >&2
  exit 2
fi
runner=(psql)
if [[ $mode == docker ]]; then
  pg=$(docker ps --filter label=com.docker.compose.project=clarin \
       --filter label=com.docker.compose.service=postgres --format '{{.ID}}')
  if [[ ! $pg =~ ^[0-9a-f]{12,64}$ ]]; then
    echo 'Se requiere un único PostgreSQL del proyecto Clarín.' >&2
    exit 1
  fi
  runner=(docker exec -i "$pg" sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"' psql)
fi
"${runner[@]}" -X -q -w -v ON_ERROR_STOP=1 -v account="$1" -f - <<'SQL'
\pset pager off
\set VERBOSITY terse
\set SHOW_CONTEXT never
\x on
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog, public, pg_temp;
SET LOCAL statement_timeout = '5s';
SET LOCAL lock_timeout = '250ms';
SET LOCAL idle_in_transaction_session_timeout = '10s';
SET LOCAL jit = off;
-- With ON_ERROR_STOP, a missing account fails instead of returning six zeros.
SELECT true AS account_found FROM accounts WHERE id=:'account'::uuid \gset
WITH lines AS (
  SELECT d.account_id, d.id AS device_id, s.session_generation
  FROM devices d
  LEFT JOIN mcp_verified_chat_lines v ON v.account_id=d.account_id AND v.device_id=d.id
  LEFT JOIN whatsapp_identity_scopes s ON s.account_id=v.account_id AND s.device_id=v.device_id
    AND s.session_fingerprint=v.session_fingerprint AND s.session_generation>0
  WHERE d.account_id=:'account'::uuid AND d.status='connected' AND d.delete_operation_id IS NULL
    AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
), verified AS (
  SELECT t.lid_jid IS NOT NULL AS matches
  FROM lines l
  JOIN whatsapp_peer_identity_aliases a USING (account_id,device_id,session_generation)
  LEFT JOIN whatsapp_transport_pairs t USING (account_id,device_id,session_generation,pn_jid,lid_jid)
  WHERE a.source_priority>=80 AND a.observed_at IS NOT NULL
), dot AS (
  SELECT EXISTS (
    SELECT FROM mcp_active_event_grants g
    JOIN mcp_event_subscriptions s USING (account_id,client_id,user_id,session_id,events_revision)
    WHERE g.account_id=c.account_id AND g.client_id=c.id AND g.events_revision=c.events_revision
      AND s.event_name='whatsapp.assistant.message.received'
      AND s.status='active' AND s.expires_at>now()
  ) AS subscribed
  FROM mcp_clients c
  WHERE c.account_id=:'account'::uuid AND c.status<>'revoked' AND c.events_enabled
)
SELECT (SELECT count(*) FROM lines) AS lineas_conectadas,
       (SELECT count(*) FROM lines WHERE session_generation IS NULL) AS lineas_sin_sesion_verificada,
       (SELECT count(*) FROM verified) AS pares_verificados,
       (SELECT count(*) FROM verified WHERE NOT matches) AS pares_sin_coincidencia,
       (SELECT count(*) FROM dot) AS conexiones_con_eventos,
       (SELECT count(*) FROM dot WHERE subscribed) AS con_permiso_y_suscripcion;
ROLLBACK;
SQL
