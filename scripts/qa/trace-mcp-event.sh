#!/usr/bin/env bash
# One bounded, read-only lookup. No connection strings, HTTP calls or chat text.
set -euo pipefail
runner=()
if [[ ${1:-} == --psql ]]; then
  shift
  runner=(psql)
else
  pg=$(docker ps --filter label=com.docker.compose.project=clarin \
       --filter label=com.docker.compose.service=postgres --format '{{.ID}}')
  if [[ ! $pg =~ ^[0-9a-f]{12,64}$ ]]; then
    echo 'No se encontró un único PostgreSQL de Clarín en ejecución.' >&2
    exit 1
  fi
  runner=(docker exec -i "$pg" sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"' psql)
fi
uuid='^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$'
utc='^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,6})?Z$'
if [[ $# != 3 || ! ${1:-} =~ $uuid || ! ${2:-} =~ $uuid || ! ${3:-} =~ $utc ]]; then
  echo 'Uso: bash trace-mcp-event.sh [--psql] UUID_MENSAJE UUID_CHAT AAAA-MM-DDTHH:MM:SSZ' >&2
  exit 2
fi
"${runner[@]}" -X -q -v ON_ERROR_STOP=1 -v message_id="$1" -v chat_id="$2" -v timestamp="$3" -f - <<'READ_ONLY_LOOKUP'
-- psql 16, sesión nueva. Uso y límites en docs/diagnostico-mcp-eventos.md.
\set ON_ERROR_STOP on
\set ECHO none
\set VERBOSITY terse
\set SHOW_CONTEXT never
\pset pager off
\pset null '—'
\x on

BEGIN READ ONLY;
SET LOCAL statement_timeout = '5s';
SET LOCAL lock_timeout = '250ms';
SET LOCAL idle_in_transaction_session_timeout = '10s';
SET LOCAL TIME ZONE 'UTC';
SET LOCAL search_path = pg_catalog, public, pg_temp;

-- Las variables se interpolan solo como literales. No mostrar entradas inválidas.
\if :{?message_id}
\else
  \set message_id ''
\endif
\if :{?chat_id}
\else
  \set chat_id ''
\endif
\if :{?timestamp}
\else
  \set timestamp ''
\endif
SELECT pg_input_is_valid(:'message_id','uuid')
   AND pg_input_is_valid(:'chat_id','uuid')
   AND :'timestamp' ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,6})?(Z|[+]00:00)$'
   AND pg_input_is_valid(:'timestamp','timestamptz') AS parametros_validos
\gset

\if :parametros_validos
-- messages.id es el UUID interno. La cuenta siempre proviene de esa fila.
WITH objetivo AS MATERIALIZED (
    SELECT m.id, m.account_id, m.device_id, m.chat_id, m.timestamp, m.created_at,
           m.sender->>'origin' = 'history' AS historico, m.is_from_me, m.is_edited,
           m.from_jid, m.group_mentions, coalesce(m.provider,'whatsapp_web') = 'whatsapp_web' AS web,
           mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after) AS oculto,
           EXISTS (SELECT FROM whatsapp_message_aliases a
                   WHERE a.account_id=m.account_id AND a.alias_message_id=m.id) AS es_alias,
           ch.jid, ch.channel_key, ch.binding_state, ch.whatsapp_owner_id,
           ch.device_id AS chat_device, ch.canonical_chat_id IS NULL AS canonico
    FROM messages m
    JOIN chats ch ON ch.id=m.chat_id AND ch.account_id=m.account_id
    WHERE m.id=:'message_id'::uuid AND m.chat_id=:'chat_id'::uuid
      AND date_trunc('second',m.timestamp)=date_trunc('second',:'timestamp'::timestamptz)
), evidencia AS MATERIALIZED (
    -- Conservar también eventos cuyo permiso original ya haya cambiado de línea.
    SELECT s.account_id, s.client_id, s.user_id, s.session_id, s.events_revision,
           s.id AS sub_id, s.status AS sub_estado, s.created_at AS alta, s.expires_at,
           o.id AS outbox_id, o.event_id, o.created_at AS encolado, o.status, o.attempts,
           o.last_error, o.next_attempt_at, o.lease_until, o.delivered_at,
           o.grant_session_id, o.events_revision AS revision_evento,
           sg.created_at AS permiso_desde, sg.revoked_at AS permiso_revocado
    FROM objetivo m
    JOIN mcp_event_subscriptions s ON s.account_id=m.account_id
    LEFT JOIN mcp_event_outbox o ON o.account_id=m.account_id AND o.subscription_id=s.id AND o.message_id=m.id
    LEFT JOIN mcp_event_session_grants sg ON sg.account_id=s.account_id AND sg.client_id=s.client_id
        AND sg.user_id=s.user_id AND sg.session_id=coalesce(o.grant_session_id,s.session_id)
    WHERE o.id IS NOT NULL OR sg.device_id=m.device_id
)
SELECT m.timestamp AS mensaje_utc, m.created_at AS registro_clarin_utc,
       CASE WHEN m.jid LIKE '%@g.us' THEN 'grupo'
            WHEN m.jid ~ '@(s[.]whatsapp[.]net|lid)$' THEN 'individual' ELSE 'otro' END AS tipo_chat,
       coalesce(m.historico,false) AS marca_historial, coalesce(m.is_from_me,false) AS propio,
       m.web AS whatsapp_web, m.oculto AS oculto_hoy, m.es_alias AS alias_hoy,
       EXISTS (SELECT FROM mcp_clients cl WHERE cl.account_id=m.account_id
               AND cl.sender_device_id=m.device_id AND cl.events_enabled) AS linea_con_eventos_hoy,
       CASE WHEN e.outbox_id IS NOT NULL THEN 'encolado'
            WHEN e.sub_id IS NOT NULL THEN 'candidata_sin_evento_conservado'
            ELSE 'sin_suscripcion_asociable' END AS evidencia,
       'sub_…'||left(encode(sha256(convert_to(e.sub_id,'UTF8')),'hex'),12) AS suscripcion,
       CASE WHEN e.outbox_id IS NOT NULL THEN 'confirmada_al_encolar'
            WHEN e.alta>m.created_at THEN 'alta_posterior'
            ELSE 'indeterminada' END AS vigencia_al_ingreso,
       e.alta AS primera_alta_utc, auditoria.ultima_alta AS alta_o_renovacion_sesion_hasta_ingreso_utc,
       rechazo.created_at AS ultimo_rechazo_sesion_hasta_ingreso_utc,
       CASE WHEN e.alta <= m.created_at
            THEN coalesce(rechazo.motivo,'sin_rechazo_conservado') END AS motivo_rechazo_sesion,
       e.permiso_desde AS permiso_desde_utc, e.permiso_revocado AS permiso_revocado_utc,
       e.sub_estado AS estado_suscripcion_hoy, e.expires_at AS vencimiento_registrado_utc,
       e.sub_estado='active' AND e.expires_at>now() AS suscripcion_en_plazo_hoy,
       CASE WHEN e.sub_id IS NOT NULL THEN g.session_id IS NOT NULL END AS permiso_valido_hoy,
       g.device_status='connected' AS linea_conectada_hoy,
       e.grant_session_id=e.session_id AND e.revision_evento=e.events_revision AS misma_autorizacion,
       -- Estos indicadores dependen de la identidad y de la configuración actuales.
       CASE WHEN g.session_id IS NOT NULL
            THEN '+'||split_part(autor.pn,'@',1)=ANY(c.events_authorized_phones) END AS autor_en_lista_hoy,
       CASE WHEN g.session_id IS NOT NULL THEN m.canonico AND m.chat_device=g.device_id
            AND m.whatsapp_owner_id=g.owner_id AND m.channel_key=clarin_device_chat_channel(g.account_id,g.device_id)
            AND CASE WHEN m.jid ~ '@(s[.]whatsapp[.]net|lid)$'
                     THEN autor.pn=CASE WHEN m.jid LIKE '%@s.whatsapp.net' THEN m.jid ELSE chat_pair.pn_jid END
                     WHEN m.jid LIKE '%@g.us' THEN c.events_group_mentions AND c.send_only
                          AND m.binding_state='verified_continuity' AND NOT coalesce(m.is_edited,false)
                          AND NOT EXISTS (SELECT FROM chat_group_hidden h WHERE h.account_id=m.account_id
                                          AND h.jid=m.jid AND h.channel_key=m.channel_key)
                          AND EXISTS (SELECT FROM chat_groups grp WHERE grp.account_id=m.account_id AND grp.chat_id=m.chat_id
                                      AND grp.membership_status='member' AND NOT grp.suspended AND (NOT grp.announce OR grp.is_admin))
                     ELSE false END END AS chat_apto_hoy,
       CASE WHEN m.jid LIKE '%@g.us' AND g.session_id IS NOT NULL THEN EXISTS (
           SELECT FROM whatsapp_conversation_owners own WHERE own.account_id=g.account_id AND own.id=g.owner_id
              AND ((nullif(own.own_pn,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',own.own_pn)))
                OR (nullif(own.own_lid,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',own.own_lid))))
       ) END AS mencion_asistente_hoy,
       e.outbox_id AS registro_entrega,
       CASE WHEN e.event_id ~ '^evt_[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}$' THEN e.event_id END AS event_id,
       e.encolado AS encolado_utc, e.status AS estado_evento, e.attempts AS contador_intentos,
       CASE WHEN e.last_error IN ('connection_refused','database_error','database_timeout','database_cancelled','timeout','tls_error','http_4xx','http_5xx',
                  'challenge_failed','authorization_revoked','payload_too_large','gone','line_unavailable','unsubscribed')
            THEN e.last_error WHEN e.last_error<>'' THEN 'otra' END AS ultima_categoria,
       CASE WHEN e.status IN ('pending','retry') THEN e.next_attempt_at END AS elegible_desde_utc,
       CASE WHEN e.status='sending' THEN e.lease_until END AS reserva_hasta_utc,
       CASE WHEN e.status IN ('pending','retry','sending') THEN EXISTS (
           SELECT FROM mcp_event_outbox anterior WHERE anterior.account_id=e.account_id
             AND anterior.subscription_id=e.sub_id AND anterior.status IN ('pending','retry','sending')
             AND (anterior.created_at,anterior.id)<(e.encolado,e.outbox_id)
       ) END AS espera_evento_previo,
       CASE WHEN e.status='delivered' THEN 'HTTP 2xx' ELSE 'sin_acuse_conservado' END AS acuse,
       e.delivered_at AS acuse_utc,
       d.id AS operacion_respuesta, d.reserved_at AS reserva_respuesta_utc, d.state AS estado_respuesta
FROM objetivo m
LEFT JOIN evidencia e ON e.account_id=m.account_id
LEFT JOIN mcp_clients c ON c.account_id=e.account_id AND c.id=e.client_id
LEFT JOIN mcp_authorized_event_grants g ON g.account_id=e.account_id AND g.client_id=e.client_id
    AND g.user_id=e.user_id AND g.session_id=e.session_id AND g.events_revision=e.events_revision AND g.device_id=m.device_id
LEFT JOIN whatsapp_identity_scopes sc ON sc.account_id=g.account_id AND sc.device_id=g.device_id
    AND sc.session_fingerprint=g.session_fingerprint AND sc.session_generation>0
LEFT JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=sc.account_id AND pair.device_id=sc.device_id
    AND pair.session_generation=sc.session_generation AND pair.lid_jid=m.from_jid
LEFT JOIN whatsapp_peer_identity_aliases chat_pair ON chat_pair.account_id=sc.account_id AND chat_pair.device_id=sc.device_id
    AND chat_pair.session_generation=sc.session_generation AND chat_pair.lid_jid=m.jid
CROSS JOIN LATERAL (SELECT CASE WHEN m.from_jid ~ '^[1-9][0-9]{6,14}@s[.]whatsapp[.]net$'
                              THEN m.from_jid ELSE pair.pn_jid END AS pn) autor
LEFT JOIN LATERAL (
    SELECT a.created_at AS ultima_alta FROM mcp_audit_events a
    WHERE a.client_id=e.client_id AND a.session_id=coalesce(e.grant_session_id,e.session_id)
      AND e.account_id::text=ANY(a.account_ids) AND a.event_type='events_subscribed'
      AND a.created_at BETWEEN e.alta AND m.created_at
    ORDER BY a.created_at DESC LIMIT 1
) auditoria ON true
-- Un rechazo de events/subscribe pertenece a la sesión. No identifica el destino.
LEFT JOIN LATERAL (
    SELECT a.created_at,
           CASE WHEN a.metadata->>'reason' IN (
               'content_type','invalid_request','protocol_version','offline','unauthorized',
               'consent_lookup','consent_required','invalid_params','renewal_lookup','offline_renewal_unavailable',
               'offline_renewal_mismatch','secret_protection','callback_verification',
               'destination_conflict','authority_changed','storage')
             THEN a.metadata->>'reason' ELSE 'otra_categoria' END AS motivo
    FROM mcp_audit_events a
    WHERE a.client_id=e.client_id AND a.session_id=coalesce(e.grant_session_id,e.session_id)
      AND a.account_ids=ARRAY[e.account_id::text] AND a.event_type='events_subscribe_denied'
      AND a.tool_name='events/subscribe' AND a.created_at BETWEEN e.alta AND m.created_at
    ORDER BY a.created_at DESC,a.id DESC LIMIT 1
) rechazo ON true
LEFT JOIN mcp_direct_sends d ON d.account_id=e.account_id AND d.client_id=e.client_id AND d.user_id=e.user_id
    AND d.session_id=e.grant_session_id AND d.event_reply_id=e.event_id AND d.chat_id=m.chat_id
ORDER BY e.encolado NULLS LAST, e.alta DESC, d.reserved_at;
\else
  \warn Se requieren message_id y chat_id internos de tipo UUID y timestamp UTC con segundos y zona Z o +00:00.
\endif
ROLLBACK;
READ_ONLY_LOOKUP
