package whatsapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestContactStatusReplyRollout(t *testing.T) {
	p, d, _, _, _ := syntheticStatus(t)
	if (*DevicePool)(nil).ContactStatusRepliesEnabled(d.ID) || p.ContactStatusRepliesEnabled(d.ID) {
		t.Fatal("reply enabled implicitly")
	}
	p.cfg.Env = "production"
	p.cfg.WhatsAppStatusReplyDeviceIDs = "*"
	if p.ContactStatusRepliesEnabled(d.ID) {
		t.Fatal("wildcard outside local testing")
	}
	p.cfg.Env = "development"
	if !p.ContactStatusRepliesEnabled(d.ID) || p.ContactStatusRepliesEnabled(uuid.Nil) {
		t.Fatal("invalid test rollout")
	}
	p.cfg.Env = "production"
	p.cfg.WhatsAppStatusReplyDeviceIDs = "invalid, " + d.ID.String()
	if !p.ContactStatusRepliesEnabled(d.ID) || p.ContactStatusRepliesEnabled(uuid.New()) {
		t.Fatal("invalid line scope")
	}
	p.cfg.WhatsAppStatusSyncEnabled = false
	if p.ContactStatusRepliesEnabled(d.ID) {
		t.Fatal("disabled status session")
	}
}

func TestContactStatusReplyEnvelopeAndQuotePrivacy(t *testing.T) {
	now := time.Now()
	for _, server := range []string{types.HiddenUserServer, types.DefaultUserServer} {
		for _, kind := range []string{"text", "image", "audio", "video"} {
			author := types.NewJID("12345", server)
			item := incomingStatus{
				source:        statusSource{author, "original-stanza"},
				ContactStatus: ContactStatus{Kind: kind, Text: "never-copy", ExpiresAt: now.Add(time.Minute)},
			}
			to, msg, err := privateStatusReply(item, "👏", now)
			if err != nil || to != author || to == types.StatusBroadcastJID || msg.GetExtendedTextMessage().GetText() != "👏" || msg.GetReactionMessage() != nil {
				t.Fatalf("wrong destination or reply type %s/%s", kind, server)
			}
			info := msg.GetExtendedTextMessage().GetContextInfo()
			if info.GetParticipant() != author.String() || info.GetStanzaID() != "original-stanza" || info.GetRemoteJID() != types.StatusBroadcastJID.String() || info.GetQuotedMessage() == nil || strings.Contains(msg.String(), "never-copy") {
				t.Fatal("incorrect status reference")
			}
			// Even a phone echo containing a full status must not become a local quote.
			info.QuotedMessage = &waE2E.Message{Conversation: proto.String("private")}
			if q := extractQuote(msg, "", nil); q.Body != nil || q.MessageID != nil || q.Sender != nil || q.IsFromMe != nil {
				t.Fatal("status copied into CRM")
			}
			info.RemoteJID = nil
			if q := extractQuote(msg, "", nil); q.Body == nil || *q.Body != "private" {
				t.Fatal("ordinary quoted message lost")
			}
		}
	}
}

func TestContactStatusReplyRejectsUnsafeTarget(t *testing.T) {
	now := time.Now()
	item := incomingStatus{source: statusSource{types.NewJID("400", types.HiddenUserServer), "original"}, ContactStatus: ContactStatus{Kind: "image", ExpiresAt: now.Add(time.Hour)}}
	reject := func(candidate incomingStatus, body string, when time.Time) {
		t.Helper()
		to, msg, err := privateStatusReply(candidate, body, when)
		if !errors.Is(err, ErrContactStatusGone) || !to.IsEmpty() || msg != nil {
			t.Fatal("invalid reply generated")
		}
	}
	reject(item, "OK", item.ExpiresAt)
	for _, body := range []string{" ", "a\x00b", strings.Repeat("x", 4097)} {
		reject(item, body, now)
	}
	for _, author := range []types.JID{types.StatusBroadcastJID, types.NewJID("123", types.GroupServer), types.NewJID("username", types.DefaultUserServer), types.EmptyJID} {
		item.source.author = author
		reject(item, "OK", now)
	}
	p, d, _, _, _ := syntheticStatus(t)
	p.cfg.WhatsAppStatusReplyDeviceIDs = d.ID.String()
	if _, err := p.ReplyContactStatus(context.Background(), d.AccountID, d.ID, uuid.New(), uuid.New(), "text"); !errors.Is(err, ErrContactStatusGone) {
		t.Fatal("missing authenticated actor accepted")
	}
	ctx := domain.WithMessageSendContext(context.Background(), domain.MessageSendContext{AccountID: d.AccountID, ChatID: uuid.New()})
	if _, err := p.ReplyContactStatus(ctx, d.AccountID, d.ID, uuid.New(), uuid.New(), "text"); !errors.Is(err, ErrContactStatusGone) {
		t.Fatal("wrong chat accepted")
	}
}
