package whatsapp

import (
	"context"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	wa "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// An unpaired, offline client cannot reach WhatsApp. Observe its failed
// peer request to detect a change in the upstream retry policy on upgrade.
type retryProbe struct {
	waLog.Logger
	attempts int
}

func (l *retryProbe) Warnf(format string, args ...any) {
	if strings.Contains(format, "Failed to send request for unavailable message") {
		l.attempts++
	}
}
func TestUnavailableMessageRecoveryPolicy(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want int
	}{{"", 1}, {"view_once", 0}, {"sender_drop", 0}} {
		t.Run("unavailable_"+tc.kind, func(t *testing.T) {
			log := &retryProbe{Logger: waLog.Noop}
			c := &whatsmeow.Client{Store: &store.Device{}, Log: log, SynchronousAck: true}
			configureMessagingClient(c)
			if !c.ManualHistorySyncDownload || !c.EnableAutoReconnect || !c.EmitAppStateEventsOnFullSync {
				t.Fatal("changed history or connection policy")
			}
			peer := types.NewJID("000001", types.DefaultUserServer)
			info := &types.MessageInfo{ID: "synthetic-missing", MessageSource: types.MessageSource{Chat: peer, Sender: peer}}
			got := 0
			c.AddEventHandler(func(evt any) {
				if e, ok := evt.(*events.UndecryptableMessage); ok && e.IsUnavailable {
					got++
				}
			})
			node := &wa.Node{Tag: "message", Attrs: wa.Attrs{"from": peer, "id": info.ID}, Content: []wa.Node{{Tag: "unavailable", Attrs: wa.Attrs{"type": tc.kind}}}}
			c.DangerousInternals().DecryptMessages(context.Background(), info, node)
			if got != 1 || log.attempts != tc.want {
				t.Fatalf("unavailable events=%d, requests=%d, want 1/%d", got, log.attempts, tc.want)
			}
		})
	}
}
