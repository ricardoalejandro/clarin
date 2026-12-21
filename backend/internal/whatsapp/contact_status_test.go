package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/pkg/config"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func syntheticStatus(t *testing.T) (*DevicePool, *DeviceInstance, *events.Message, string, map[string]uuid.UUID) {
	t.Helper()
	d := &DeviceInstance{ID: uuid.New(), AccountID: uuid.New(), ReceiveMessages: true, Client: &whatsmeow.Client{Store: deletionTestStore()}}
	p := &DevicePool{cfg: &config.Config{WhatsAppStatusEnabled: true, WhatsAppStatusSyncEnabled: true}, devices: map[uuid.UUID]*DeviceInstance{d.ID: d}}
	e := &events.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: types.StatusBroadcastJID, Sender: types.NewJID("51911111111", types.DefaultUserServer)}, Timestamp: time.Now().Add(-time.Hour), ID: "same-id"},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Hola"), BackgroundArgb: proto.Uint32(0xff008877)}},
	}
	_, session := d.companionIdentity()
	t.Cleanup(d.contactStatuses.clear)
	return p, d, e, session, map[string]uuid.UUID{e.Info.Sender.String(): uuid.New()}
}

func TestContactStatusIsolationAndExpiry(t *testing.T) {
	p, d, e, session, peers := syntheticStatus(t)
	// No CRM, media, status repository or socket is present. These calls must
	// stop before any unrelated persistence or side effects.
	p.handleMessage(context.Background(), d, e)
	p.handleMessage(context.Background(), d, e)
	now := time.Now()
	s := &d.contactStatuses
	visible := s.match(session, peers, uuid.Nil, now)
	if len(visible) != 1 || visible[0].DeviceID != d.ID || visible[0].ChatID != peers[e.Info.Sender.String()] || visible[0].Viewed || visible[0].Background != "#008877" || visible[0].Text != "Hola" {
		t.Fatal("invalid contact projection")
	}
	item := visible[0]
	if len(s.match("replacement", peers, item.ID, now)) != 0 || len(s.match(session, map[string]uuid.UUID{}, item.ID, now)) != 0 || len(s.match(session, peers, item.ID, item.ExpiresAt)) != 0 {
		t.Fatal("wrong chat, session or expiry")
	}
	original := e.Info.Sender
	e.Info.Sender = types.NewJID("7007", types.HiddenUserServer)
	peers[e.Info.Sender.String()] = uuid.New()
	p.handleMessage(context.Background(), d, e)
	if len(s.match(session, peers, uuid.Nil, now)) != 2 {
		t.Fatal("different authors with same provider id collided")
	}
	e.Info.Sender = original
	revoked := *e
	revoked.Message = &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum(), Key: &waCommon.MessageKey{ID: proto.String(e.Info.ID)}}}
	p.handleMessage(context.Background(), d, &revoked)
	p.handleMessage(context.Background(), d, e)
	remaining := s.match(session, peers, uuid.Nil, now)
	if len(remaining) != 1 || remaining[0].ID == item.ID {
		t.Fatal("late history restored a revoked status or removed another author's item")
	}
	p.SetReceiveMessages(d.ID, false)
	p.handleMessage(context.Background(), d, e)
	if len(s.match(session, peers, uuid.Nil, now)) != 0 {
		t.Fatal("line disabled but status still loaded")
	}
}

func TestContactStatusPrivacyAndViewReconciliation(t *testing.T) {
	p, d, e, session, peers := syntheticStatus(t)
	s := &d.contactStatuses
	p.handleMessage(context.Background(), d, e)
	current := func() incomingStatus { return s.match(session, peers, uuid.Nil, time.Now())[0] }
	item := current()
	if _, err := statusReceiptType(nil); err == nil {
		t.Fatal("privacy unavailable must fail closed")
	}
	if _, err := statusReceiptType(&types.PrivacySettings{}); err == nil {
		t.Fatal("privacy unknown must fail closed")
	}
	for privacy, want := range map[types.PrivacySetting]types.ReceiptType{types.PrivacySettingAll: types.ReceiptTypeRead, types.PrivacySettingNone: types.ReceiptTypeReadSelf} {
		typ, err := statusReceiptType(&types.PrivacySettings{ReadReceipts: privacy})
		if err != nil || typ != want {
			t.Fatal("wrong read receipt policy")
		}
	}
	done, err := s.beginView(item)
	if err != nil || done == nil {
		t.Fatal("could not begin receipt")
	}
	if _, err = s.beginView(item); !errors.Is(err, ErrContactStatusBusy) {
		t.Fatal("duplicate simultaneous receipt")
	}
	if done(false) || current().Viewed {
		t.Fatal("provider failure recorded as read")
	}
	done, err = s.beginView(item)
	if err != nil || !done(true) || !current().Viewed {
		t.Fatal("successful receipt did not mark item")
	}
	if again, err := s.beginView(current()); err != nil || again != nil {
		t.Fatal("replayed read receipt")
	}
	e.Info.ID = "other"
	e.Info.Timestamp = e.Info.Timestamp.Add(-time.Minute)
	p.handleMessage(context.Background(), d, e)
	evt := &events.Receipt{MessageSource: types.MessageSource{Chat: types.StatusBroadcastJID, Sender: e.Info.Sender}, Type: types.ReceiptTypeRead, MessageIDs: []string{"other"}}
	p.observeContactStatusReceipt(d, evt)
	if current().Viewed {
		t.Fatal("own status viewer acknowledged a contact status")
	}
	evt.Type = types.ReceiptTypeReadSelf
	evt.BroadcastListOwner = types.NewJID("7777", types.HiddenUserServer)
	p.handleReceipt(context.Background(), d, evt)
	if current().Viewed {
		t.Fatal("wrong author")
	}
	evt.BroadcastListOwner = e.Info.Sender
	p.handleReceipt(context.Background(), d, evt)
	if !current().Viewed {
		t.Fatal("other-device receipt was ignored")
	}
}

