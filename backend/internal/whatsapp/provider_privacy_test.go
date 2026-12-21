package whatsapp

import (
	"bytes"
	"context"
	"testing"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/storage"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestProviderPrivacyBeforeStorage(t *testing.T) {
	// A real storage pointer with no client makes an unintended attempt to
	// fetch from WhatsApp fail the test even if that error is later ignored.
	pool, instance := &DevicePool{storage: &storage.Storage{}}, &DeviceInstance{}
	ctx := context.Background()
	secret := "secret caption"
	info := &waE2E.ContextInfo{StanzaID: proto.String("private"), MentionedJID: []string{"123@s.whatsapp.net"}}
	for kind, plain := range map[string]*waE2E.Message{
		"image": {ImageMessage: &waE2E.ImageMessage{Caption: &secret, ContextInfo: info, DirectPath: &secret}},
		"video": {VideoMessage: &waE2E.VideoMessage{Caption: &secret, ContextInfo: info, DirectPath: &secret}},
		"audio": {AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true), ContextInfo: info, DirectPath: &secret}},
	} {
		wrap := &waE2E.FutureProofMessage{Message: plain}
		once := &waE2E.Message{ViewOnceMessageV2Extension: wrap}
		inline := proto.Clone(plain).(*waE2E.Message)
		switch kind {
		case "image":
			inline.ImageMessage.ViewOnce = proto.Bool(true)
		case "video":
			inline.VideoMessage.ViewOnce = proto.Bool(true)
		case "audio":
			inline.AudioMessage.ViewOnce = proto.Bool(true)
		}
		for variant, raw := range map[string]*waE2E.Message{
			"v1":              {ViewOnceMessage: wrap},
			"v2":              {ViewOnceMessageV2: wrap},
			"extension":       once,
			"inline":          inline,
			"device":          {DeviceSentMessage: &waE2E.DeviceSentMessage{Message: once}},
			"bot":             {BotForwardedMessage: &waE2E.FutureProofMessage{Message: once}},
			"audio sticker":   {AudioStickerMessage: &waE2E.FutureProofMessage{Message: inline}},
			"spoiler outside": {SpoilerMessage: &waE2E.FutureProofMessage{Message: once}},
			"spoiler inside":  {ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: &waE2E.Message{SpoilerMessage: wrap}}},
		} {
			t.Run(kind+"/"+variant, func(t *testing.T) {
				before := proto.Clone(raw)
				event := (&events.Message{RawMessage: raw}).UnwrapRaw()
				protected := projectPrivateEvent(event)
				if !protected.IsViewOnce || canTriggerIncoming(protected) || !proto.Equal(before, raw) || quoteContext(protected.Message) != nil || len(groupMessageMentions(protected.Message)) != 0 {
					t.Fatal("provider privacy, dispatch or ownership violated")
				}
				if recoverableGroupEventMedia(event) != nil || recoverableGroupMedia(raw) != nil {
					t.Fatal("view-once media recoverable")
				}
				for _, message := range []*waE2E.Message{raw, protected.Message} {
					group, err := pool.extractGroupMessageContent(ctx, instance, message, "1@g.us", "group-id", false)
					if err != nil {
						t.Fatal(err)
					}
					for _, got := range []messageContentResult{group, pool.extractMessageContent(ctx, instance, message, "1@s.whatsapp.net", "live"), pool.extractMessageContent(ctx, nil, message, "1@s.whatsapp.net", "history")} {
						if !got.IsViewOnce || got.MessageType != kind || got.Body != "" || got.MediaMimetype != nil || got.MediaURL != nil || got.MediaAssetID != nil || got.MediaSize != nil {
							t.Errorf("expected only a restricted %s placeholder: %v", kind, got)
						}
					}
				}
				// History sometimes has an already unwrapped payload.
				if e := projectPrivateEvent(&events.Message{Message: plain, RawMessage: raw}); !e.IsViewOnce || quoteContext(e.Message) != nil {
					t.Fatal("unwrapped history leaked")
				}
			})
		}
	}
}

