package whatsapp

import (
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/types/events"
	"time"
)

// A provider-supplied disappearing timer applies only to external projections.
// Without a reliable duration or start, suppress the content from MCP immediately.
func markMCPDisappearing(m *domain.Message, evt *events.Message) {
	if m == nil || evt == nil {
		return
	}
	m.IsViewOnce = m.IsViewOnce || evt.IsViewOnce || evt.IsViewOnceV2 || evt.IsViewOnceV2Extension
	seconds := evt.SourceWebMsg.GetEphemeralDuration()
	_, info, _ := forwardingContent(evt.Message)
	if n := info.GetExpiration(); n != 0 && (seconds == 0 || n < seconds) {
		seconds = n
	}
	if seconds == 0 && !evt.IsEphemeral && evt.RawMessage.GetEphemeralMessage() == nil {
		return
	}
	start := evt.Info.Timestamp
	raw := evt.SourceWebMsg.GetEphemeralStartTimestamp()
	if raw > 0 && raw < 1<<36 {
		t := time.Unix(int64(raw), 0)
		if start.IsZero() || t.Before(start) {
			start = t
		}
	}
	deadline := time.Unix(0, 0).UTC()
	if seconds > 0 && !start.IsZero() {
		deadline = start.Add(time.Duration(seconds) * time.Second).UTC()
	}
	m.MCPHideAfter = &deadline
}
