package whatsapp

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func privateBindingFixture() (*DevicePool, *DeviceInstance) {
	p, d := workFixture()
	d.sessionContainer = newActiveDeviceContainer(p, d.AccountID, d.ID, d.Client.Store)
	d.work.awaitingBinding = true
	return p, d
}

func privateBindingEvent(id string) *events.Message {
	lid := types.NewJID("31415926", types.HiddenUserServer)
	msg := &events.Message{Message: &waE2E.Message{Conversation: proto.String(id)}}
	msg.Info.Chat, msg.Info.Sender, msg.Info.ID = lid, lid, id
	return msg
}

func TestPrivateBindingPreservesOrderThroughConnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := privateBindingFixture()
		first := privateBindingEvent("one")
		if !p.queuePrivateBinding(t.Context(), d, first) {
			t.Fatal("first message bypassed binding")
		}
		first.Message.Conversation = proto.String("changed")
		var got []string
		next := make(chan struct{})
		d.work.privateBinding.deliver = func(ctx context.Context, d *DeviceInstance, msg *events.Message) {
			got = append(got, msg.Message.GetConversation())
			if msg.Info.ID == "one" {
				<-next
			}
		}
		if !p.queuePrivateBinding(t.Context(), d, privateBindingEvent("two")) {
			t.Fatal("second message bypassed binding")
		}
		time.Sleep(time.Minute)
		if len(got) != 0 || !p.finishSessionBinding(d) || !p.finishSessionBinding(d) {
			t.Fatal("wrong admission before Connected")
		}
		synctest.Wait()
		if !slices.Equal(got, []string{"one"}) {
			t.Fatalf("concurrent drain: %v", got)
		}
		started := make(chan struct{})
		go func() {
			close(started)
			if !p.queuePrivateBinding(t.Context(), d, privateBindingEvent("three")) {
				got = append(got, "three")
			}
		}()
		<-started
		close(next)
		synctest.Wait()
		if !slices.Equal(got, []string{"one", "two", "three"}) || d.work.privateBinding != nil {
			t.Fatalf("wrong handoff: %v", got)
		}
		if p.queuePrivateBinding(t.Context(), d, privateBindingEvent("four")) {
			t.Fatal("normal receiver still queued after binding")
		}
	})
}

func TestPrivateBindingCapacityKeepsOldestAndRevalidates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := privateBindingFixture()
		var got []string
		deliver := func(ctx context.Context, d *DeviceInstance, msg *events.Message) {
			_, release, err := p.startSessionWork(ctx, d)
			if err != nil {
				t.Errorf("delivery outside the bound session: %v", err)
				return
			}
			release()
			got = append(got, msg.Info.ID)
		}
		enqueue := func(i int) {
			p.enqueuePrivateBinding(d, 0, privateBindingMessage{t.Context(), privateBindingEvent(strconv.Itoa(i))}, deliver)
		}
		for i := range privateBindingLimit {
			enqueue(i)
		}
		go enqueue(privateBindingLimit)
		synctest.Wait()
		if len(d.work.privateBinding.pending) != privateBindingLimit || len(got) != 0 {
			t.Fatal("unbounded queue or delivery before binding")
		}
		p.finishSessionBinding(d)
		synctest.Wait()
		if len(got) != privateBindingLimit+1 {
			t.Fatalf("unexpected delivery count: %d", len(got))
		}
		for i, id := range got {
			if id != strconv.Itoa(i) {
				t.Fatalf("out of order at %d: %s", i, id)
			}
		}
	})
}

func TestPrivateBindingFullQueueReleasedOnDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := privateBindingFixture()
		enqueue := func() {
			p.enqueuePrivateBinding(d, 0, privateBindingMessage{t.Context(), privateBindingEvent("old")}, func(context.Context, *DeviceInstance, *events.Message) {
				t.Error("message from retired socket reached a new session")
			})
		}
		for range privateBindingLimit {
			enqueue()
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			enqueue()
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("overflow did not wait for binding")
		default:
		}
		d.work.endSocket(true)
		<-done
		if !p.finishSessionBinding(d) || d.work.privateBinding != nil {
			t.Fatal("new session retained previous queue")
		}
	})
}

func TestPrivateBindingFencesReconnectAndLogout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := privateBindingFixture()
		var got []string
		deliver := func(ctx context.Context, d *DeviceInstance, msg *events.Message) {
			got = append(got, msg.Info.ID)
			if msg.Info.ID == "old" {
				<-ctx.Done()
			}
		}
		queue := func(epoch uint64, id string) {
			p.enqueuePrivateBinding(d, epoch, privateBindingMessage{t.Context(), privateBindingEvent(id)}, deliver)
		}
		queue(0, "old")
		queue(0, "pending")
		old := d.work.privateBinding
		p.finishSessionBinding(d)
		synctest.Wait()
		d.work.endSocket(true)
		queue(0, "late")
		p.queuePrivateBinding(t.Context(), d, privateBindingEvent("unauthenticated"))
		queue(1, "new")
		p.finishSessionBinding(d)
		synctest.Wait()
		if !slices.Equal(got, []string{"old", "new"}) {
			t.Fatalf("old callbacks crossed sockets: %v", got)
		}
		stale := context.WithValue(t.Context(), privateBindingKey{}, old)
		if _, _, err := p.startSessionWork(stale, d); !errors.Is(err, ErrDeviceDisconnected) {
			t.Fatalf("stale callback admitted into new generation: %v", err)
		}
		d.work.endSocket(true)
		queue(2, "retired")
		p.cancelSessionWork(d)
		if p.finishSessionBinding(d) || d.work.privateBinding != nil {
			t.Fatal("logout reopened a pending queue")
		}
	})
}

func TestPrivateBindingRequiresSameCompanionAndPrivateLID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, d := privateBindingFixture()
		msg := privateBindingEvent("ignored")
		msg.Info.IsGroup = true
		if p.queuePrivateBinding(t.Context(), d, msg) {
			t.Fatal("group message entered private queue")
		}
		msg.Info.IsGroup = false
		msg.Info.Chat = types.NewJID("51999000112", types.DefaultUserServer)
		if p.queuePrivateBinding(t.Context(), d, msg) {
			t.Fatal("phone message entered private queue")
		}
		p.enqueuePrivateBinding(d, 0, privateBindingMessage{t.Context(), privateBindingEvent("wrong owner")}, func(context.Context, *DeviceInstance, *events.Message) {
			t.Error("delivered message under changed fingerprint")
		})
		d.sessionContainer.identity.Store(&companionSnapshot{fingerprint: "other"})
		p.finishSessionBinding(d)
		synctest.Wait()
	})
}
