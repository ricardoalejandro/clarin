package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// The administrative snapshot uses the same effective grants as authentication
// and delivery. A client can have several sessions, including older sessions
// outside the recent history. Only the exact subscribed grant proves linkage.
// A refresh changes last_seen_at, never first_seen_at. A delayed exchange
// can start a session after its successor. In that case the code consumption
// and session creation share the same transaction timestamp. Use this only
// to exclude a known older approval from the diagnostic. A grant without a
// retained code still has its own creation time. Authorization uses the views.
const mcpConnectionCheckProjectionSQL = `
WITH permissions AS (
	SELECT g.account_id, g.client_id, g.user_id, g.session_id, g.events_revision,
	       g.device_status, g.device_id, g.epoch_id, auth.first_seen_at
	FROM mcp_authorized_event_grants g
	JOIN mcp_sessions auth ON auth.id=g.session_id AND auth.client_id=g.client_id AND auth.user_id=g.user_id
	WHERE g.account_id=$1
), subscriptions AS (
	SELECT DISTINCT ON (s.client_id) s.id, s.account_id, s.client_id, s.user_id, s.session_id,
	       s.created_at, g.first_seen_at, g.device_id, g.epoch_id,
	       s.events_revision, s.status, s.expires_at, s.last_delivered_at,
	       g.session_id IS NOT NULL AS authorized, COALESCE(g.device_status='connected',false) AS online,
	       CASE WHEN s.last_error IN ('timeout','connection_refused','database_error','database_timeout','database_cancelled','tls_error','http_4xx','http_5xx',
	           'challenge_failed','gone','payload_too_large') THEN s.last_error ELSE '' END AS delivery_error
	FROM mcp_event_subscriptions s
	LEFT JOIN permissions g USING (account_id,client_id,user_id,session_id,events_revision)
	WHERE s.account_id=$1 AND s.event_name=$2
	ORDER BY s.client_id, s.events_revision DESC, (s.status='active') DESC, s.updated_at DESC, s.id
)
SELECT c.*, base.client_id IS NOT NULL, COALESCE(base.has_contacts,false), NOW(),
       CASE WHEN NOT c.events_enabled THEN ''
            WHEN c.sender_device_id IS NULL OR c.sender_epoch_id IS NULL OR c.sender_phone=''
              OR COALESCE(cardinality(c.events_authorized_phones),0)=0 THEN 'incomplete'
            WHEN line.device_id IS NOT NULL AND d.status IS DISTINCT FROM 'logged_out' THEN ''
            -- A new verified binding is only a recovery hint. Never select it,
            -- grant it permission, or infer ownership from a phone alone.
            WHEN EXISTS (
              SELECT FROM mcp_clients original
              JOIN mcp_verified_chat_lines candidate ON candidate.account_id=original.account_id
                AND candidate.owner_id=original.sender_owner_id AND candidate.phone=original.sender_phone
                AND candidate.epoch_id<>original.sender_epoch_id AND candidate.device_status='connected'
              WHERE original.account_id=c.account_id AND original.id=c.id
            ) THEN 'replaced'
            WHEN d.id IS NULL THEN 'retired'
            ELSE 'unavailable' END,
       consent.client_id IS NOT NULL, sub.events_revision,
       CASE WHEN sub.status='active' AND sub.expires_at>NOW() AND sub.online AND EXISTS (
         SELECT FROM permissions newer
         WHERE newer.account_id=sub.account_id AND newer.client_id=sub.client_id AND newer.user_id=sub.user_id
           AND newer.events_revision=sub.events_revision AND newer.device_id=sub.device_id AND newer.epoch_id=sub.epoch_id
           AND newer.first_seen_at>sub.first_seen_at
           AND NOT EXISTS (
             SELECT FROM mcp_oauth_codes code JOIN mcp_event_code_grants ec ON ec.code_id=code.id
             WHERE code.client_id=newer.client_id AND code.user_id=newer.user_id
               AND ec.account_id=newer.account_id AND ec.client_id=newer.client_id AND ec.user_id=newer.user_id
               AND ec.events_revision=newer.events_revision AND ec.device_id=newer.device_id AND ec.epoch_id=newer.epoch_id
               AND code.consumed_at=newer.first_seen_at AND code.created_at<GREATEST(sub.first_seen_at,sub.created_at)
           )
       ) THEN 'session_mismatch' ELSE COALESCE(sub.status,'') END,
       COALESCE(sub.authorized,false), COALESCE(sub.online,false), sub.expires_at,
       CASE WHEN sub.last_delivered_at IS NOT NULL AND EXISTS (
         SELECT FROM mcp_event_outbox o WHERE o.account_id=c.account_id AND o.subscription_id=sub.id
         AND o.grant_session_id=sub.session_id AND o.events_revision=sub.events_revision
         AND o.status='delivered' AND o.delivered_at=sub.last_delivered_at
       ) THEN sub.last_delivered_at END, COALESCE(sub.delivery_error,'')
FROM (SELECT ` + mcpClientColumns + ` FROM mcp_clients c WHERE account_id=$1 AND status<>'revoked') c
LEFT JOIN (SELECT g.account_id,g.client_id,bool_or(cardinality(` + mcpContactToolsSQL + `)>0) AS has_contacts
    FROM ` + mcpActiveGrantsSQL + ` g
    JOIN mcp_sessions s ON s.id=g.session_id AND s.client_id=g.client_id
    JOIN mcp_clients c ON c.id=g.client_id AND c.account_id=g.account_id
    WHERE g.account_id=$1 GROUP BY g.account_id,g.client_id) base
  ON base.account_id=c.account_id AND base.client_id=c.id
LEFT JOIN (SELECT DISTINCT account_id,client_id FROM permissions) consent
  ON consent.account_id=c.account_id AND consent.client_id=c.id
LEFT JOIN mcp_selected_chat_lines line
  ON line.account_id=c.account_id AND line.client_id=c.id AND line.device_id=c.sender_device_id
LEFT JOIN devices d ON d.account_id=c.account_id AND d.id=c.sender_device_id
LEFT JOIN subscriptions sub ON sub.account_id=c.account_id AND sub.client_id=c.id`

