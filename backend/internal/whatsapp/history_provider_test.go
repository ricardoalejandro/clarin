package whatsapp

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

type historyNameProbe struct {
	store.ContactStore
	calls  int
	cancel context.CancelFunc
}

func (c *historyNameProbe) PutPushName(_ context.Context, _ types.JID, _ string) (bool, string, error) {
	c.calls++
	c.cancel()
	return false, "", nil
}

func TestHistoryProviderCancellationStopsPushNameWrites(t *testing.T) {
	p, d := workFixture()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	work, finish, err := p.startSessionWork(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	probe := &historyNameProbe{cancel: cancel}
	d.Client.Store.Contacts = probe
	guardHistoryContacts(d.Client.Store)
	data := &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_PUSH_NAME.Enum()}
	for range 1000 {
		data.Pushnames = append(data.Pushnames, &waHistorySync.Pushname{ID: proto.String("15550000000@s.whatsapp.net"), Pushname: proto.String("Test")})
	}
	wire, err := proto.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	if _, err = z.Write(wire); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	notif := &waE2E.HistorySyncNotification{InitialHistBootstrapInlinePayload: b.Bytes()}
	if _, err = d.Client.DownloadHistorySync(work, notif, true); err != nil {
		t.Fatal(err)
	}
	if probe.calls != 1 {
		t.Fatalf("made %d writes after cancellation", probe.calls)
	}
	// Non-history updates still reach the real store.
	_, _, _ = d.Client.Store.Contacts.PutPushName(t.Context(), types.EmptyJID, "Live")
	if probe.calls != 2 {
		t.Fatal("live push names disabled")
	}
}

func TestHistoryQueueIgnoresForeignProtocolAndStopsOnRetirement(t *testing.T) {
	p, d := workFixture()
	d.Client.ManualHistorySyncDownload = true
	msg := &events.Message{Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{HistorySyncNotification: &waE2E.HistorySyncNotification{}}}}
	if p.queueHistoryNotification(d, msg) {
		t.Fatal("foreign protocol accepted")
	}
	msg.Info.IsFromMe = true
	release, err := p.beginDeviceChange(t.Context(), d.AccountID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !p.queueHistoryNotification(d, msg) {
		t.Fatal("own notification not handled")
	}
	p.cancelSessionWork(d)
	release()
	timeout := time.After(time.Second)
	for {
		d.work.mu.Lock()
		idle := !d.work.downloading && len(d.work.notifications) == 0
		d.work.mu.Unlock()
		if idle {
			return
		}
		select {
		case <-timeout:
			t.Fatal("worker still live")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestHistoryWaitsForOwnerBeforeFirstImportAndOnReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := workFixture()
		d.Client.ManualHistorySyncDownload = true
		d.work.awaitingBinding = true
		n := &waE2E.HistorySyncNotification{SyncType: waE2E.HistorySyncType_INITIAL_BOOTSTRAP.Enum()}
		msg := &events.Message{Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{HistorySyncNotification: n}}}
		msg.Info.IsFromMe = true
		if !p.queueHistoryNotification(d, msg) || d.work.downloading || len(d.work.notifications) != 1 {
			t.Fatal("bootstrap should stay queued while Connected binds the companion")
		}
		if _, _, err := p.startSessionWork(t.Context(), d); !errors.Is(err, ErrDeviceDisconnected) {
			t.Fatal("accepted work without a bound owner")
		}
		// Keep the consumer at admission, before any SDK or SQL calls.
		release, err := p.beginDeviceChange(t.Context(), d.AccountID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			p.cancelSessionWork(d)
			if release != nil {
				release()
			}
		}()
		if !p.finishSessionBinding(d) {
			t.Fatal("initial owner binding rejected")
		}
		synctest.Wait()
		if !d.work.downloading || len(d.work.notifications) != 0 {
			t.Fatal("bound bootstrap did not reach the worker")
		}

		d.work.endSocket(true)
		// The old consumer is still paused. Only notifications captured
		// on the newly authenticated socket belong to this queue.
		p.enqueueHistoryNotification(d, historyNotification{epoch: 0, notification: n})
		p.queueHistoryNotification(d, msg) // Client is currently offline.
		p.enqueueHistoryNotification(d, historyNotification{epoch: 1, notification: n})
		release()
		release = nil
		synctest.Wait()
		if d.work.downloading || len(d.work.notifications) != 1 || d.work.notifications[0].epoch != 1 {
			t.Fatal("old consumer discarded or consumed the new socket's bootstrap")
		}
		release, err = p.beginDeviceChange(t.Context(), d.AccountID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !p.finishSessionBinding(d) {
			t.Fatal("reconnected owner binding rejected")
		}
		synctest.Wait()
		if !d.work.downloading || len(d.work.notifications) != 0 {
			t.Fatal("bootstrap did not resume after rebinding")
		}
	})
}

func TestLogoutWhileBindingCannotReopenHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := workFixture()
		d.work.endSocket(true)
		for range 32 {
			p.enqueueHistoryNotification(d, historyNotification{epoch: 1})
		}
		done := make(chan struct{})
		go func() {
			p.enqueueHistoryNotification(d, historyNotification{epoch: 1})
			close(done)
		}()
		synctest.Wait()
		p.cancelSessionWork(d)
		<-done
		d.work.endSocket(true) // A late transport event after logout.
		if p.finishSessionBinding(d) || d.work.downloading || len(d.work.notifications) != 0 {
			t.Fatal("late Connected callback reopened a retired session")
		}
	})
}

func TestRejectedAdmissionReplaysHistoryOnlyOnSameSession(t *testing.T) {
	for _, retire := range []bool{true, false} {
		p, d := workFixture()
		started, done := make(chan struct{}), make(chan struct{})
		calls := 0
		go func() {
			defer close(done)
			p.withHistoryWork(t.Context(), d, 0, false, func(work context.Context) {
				calls++
				if calls == 1 {
					close(started)
					<-work.Done()
				}
			})
		}()
		<-started
		release, err := p.beginDeviceChange(t.Context(), d.AccountID, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if retire {
			p.cancelSessionWork(d)
		}
		release()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("history still paused")
		}
		if retire && calls != 1 || !retire && calls != 2 {
			t.Fatalf("retire=%t attempts=%d", retire, calls)
		}
	}
}