func TestProviderSpoilersAndQuotes(t *testing.T) {
	text := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("https://example.invalid"), MatchedText: proto.String("https://example.invalid"), Title: proto.String("hidden")}}
	wrapped := &waE2E.Message{SpoilerMessage: &waE2E.FutureProofMessage{Message: text}}
	e := projectPrivateEvent((&events.Message{RawMessage: wrapped}).UnwrapRaw())
	if !e.IsSpoiler || e.Message.GetConversation() != spoilerPlaceholder || canTriggerIncoming(e) {
		t.Fatal("spoiler exposed")
	}
	if preview, _ := receivedLinkPreview(wrapped, false); preview != nil {
		t.Fatal("spoiler leaked as link")
	}
	plain := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("sensitive"), ViewOnce: proto.Bool(true)}}
	reply := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("ordinary reply"), ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("source"), QuotedMessage: plain}}}
	for _, original := range []*domain.Message{nil, {IsViewOnce: true, Body: proto.String("older copy")}} {
		q := extractQuote(reply, "", original)
		if q.MessageID == nil || *q.MessageID != "source" || q.Body != nil || inspectEnvelope(reply).protected() {
			t.Fatal("quote contents escaped or ordinary reply suppressed")
		}
	}
	// Cyclic/malformed wrapper input is bounded and fails closed.
	cycle := &waE2E.Message{}
	cycle.EphemeralMessage = &waE2E.FutureProofMessage{Message: cycle}
	if !inspectEnvelope(cycle).protected() {
		t.Fatal("malformed wrapper became public")
	}
}

func TestProviderNewEnvelopeSemantics(t *testing.T) {
	to := []string{"123@s.whatsapp.net"}
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("test"), ContextInfo: &waE2E.ContextInfo{MentionedJID: to}}}
	raw := &waE2E.Message{BotForwardedMessage: &waE2E.FutureProofMessage{Message: msg}}
	evt := (&events.Message{RawMessage: raw}).UnwrapRaw()
	evt.Info.Chat = types.NewJID("123", types.GroupServer)
	var m domain.Message
	applyProviderEventForwarding(&m, evt)
	if m.Forwarding.State != domain.ForwardingForwarded || m.Forwarding.Score != nil || liveGroupMention(evt, groupMessageMentions(evt.Message)) {
		t.Fatal("bot forward classified as original or triggered the assistant")
	}
	msg.ExtendedTextMessage.ContextInfo.ForwardingScore = proto.Uint32(8)
	applyProviderEventForwarding(&m, evt)
	if m.Forwarding.State != domain.ForwardingFrequentlyForwarded {
		t.Fatal("bot forward weakened inherited limit")
	}
	group := &waE2E.Message{GroupMentionedMessage: &waE2E.FutureProofMessage{Message: msg}}
	evt = (&events.Message{RawMessage: group}).UnwrapRaw()
	evt.Info.Chat = types.NewJID("123", types.GroupServer)
	if len(groupMessageMentions(group)) != 1 || liveGroupMention(evt, groupMessageMentions(evt.Message)) {
		t.Fatal("group wrapper lost mention or triggered Dot")
	}
}

func TestProviderRecoveryDropsNestedProtectedQuote(t *testing.T) {
	quote := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("sensitive"), ViewOnce: proto.Bool(true)}}
	contextInfo := &waE2E.ContextInfo{QuotedMessage: quote}
	for _, raw := range []*waE2E.Message{
		{ImageMessage: &waE2E.ImageMessage{DirectPath: proto.String("/path"), ContextInfo: contextInfo}},
		{VideoMessage: &waE2E.VideoMessage{DirectPath: proto.String("/path"), ContextInfo: contextInfo}},
		{AudioMessage: &waE2E.AudioMessage{DirectPath: proto.String("/path"), ContextInfo: contextInfo}},
		{DocumentMessage: &waE2E.DocumentMessage{DirectPath: proto.String("/path"), ContextInfo: contextInfo}},
		{StickerMessage: &waE2E.StickerMessage{DirectPath: proto.String("/path"), ContextInfo: contextInfo}},
	} {
		recovered := recoverableGroupMedia(raw)
		encoded, err := proto.Marshal(recovered)
		if err != nil || !bytes.Contains(encoded, []byte("/path")) || bytes.Contains(encoded, []byte("sensitive")) {
			t.Fatal("recovery either lost download information or retained a quoted secret")
		}
	}
}

func TestProviderPartialUnwrapDoesNotInvokeAutomation(t *testing.T) {
	body := &waE2E.Message{Conversation: proto.String("ordinary text")}
	wrap := &waE2E.FutureProofMessage{Message: body}
	for _, nested := range []*waE2E.Message{
		{BotInvokeMessage: wrap}, {GroupMentionedMessage: wrap}, {BotForwardedMessage: wrap}, {AudioStickerMessage: wrap},
	} {
		// The SDK unwraps DocumentWithCaption after these wrappers, so flags may be unset.
		raw := &waE2E.Message{DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: nested}}
		event := (&events.Message{RawMessage: raw}).UnwrapRaw()
		if canTriggerIncoming(projectPrivateEvent(event)) {
			t.Fatal("partially unwrapped event could trigger automation")
		}
	}
}
