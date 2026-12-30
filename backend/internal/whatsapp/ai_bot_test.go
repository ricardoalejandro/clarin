package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestAIBotOnlyNewPrivatePeerText(t *testing.T) {
	peer := types.NewJID("51900000000", types.DefaultUserServer)
	msg := events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: peer, Sender: peer}}, Message: &waE2E.Message{Conversation: proto.String("Hola")}}
	if !liveAIText(&msg) {
		t.Fatal("live private text ignored")
	}
	for _, mutate := range []func(*events.Message){
		func(m *events.Message) { m.Info.IsGroup = true }, func(m *events.Message) { m.Info.IsFromMe = true },
		func(m *events.Message) { m.IsBotInvoke = true }, func(m *events.Message) { m.IsBotForwarded = true },
		func(m *events.Message) { m.Info.Chat = types.StatusBroadcastJID }, func(m *events.Message) { m.IsViewOnce = true },
		func(m *events.Message) { m.IsEphemeral = true }, func(m *events.Message) { m.IsEdit = true },
		func(m *events.Message) { m.SourceWebMsg = &waWeb.WebMessageInfo{} }, func(m *events.Message) { m.UnavailableRequestID = "repair" },
		func(m *events.Message) {
			m.Message = &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Hola")}}
		},
		func(m *events.Message) { m.Info.Sender = types.NewJID("51900000001", types.DefaultUserServer) },
	} {
		copy := msg
		mutate(&copy)
		if liveAIText(&copy) {
			t.Fatal("non-live, indirect or protected event passed")
		}
	}
}
