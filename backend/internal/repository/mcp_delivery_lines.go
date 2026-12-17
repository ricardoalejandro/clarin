package repository

import (
	"context"

	"github.com/google/uuid"
)

// DotDeliveryLine identifies a WhatsApp companion, including its pairing.
// Reusing a device ID after pairing a different phone does not transfer access.
type DotDeliveryLine struct {
	AccountID, DeviceID uuid.UUID
	Fingerprint         string
}

// DotDeliveryLines uses the same live grant and subscription revision as the
// event dispatcher. Multiple subscriptions may share the same companion.
func (r *MCPRepository) DotDeliveryLines(ctx context.Context, accounts []uuid.UUID) (map[DotDeliveryLine]bool, error) {
	rows, err := r.db.Query(ctx, `SELECT DISTINCT g.account_id,g.device_id,g.session_fingerprint
		FROM mcp_event_subscriptions s `+mcpLiveGrantJoin+`
		WHERE s.account_id=ANY($1::uuid[]) AND s.event_name=$2 AND s.status='active' AND s.expires_at>NOW()`,
		accounts, MCPAssistantMessageEvent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := make(map[DotDeliveryLine]bool)
	for rows.Next() {
		var line DotDeliveryLine
		if err := rows.Scan(&line.AccountID, &line.DeviceID, &line.Fingerprint); err != nil {
			return nil, err
		}
		lines[line] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}
