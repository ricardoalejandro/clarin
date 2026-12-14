package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestDotMentionsUseWhatsmeowMetadata(t *testing.T) {
	e := &events.Message{Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("@Amiguito @12025550100")}}}
	e.Info.Chat = types.NewJID("123456", types.GroupServer)
	e.Info.Sender = types.NewJID("987654321", types.HiddenUserServer)
	e.Info.SenderAlt = types.NewJID("12025550101", types.DefaultUserServer)
	if liveGroupMention(e, groupMessageMentions(e.Message)) {
		t.Fatal("literal @ triggered Dot")
	}
	info := &waE2E.ContextInfo{MentionedJID: []string{"12025550100:3@s.whatsapp.net", "987654321@lid"}}
	e.Message.ExtendedTextMessage.ContextInfo = info
	check := func(want bool) {
		t.Helper()
		mentions := groupMessageMentions(e.Message)
		if len(mentions) != 2 || mentions[0].JID != "12025550100@s.whatsapp.net" || mentions[1].JID != "987654321@lid" {
			t.Fatal("lost structured mentions")
		}
		if liveGroupMention(e, mentions) != want {
			t.Fatalf("live mention expected %t", want)
		}
	}
	check(true)
	if groupSenderIdentity(e.Info.MessageSource) != e.Info.SenderAlt {
		t.Fatal("ignored provider phone")
	}
	e.Message = &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("otro nombre"), ContextInfo: info}}}}
	check(true)
	e.IsEdit = true
	check(false)
	e.IsEdit = false
	e.IsViewOnce = true
	check(false)
	e.IsViewOnce = false
	e.Info.IsFromMe = true
	check(false)
	e.Info.IsFromMe = false
	e.UnavailableRequestID = "retry"
	check(false)
	e.UnavailableRequestID = ""
	e.Info.Chat = e.Info.Sender
	check(false)
}
