package whatsapp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func manualHistoryFixture(t *testing.T) (*DevicePool, *DeviceInstance, context.Context, *onDemandSyncTarget) {
	t.Helper()
	p, device := workFixture()
	p.onDemandSyncTargets = make(map[uuid.UUID]*onDemandSyncTarget)
	device.ReceiveMessages = true
	ctx, finish, err := p.startSessionWork(context.Background(), device)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { finish(); p.cancelSessionWork(device) })
	// The fake device owns the lease. No database, remote download or socket.
	ctx = context.WithValue(ctx, deviceLifecycleContextKey{}, device.ID)
	_, err = p.reserveHistoryTarget(ctx, device, uuid.New(), uuid.New(), "15550000000@s.whatsapp.net")
	if err != nil {
		t.Fatal(err)
	}
	current := p.onDemandSyncTargets[device.ID]
	current.Anchor = &types.MessageInfo{ID: "first", Timestamp: time.Now()}
	p.waitForHistoryPage(current, "provider-request")
	return p, device, ctx, p.historyTarget(ctx, device)
}

func TestHistoryPageBoundaryRequiresExplicitEvidence(t *testing.T) {
	finished := &waHistorySync.Conversation{EndOfHistoryTransferType: waHistorySync.Conversation_COMPLETE_AND_NO_MORE_MESSAGE_REMAIN_ON_PRIMARY.Enum()}
	more := &waHistorySync.Conversation{EndOfHistoryTransferType: waHistorySync.Conversation_COMPLETE_ON_DEMAND_SYNC_BUT_MORE_MSG_REMAIN_ON_PRIMARY.Enum()}
	blocked := &waHistorySync.Conversation{EndOfHistoryTransferType: waHistorySync.Conversation_COMPLETE_ON_DEMAND_SYNC_WITH_MORE_MSG_ON_PRIMARY_BUT_NO_ACCESS.Enum()}
	for _, test := range []struct {
		page           []*waHistorySync.Conversation
		done, noAccess bool
	}{
		{nil, false, false},
		{[]*waHistorySync.Conversation{{}}, false, false},
		{[]*waHistorySync.Conversation{finished, more}, false, false},
		{[]*waHistorySync.Conversation{finished}, true, false},
		{[]*waHistorySync.Conversation{more, blocked}, true, true},
	} {
		if done, denied := historyPageBoundary(test.page); done != test.done || denied != test.noAccess {
			t.Fatal("incorrect transfer boundary", done, denied)
		}
	}
}

func TestHistoryPhoneSilenceReleasesDeviceWithoutRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, device, ctx, old := manualHistoryFixture(t)
		time.Sleep(HistoryPageTimeout - time.Millisecond)
		if _, err := p.reserveHistoryTarget(ctx, device, uuid.New(), uuid.New(), "other"); !errors.Is(err, ErrHistorySyncInProgress) {
			t.Fatalf("allowed overlap: %v", err)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if p.historyTarget(ctx, device) != nil {
			t.Fatal("expired reservation retained")
		}
		next, err := p.reserveHistoryTarget(ctx, device, uuid.New(), uuid.New(), "other")
		if err != nil || old.matches(next) || p.removeHistoryTarget(old) || !p.removeHistoryTarget(next) {
			t.Fatal("a late timeout affected the replacement")
		}
		device.ReceiveMessages = false
		if _, err = p.reserveHistoryTarget(ctx, device, uuid.New(), uuid.New(), "other"); !errors.Is(err, ErrHistorySyncReceiveDisabled) {
			t.Fatal("disabled reception accepted")
		}
	})
}

func TestHistoryNotificationMatchesPendingPage(t *testing.T) {
	p, device, ctx, target := manualHistoryFixture(t)
	notice := &waE2E.HistorySyncNotification{SyncType: waE2E.HistorySyncType_ON_DEMAND.Enum(), OriginalMessageID: proto.String("late")}
	page := &events.HistorySync{Notification: notice, Data: &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_ON_DEMAND.Enum()}}
	if p.handleHistorySync(ctx, device, page) || !target.matches(p.historyTarget(ctx, device)) {
		t.Fatal("foreign reference consumed the active request")
	}
	notice.OriginalMessageID = proto.String("provider-request")
	if !target.accepts(notice) || !target.accepts(&waE2E.HistorySyncNotification{}) {
		t.Fatal("matching or optional reference rejected")
	}
	if !p.handleHistorySync(ctx, device, page) || p.historyTarget(ctx, device) != nil || p.handleHistorySync(ctx, device, page) {
		t.Fatal("valid empty response should finish exactly once")
	}
}

func TestHistoryPartialCommitAndContinuation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, device, ctx, target := manualHistoryFixture(t)
		if !p.claimHistoryPage(target) || p.claimHistoryPage(target) {
			t.Fatal("a page must have exactly one writer")
		}
		time.Sleep(HistoryPageTimeout)
		if p.removeHistoryTarget(target) {
			t.Fatal("interruption erased in-flight accounting")
		}
		older := &types.MessageInfo{ID: "older", Timestamp: target.Anchor.Timestamp.Add(-time.Second)}
		p.finishHistoryPage(ctx, target, older, 2, 3, 1, 0, true)
		next := p.onDemandSyncTargets[device.ID]
		if next.Saved != 2 || next.Hydrated != 1 || next.waiting || p.removeHistoryTarget(target) {
			t.Fatal("stale page overtook continuation")
		}
		p.waitForHistoryPage(next, "next")
		if !p.claimHistoryPage(p.historyTarget(ctx, device)) {
			t.Fatal("next page not accepted")
		}
		p.finishHistoryPage(ctx, next, nil, 1, 0, 0, 2, false)
		event := next.event(true, errHistoryInterrupted.Error())
		if event["messages_saved"] != 3 || event["quotes_hydrated"] != 1 || event["messages_repaired"] != 2 ||
			event["request_id"] != target.RequestID.String() || event["error"] == nil || p.historyTarget(ctx, device) != nil {
			t.Fatal("partial failure lost committed counts or did not release the device")
		}
	})
}

func TestHistoryCrossesTimestampTieWithoutLooping(t *testing.T) {
	stamp := time.Now()
	a := &types.MessageInfo{ID: "a", Timestamp: stamp}
	b := &types.MessageInfo{ID: "b", Timestamp: stamp}
	target := onDemandSyncTarget{Anchor: a}
	if !target.advance(b) {
		t.Fatal("another message in the same second stopped recovery")
	}
	target.Anchor = b
	if target.advance(a) || target.advance(b) {
		t.Fatal("repeated cursor did not stop recovery")
	}
	if !target.advance(&types.MessageInfo{ID: "c", Timestamp: stamp.Add(-time.Second)}) || target.sameSecond != nil {
		t.Fatal("stale tie state followed a strictly older page")
	}
}
