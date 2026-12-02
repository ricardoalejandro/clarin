package whatsapp

import (
	"errors"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"testing"
)

func TestMCPDeliveryUsesApprovedRecipientForEveryProviderAttempt(t *testing.T) {
	pn := types.NewJID("12", types.DefaultUserServer)
	lid := types.NewJID("88", types.HiddenUserServer)
	other := types.NewJID("99", types.HiddenUserServer)
	otherPN := types.NewJID("45", types.DefaultUserServer)
	g := types.NewJID("333", types.GroupServer)
	for _, tc := range []struct {
		name           string
		approved, want types.JID
		facts          mcpPeerFacts
		after          *mcpPeerFacts
		lookup         bool
		sendErr        error
	}{
		{"matching-scoped-and-container", pn, lid, mcpPeerFacts{pn, lid, lid, pn}, nil, false, nil},
		{"container-maps-to-foreign-peer", pn, types.EmptyJID, mcpPeerFacts{pn, lid, other, pn}, nil, false, nil},
		{"missing-evidence-with-container-entry", pn, types.EmptyJID, mcpPeerFacts{CachedLID: other}, nil, false, nil},
		{"own-device-resolves-PN", pn, lid, mcpPeerFacts{}, nil, true, nil},
		{"changed-during-final-boundary", pn, types.EmptyJID, mcpPeerFacts{pn, lid, lid, pn}, &mcpPeerFacts{pn, other, other, pn}, false, nil},
		{"direct-lid-with-no-PN-hint", lid, lid, mcpPeerFacts{}, nil, false, nil},
		{"direct-lid-with-safe-reverse", lid, lid, mcpPeerFacts{pn, lid, lid, pn}, nil, false, nil},
		{"direct-lid-with-unverified-reverse", lid, types.EmptyJID, mcpPeerFacts{CachedPN: otherPN}, nil, false, nil},
		{"direct-lid-reverse-mismatch", lid, types.EmptyJID, mcpPeerFacts{pn, lid, lid, otherPN}, nil, false, nil},
		{"group-remains-exact", g, g, mcpPeerFacts{pn, lid, other, otherPN}, nil, false, nil},
		{"provider-rejects-no-second-delivery", pn, lid, mcpPeerFacts{pn, lid, lid, pn}, nil, false, errors.New("server returned error 463")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			facts := tc.facts
			_, logical, e := deliverMCPChatOnce(tc.approved, func(allow bool) (types.JID, error) {
				if allow && tc.lookup {
					facts = mcpPeerFacts{PN: pn, LID: lid, CachedLID: lid, CachedPN: pn}
				}
				if !allow && tc.after != nil {
					facts = *tc.after
				}
				return mcpPeerTarget(tc.approved, facts)
			}, func(to types.JID) error { return nil }, func(to types.JID) (whatsmeow.SendResponse, error) {
				attempts++
				if to != tc.want {
					t.Fatal("wrong wire destination")
				}
				return whatsmeow.SendResponse{}, tc.sendErr
			})
			if tc.want.IsEmpty() {
				if e == nil || attempts != 0 {
					t.Fatal("unproven destination reached provider")
				}
			} else if attempts != 1 || logical != tc.approved || !errors.Is(e, tc.sendErr) {
				t.Fatalf("attempts=%d error=%v", attempts, e)
			}
		})
	}
}
