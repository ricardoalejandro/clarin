package repository

import (
	"context"

	"github.com/google/uuid"
)

// MCPDeviceImpact is an administrative snapshot, never an authorization source.
// The device page needs no contacts, destinations or subscription identifiers.
type MCPDeviceImpact struct {
	ClientID   uuid.UUID `json:"client_id"`
	Name       string    `json:"name"`
	Deliveries int64     `json:"deliveries"`
	Notices    int64     `json:"notices"`
}

// Without a device, report only Dot connections whose binding disappeared.
// Before deletion, include all active connections configured for that device.
// Count each outstanding notice once, regardless of its recipient count.
func (r *MCPRepository) MessagingDeviceImpact(ctx context.Context, account uuid.UUID, device *uuid.UUID) ([]MCPDeviceImpact, error) {
	rows, err := r.db.Query(ctx, `
	SELECT c.id,c.name,
	  (SELECT count(*) FROM mcp_event_subscriptions s
	   JOIN mcp_event_outbox o ON o.account_id=s.account_id AND o.subscription_id=s.id
	     AND o.grant_session_id=s.session_id AND o.events_revision=s.events_revision
	   WHERE s.account_id=c.account_id AND s.client_id=c.id AND s.events_revision=c.events_revision
	     AND o.status IN ('pending','retry','sending')),
	  (SELECT count(*) FROM mcp_notices n
	   WHERE n.account_id=c.account_id AND n.client_id=c.id AND n.notice_revision=c.notice_revision
	     AND n.cancelled_at IS NULL AND (n.confirmed_at IS NOT NULL OR n.created_at>=NOW()-interval '30 minutes')
	     AND EXISTS (
	       SELECT FROM mcp_notice_recipients r
	       LEFT JOIN mcp_direct_sends a ON a.account_id=r.account_id AND a.client_id=r.client_id
	         AND a.notice_id=r.notice_id AND a.notice_recipient_id=r.recipient_id
	       WHERE r.account_id=n.account_id AND r.client_id=n.client_id AND r.notice_id=n.id
	         AND r.failure IS NULL AND a.state IS DISTINCT FROM 'sent'
	     ))
	FROM mcp_clients c
	WHERE c.account_id=$1 AND c.status='active' AND (
	  COALESCE(c.sender_device_id,c.read_device_id)=$2::uuid
	  OR ($2::uuid IS NULL AND c.events_enabled AND NOT EXISTS (
	    SELECT FROM mcp_selected_chat_lines line
	    JOIN devices d ON d.account_id=line.account_id AND d.id=line.device_id
	    WHERE line.account_id=c.account_id AND line.client_id=c.id AND line.device_id=c.sender_device_id
	      AND d.status IS DISTINCT FROM 'logged_out'
	  ))
	)
	ORDER BY c.name,c.id`, account, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPDeviceImpact{}
	for rows.Next() {
		var impact MCPDeviceImpact
		if err := rows.Scan(&impact.ClientID, &impact.Name, &impact.Deliveries, &impact.Notices); err != nil {
			return nil, err
		}
		out = append(out, impact)
	}
	return out, rows.Err()
}
