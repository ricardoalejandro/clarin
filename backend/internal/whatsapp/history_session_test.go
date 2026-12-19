package whatsapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestHistoryBatchNeverReusesReleasedLease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var acquired, released int
	deviceID := uuid.New()
	batch := historyBatch{work: ctx, acquire: func(work context.Context) (context.Context, func(), error) {
		if work.Value(deviceLifecycleContextKey{}) != nil || acquired != released {
			t.Fatal("overlapping or inherited device lease")
		}
		acquired++
		return context.WithValue(work, deviceLifecycleContextKey{}, deviceID), func() { released++ }, nil
	}}
	for range historyBatchItems + 1 {
		leased, err := batch.next()
		if err != nil || leased.Value(deviceLifecycleContextKey{}) != deviceID {
			t.Fatalf("missing batch lease: %v", err)
		}
	}
	if acquired < 2 {
		t.Fatal("large conversation did not yield")
	}
	before := acquired
	batch.until = time.Time{}
	if _, err := batch.next(); err != nil || acquired != before+1 {
		t.Fatal("elapsed budget did not renew the lease")
	}
	cancel()
	if _, err := batch.next(); !errors.Is(err, context.Canceled) {
		t.Fatalf("next item survived cancellation: %v", err)
	}
	batch.close()
	if acquired != released {
		t.Fatal("lease leaked or released twice")
	}
}

func TestHistoryBatchStopsWhenSessionChangesAtBoundary(t *testing.T) {
	acquisitions := 0
	batch := historyBatch{work: context.Background(), acquire: func(ctx context.Context) (context.Context, func(), error) {
		acquisitions++
		if acquisitions > 1 {
			return nil, nil, ErrDeviceDisconnected
		}
		return ctx, func() {}, nil
	}}
	if _, err := batch.next(); err != nil {
		t.Fatal(err)
	}
	batch.close()
	if _, err := batch.next(); !errors.Is(err, ErrDeviceDisconnected) {
		t.Fatalf("session changed but processing continued: %v", err)
	}
}

func TestHistoryIdentityWalkStopsInsideSingleChat(t *testing.T) {
	msg := &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{PushName: proto.String("Synthetic")}}
	conv := &waHistorySync.Conversation{ID: proto.String("51900000001@s.whatsapp.net"), Messages: make([]*waHistorySync.HistorySyncMsg, 10000)}
	for i := range conv.Messages {
		conv.Messages[i] = msg
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count := 0
	err := walkPeerHistory(ctx, &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{conv}}, func(domain.WhatsAppPeerObservation) error {
		count++
		if count == 7 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || count != 7 {
		t.Fatalf("emitted %d observations: %v", count, err)
	}
}

func TestGroupHistoryOrderDoesNotMutateProviderMessageSlice(t *testing.T) {
	msg := func(stamp uint64) *waHistorySync.HistorySyncMsg {
		return &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{MessageTimestamp: &stamp}}
	}
	a, b, c := msg(15), msg(1), msg(1)
	provider := []*waHistorySync.HistorySyncMsg{a, b, c}
	ordered := orderedGroupHistory(provider)
	if ordered[0] != b || ordered[1] != c || ordered[2] != a {
		t.Fatal("unstable historical group ordering")
	}
	if provider[0] != a || provider[1] != b || provider[2] != c {
		t.Fatal("provider history mutated")
	}
}

func TestHistoryContinuationCannotReviveOrCompleteAnotherRequest(t *testing.T) {
	instance := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New()}
	generation := &workGeneration{instance: instance}
	active := &onDemandSyncTarget{AccountID: instance.AccountID, DeviceID: instance.ID, ChatID: uuid.New(), RequestID: uuid.New(), generation: generation, Anchor: &types.MessageInfo{ID: "anchor"}}
	pool := &DevicePool{onDemandSyncTargets: map[uuid.UUID]*onDemandSyncTarget{instance.ID: active}}
	ctx := context.WithValue(context.Background(), workGenerationKey{}, generation)
	snapshot := pool.historyTarget(ctx, instance)
	if snapshot == nil || snapshot == active {
		t.Fatal("reservation must be an independent snapshot")
	}
	other := context.WithValue(context.Background(), workGenerationKey{}, &workGeneration{instance: instance})
	if pool.historyTarget(other, instance) != nil {
		t.Fatal("session inherited a previous reservation")
	}
	active.RequestID = uuid.New()
	pool.finishHistoryPage(ctx, snapshot, nil, 42, 0, 0, 0, true)
	if pool.removeHistoryTarget(snapshot) || active.Saved != 0 {
		t.Fatal("stale page modified another request")
	}
	current := pool.historyTarget(ctx, instance)
	if !pool.removeHistoryTarget(current) || pool.removeHistoryTarget(current) {
		t.Fatal("reservation must be removed exactly once")
	}
	pool.finishHistoryPage(ctx, current, nil, 42, 0, 0, 0, true)
	if pool.historyTarget(ctx, instance) != nil {
		t.Fatal("removed reservation recreated by delayed response")
	}
}

func TestHistoryCleanupRequiresCompletePage(t *testing.T) {
	pool, device := workFixture()
	device.ReceiveMessages = true
	ctx, finish, err := pool.startSessionWork(context.Background(), device)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	empty := &events.HistorySync{Data: &waHistorySync.HistorySync{}}
	if !pool.handleHistorySync(ctx, device, empty) {
		t.Fatal("valid empty page did not complete")
	}
	broken := &events.HistorySync{Data: &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{{}}}}
	if pool.handleHistorySync(ctx, device, broken) {
		t.Fatal("incomplete page allowed provider cleanup")
	}
	unbound := &events.HistorySync{Data: &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_ON_DEMAND.Enum()}}
	if pool.handleHistorySync(ctx, device, unbound) {
		t.Fatal("stale on-demand page allowed provider cleanup")
	}
	pool.cancelSessionWork(device)
	if pool.handleHistorySync(ctx, device, empty) {
		t.Fatal("retired generation allowed provider cleanup")
	}
}