const mcpConnectionChecksSQL = mcpConnectionCheckProjectionSQL + ` ORDER BY c.created_at DESC,c.id`

func (r *MCPRepository) GetMessagingClientWithCheck(ctx context.Context, account, id uuid.UUID) (*domain.MCPClient, error) {
	row := r.db.QueryRow(ctx, mcpConnectionCheckProjectionSQL+` WHERE c.id=$3`, account, MCPAssistantMessageEvent, id)
	return scanMCPClientWithCheck(row, &mcpConnectionEvidence{})
}

type mcpConnectionEvidence struct {
	checkedAt                  time.Time
	lineIssue                  string
	permission                 bool
	revision                   *int64
	status                     string
	authorized, online         bool
	expiresAt, lastDeliveredAt *time.Time
	deliveryError              string
}

func (e mcpConnectionEvidence) apply(c *domain.MCPClient) {
	if !c.EventsEnabled {
		c.EventsStatus = "disabled"
		return
	}
	check := &domain.MCPEventsCheck{CheckedAt: e.checkedAt}
	c.EventsCheck, c.EventsStatus = check, "pending"
	switch {
	case e.lineIssue != "":
		check.State = e.lineIssue
	case !e.permission && e.revision != nil && *e.revision != c.EventsRevision:
		check.State = "changed"
	case !e.permission:
		check.State = "permission"
	case !e.authorized || e.revision == nil || *e.revision != c.EventsRevision || e.expiresAt == nil || (e.status != "active" && e.status != "error" && e.status != "session_mismatch"):
		check.State = "missing"
	default:
		check.ExpiresAt, check.LastDeliveredAt = e.expiresAt, e.lastDeliveredAt
		switch {
		case !e.expiresAt.After(e.checkedAt):
			check.State = "expired"
		case e.status == "error":
			check.State, c.EventsStatus, c.EventsLastError = "error", "error", e.deliveryError
		case !e.online:
			check.State = "offline"
		case e.status == "session_mismatch":
			// The lease is real, but its deliveries belong to the earlier session.
			check.State, check.LastDeliveredAt = "session_mismatch", nil
		default:
			check.State, c.EventsStatus = "active", "active"
		}
	}
}

// Reserve space for effective grants before filling the remaining page from
// recent history. The expensive grant joins never need to sort closed sessions.
// A temporarily inactive session remains revocable by the administrator.
const mcpSessionChecksSQL = `
WITH live AS (
	SELECT s.id, true AS operational, sub.id IS NOT NULL AS subscribed
	FROM ` + mcpActiveGrantsSQL + ` base
	JOIN mcp_sessions s ON s.id=base.session_id AND s.client_id=base.client_id
	LEFT JOIN mcp_authorized_event_grants g ON g.account_id=base.account_id AND g.client_id=base.client_id
	  AND g.user_id=base.user_id AND g.session_id=base.session_id AND g.device_status IS DISTINCT FROM 'logged_out'
	LEFT JOIN mcp_event_subscriptions sub ON sub.account_id=g.account_id AND sub.client_id=g.client_id
	  AND sub.user_id=g.user_id AND sub.session_id=g.session_id AND sub.events_revision=g.events_revision
	  AND sub.event_name=$2 AND sub.status='active' AND sub.expires_at>NOW()
	WHERE base.account_id=$1
	ORDER BY subscribed DESC,s.last_seen_at DESC,s.id LIMIT 200
), selected AS (
	SELECT id,operational,subscribed FROM live
	UNION ALL
	(SELECT s.id,false,false FROM mcp_sessions s JOIN mcp_clients c ON c.id=s.client_id
	 WHERE c.account_id=$1 AND NOT EXISTS (SELECT FROM live WHERE live.id=s.id)
	 ORDER BY s.last_seen_at DESC,s.id LIMIT (200-(SELECT COUNT(*) FROM live)))
)
SELECT s.id, s.client_id, c.name, s.transport,
       CASE WHEN s.status<>'active' THEN s.status WHEN s.expires_at<=NOW() THEN 'expired'
            WHEN NOT selected.operational THEN 'inactive' ELSE 'active' END,
       s.first_seen_at, s.last_seen_at, s.disconnected_at, s.expires_at, selected.subscribed,
       CASE WHEN selected.operational THEN ` + mcpContactToolsSQL + ` ELSE '{}'::text[] END
FROM selected JOIN mcp_sessions s ON s.id=selected.id
JOIN mcp_clients c ON c.id=s.client_id AND c.account_id=$1
ORDER BY selected.subscribed DESC,selected.operational DESC,s.last_seen_at DESC,s.id`