func TestContactStatusViewRetiredDuringRead(t *testing.T) {
	p, d, e, session, peers := syntheticStatus(t)
	p.handleMessage(context.Background(), d, e)
	s := &d.contactStatuses
	first := s.match(session, peers, uuid.Nil, time.Now())[0]
	done, err := s.beginView(first)
	if err != nil {
		t.Fatal(err)
	}
	p.cancelSessionWork(d)
	if done(true) || len(s.match(session, peers, uuid.Nil, time.Now())) != 0 {
		t.Fatal("retirement left a pending receipt or contents")
	}
}

func TestContactStatusMediaNeverPrefetchedOrSerialized(t *testing.T) {
	p, d, e, session, peers := syntheticStatus(t)
	s := &d.contactStatuses
	img := &waE2E.ImageMessage{ViewOnce: proto.Bool(true), FileLength: proto.Uint64(16), DirectPath: proto.String("/synthetic"), FileSHA256: make([]byte, 32), FileEncSHA256: bytes.Repeat([]byte{1}, 32), MediaKey: make([]byte, 32), JPEGThumbnail: []byte("no thumbnail"), Caption: proto.String("pie")}
	e.Message = &waE2E.Message{ImageMessage: img}
	p.handleMessage(context.Background(), d, e)
	img.ViewOnce = nil
	e.IsSpoiler = true
	p.handleMessage(context.Background(), d, e)
	e.IsSpoiler = false
	img.FileLength = proto.Uint64(maxContactStatusBytes + 1)
	p.handleMessage(context.Background(), d, e)
	img.FileLength = proto.Uint64(16)
	e.Info.Timestamp = time.Now().Add(-25 * time.Hour)
	p.handleMessage(context.Background(), d, e)
	if len(s.match(session, peers, uuid.Nil, time.Now())) != 0 {
		t.Fatal("protected, expired or oversized media accepted")
	}
	e.Info.Timestamp = time.Now()
	p.handleMessage(context.Background(), d, e)
	got := s.match(session, peers, uuid.Nil, time.Now())
	if len(got) != 1 || got[0].Viewed || got[0].Kind != "image" || got[0].Text != "pie" || len(got[0].file.(*waE2E.ImageMessage).JPEGThumbnail) > 0 {
		t.Fatal("media was dropped or retained more than its descriptor")
	}
	blob, _ := json.Marshal(got[0].ContactStatus)
	for _, bad := range []string{"synthetic", "@s.whatsapp.net", "same-id", "thumbnail"} {
		if bytes.Contains(blob, []byte(bad)) {
			t.Fatal("provider details exposed")
		}
	}
	if contactStatusMIME("image", []byte("<html>unsafe")) != "" || contactStatusMIME("image", []byte{0xff, 0xd8, 0xff}) != "image/jpeg" || contactStatusMIME("audio", []byte("OggS\x00stream")) != "audio/ogg" {
		t.Fatal("unsafe or misclassified media")
	}
}

func TestContactStatusTransportPreservesOtherDownloads(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("normal")) }))
	defer s.Close()
	transport := contactStatusTransport{http.DefaultTransport.(*http.Transport).Clone()}
	defer transport.CloseIdleConnections()
	for _, limited := range []bool{false, true} {
		ctx := context.Background()
		if limited {
			ctx = context.WithValue(ctx, statusWireLimit{}, true)
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", s.URL, nil)
		res, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || string(body) != "normal" {
			t.Fatal("transport altered valid media")
		}
	}
}

func TestContactStatusBoundedHistoryAndLateCallbacks(t *testing.T) {
	p, d, e, session, peers := syntheticStatus(t)
	s := &d.contactStatuses
	now := time.Now()
	for i := 0; i < maxContactStatuses+1; i++ {
		e.Info.ID = uuid.NewString()
		e.Info.Timestamp = now.Add(time.Duration(i-maxContactStatuses) * time.Second)
		p.handleMessage(context.Background(), d, e)
	}
	items := s.match(session, peers, uuid.Nil, now)
	if len(items) != maxContactStatuses || !items[len(items)-1].PostedAt.Equal(now) || !items[0].PostedAt.Equal(now.Add((-maxContactStatuses+1)*time.Second)) {
		t.Fatal("oldest status not evicted")
	}
	// History older than the retained window must not displace newer items.
	e.Info.ID = "late"
	e.Info.Timestamp = now.Add(-23 * time.Hour)
	p.handleMessage(context.Background(), d, e)
	if got := s.match(session, peers, uuid.Nil, now); len(got) != len(items) || got[0].ID != items[0].ID {
		t.Fatal("stale history displaced newer statuses")
	}
}
