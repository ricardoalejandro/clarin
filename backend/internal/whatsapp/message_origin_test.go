package whatsapp

import (
	"encoding/json"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func referralEvent(msg *waE2E.Message) *events.Message {
	peer := types.NewJID("990000111", types.HiddenUserServer)
	return &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: peer, Sender: peer}}, Message: msg}
}

func TestQRMessageOrigin(t *testing.T) {
	ad := &waE2E.ContextInfo_ExternalAdReplyInfo{
		SourceApp: proto.String("Instagram"), SourceType: proto.String("ad"), SourceURL: proto.String("https://fb.me/example"),
		Title: proto.String("Cur\x00so"), Body: proto.String("Inscripciones abiertas"), Thumbnail: []byte("embedded"),
		ThumbnailURL: proto.String("https://track.invalid"), MediaURL: proto.String("https://track.invalid"),
		CtwaClid: proto.String("tracking-id"), GreetingMessageBody: proto.String("automatic"),
	}
	info := &waE2E.ContextInfo{ExternalAdReply: ad}
	m := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Más información"), ContextInfo: info}}
	for _, msg := range []*waE2E.Message{m, {EphemeralMessage: &waE2E.FutureProofMessage{Message: m}},
		{ImageMessage: &waE2E.ImageMessage{ContextInfo: info}},
		{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{ContextInfo: info}},
		{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{ContextInfo: info}}} {
		p, jpeg := eventLinkPreview(referralEvent(msg))
		if p == nil || p.Origin != "ad" || p.Platform != "instagram" || p.URL != ad.GetSourceURL() || p.Title != "Curso" ||
			p.Description != ad.GetBody() || p.ThumbnailURL != nil || string(jpeg) != "embedded" {
			t.Fatal("lost private referral without a URL in the customer's message", p)
		}
		raw, err := json.Marshal(p)
		if err != nil || strings.Contains(string(raw), "track") || strings.Contains(string(raw), "automatic") {
			t.Fatal("persisted provider tracking or automatic greeting")
		}
	}
	if quoteContext(m) != nil {
		t.Fatal("ad confused with quoted message")
	}
	info.StanzaID = proto.String("quote")
	info.QuotedMessage = &waE2E.Message{Conversation: proto.String("Original")}
	if quote := extractQuote(m, "", nil); quote.Body == nil || *quote.Body != "Original" {
		t.Fatal("provider quote replaced by ad content")
	}
	for _, mutate := range []func(*events.Message){
		func(e *events.Message) { e.IsViewOnce = true },
		func(e *events.Message) { e.Info.IsGroup = true },
		func(e *events.Message) { e.Info.IsFromMe = true },
		func(e *events.Message) { e.IsEdit = true },
		func(e *events.Message) { e.Message.ExtendedTextMessage.ContextInfo.IsForwarded = proto.Bool(true) },
		func(e *events.Message) { e.Message.ExtendedTextMessage.ContextInfo.IsSpoiler = proto.Bool(true) },
		func(e *events.Message) {
			e.Message.ExtendedTextMessage.ContextInfo.ExternalAdReply.AdContextPreviewDismissed = proto.Bool(true)
		},
		func(e *events.Message) {
			e.Message = &waE2E.Message{ViewOnceMessage: &waE2E.FutureProofMessage{Message: m}}
		},
		func(e *events.Message) {
			e.Message = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("other"), QuotedMessage: m}}}
		},
	} {
		e := referralEvent(proto.Clone(m).(*waE2E.Message))
		mutate(e)
		if p, jpeg := eventLinkPreview(e); p != nil || jpeg != nil {
			t.Fatal("unexpected attribution on protected, quoted, outbound or forwarded message")
		}
	}
}

func TestQRReferralSourceAndSafeDestinations(t *testing.T) {
	info := &waE2E.ContextInfo{CrossAppSource: waE2E.ContextInfo_CROSS_APP_SOURCE_INSTAGRAM.Enum()}
	if p, _ := referralPreview(info); p == nil || p.Origin != "source" || p.Platform != "instagram" || p.URL != "" {
		t.Fatal("origin alone must not invent an ad or link")
	}
	info.QuotedAd = &waE2E.ContextInfo_AdReplyInfo{AdvertiserName: proto.String("Taller"), Caption: proto.String("Agosto"), JPEGThumbnail: []byte{1}}
	if p, raw := referralPreview(info); p == nil || p.Origin != "ad" || p.Title != "Taller" || p.URL != "" || len(raw) != 1 {
		t.Fatal("missing legacy ad context")
	}
	info.QuotedAd = nil
	info.ExternalAdReply = &waE2E.ContextInfo_ExternalAdReplyInfo{SourceType: proto.String("post"), SourceURL: proto.String("https://www.instagram.com/p/example/")}
	if p, _ := referralPreview(info); p == nil || p.Origin != "post" || p.URL != info.ExternalAdReply.GetSourceURL() {
		t.Fatal("missing organic post")
	}
	for _, target := range []string{"javascript:something", "http://instagram.com/p/a", "https://instagram.com.evil.test/post", "https://user@instagram.com/p/a", "https://www.facebook.com/l.php?u=evil", "https://instagram.com:444/post", "https://instagram.com/%00"} {
		info.ExternalAdReply.SourceURL = &target
		if p, _ := referralPreview(info); p == nil || p.URL != "" || p.Platform != "instagram" {
			t.Fatal("unexpected destination or missing fallback", p)
		}
	}
}

func TestQRInteractiveResponseContent(t *testing.T) {
	reply := &waE2E.Message{ListResponseMessage: &waE2E.ListResponseMessage{Title: proto.String("Opción A")}}
	for _, tc := range []struct {
		m    *waE2E.Message
		want string
	}{
		{&waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{
			Response: &waE2E.ButtonsResponseMessage_SelectedDisplayText{SelectedDisplayText: "Tengo interés"}}}, "Tengo interés"},
		{&waE2E.Message{TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{SelectedDisplayText: proto.String("Sí")}}, "Sí"},
		{reply, "Opción A"},
		{&waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: reply}}, "Opción A"},
		{&waE2E.Message{ViewOnceMessage: &waE2E.FutureProofMessage{Message: reply}}, ""},
		{&waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{Body: &waE2E.InteractiveResponseMessage_Body{Text: proto.String(" Detalles ")}}}, "Detalles"},
		{&waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{SelectedButtonID: proto.String("opaque")}}, "[Respuesta a un botón]"},
		{&waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{}}, "[Respuesta interactiva]"},
		{&waE2E.Message{}, ""},
	} {
		if got := interactiveResponseText(tc.m); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}
