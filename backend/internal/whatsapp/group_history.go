package whatsapp

import "go.mau.fi/whatsmeow/types"

// A provider page can contain only duplicates or protocol events and still advance history.
func historyAnchorAdvances(previous, candidate *types.MessageInfo) bool {
	return candidate != nil && candidate.ID != "" && (previous == nil || candidate.Timestamp.Before(previous.Timestamp) ||
		(candidate.Timestamp.Equal(previous.Timestamp) && candidate.ID != previous.ID))
}

// WhatsApp timestamps have second resolution. Continue through a busy second
// without cycling if the phone alternates already-seen page boundaries.
func (t *onDemandSyncTarget) advance(candidate *types.MessageInfo) bool {
	if !historyAnchorAdvances(t.Anchor, candidate) {
		return false
	}
	if t.Anchor == nil || candidate.Timestamp.Before(t.Anchor.Timestamp) {
		t.sameSecond = nil
		return true
	}
	if t.sameSecond == nil {
		t.sameSecond = map[types.MessageID]bool{t.Anchor.ID: true}
	}
	if t.sameSecond[candidate.ID] {
		return false
	}
	t.sameSecond[candidate.ID] = true
	return true
}
