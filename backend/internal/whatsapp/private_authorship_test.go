package whatsapp

import (
	"testing"
	"time"

	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow/proto/waAICommon"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestPrivateAuthorship(t *testing.T) {
	own := privateSession{types.NewJID("12025550101", types.DefaultUserServer), types.NewJID("9001", types.HiddenUserServer)}
	peer := types.NewJID("12025550102", types.DefaultUserServer)
	bot := types.NewJID("777", types.BotServer)
	other := types.NewJID("12025550103", types.DefaultUserServer)
	for _, tc := range []struct {
		name                   string
		sender, target         types.JID
		invoker                string
		forward, sent, contact bool
	}{
		{"customer with identical profile and text", peer, types.EmptyJID, "", false, false, true},
		{"customer invoking a bot", peer, peer, own.pn.String(), false, false, true},
		{"own phone", own.pn, types.EmptyJID, "", false, true, false},
		{"own LID", own.lid, types.EmptyJID, "", false, true, false},
		{"routed agent", bot, peer, own.lid.String(), false, true, false},
		{"foreign bot", bot, peer, other.String(), false, false, false},
		{"unknown bot owner", bot, peer, "", false, false, false},
		{"wrong target", bot, other, own.pn.String(), false, false, false},
		{"forwarded", bot, peer, own.pn.String(), true, false, false},
		{"unrelated sender", other, types.EmptyJID, "", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evt := &events.Message{IsBotForwarded: tc.forward,
				Message: &waE2E.Message{Conversation: proto.String("Seguimiento del curso"), MessageContextInfo: &waE2E.MessageContextInfo{
					BotMetadata: &waAICommon.BotMetadata{InvokerJID: proto.String(tc.invoker)},
				}},
			}
			evt.Info.Chat, evt.Info.Sender = peer, tc.sender
			evt.Info.PushName = "Centro"
			evt.Info.MsgMetaInfo.TargetChat = tc.target
			got := own.project(evt)
			if got.Info.IsFromMe != tc.sent || peerAuthoredMessage(got) != tc.contact {
				t.Fatalf("outgoing=%t peer=%t", got.Info.IsFromMe, peerAuthoredMessage(got))
			}
			if !tc.contact && !tc.sent && got.Info.PushName != "" {
				t.Fatal("unverified author leaked a profile")
			}
			if acceptProfileEvent(peer, &evt.Info) != tc.contact {
				t.Fatal("independent provider name event disagrees with authorship")
			}
			if pn, lid := explicitMessagePeerIdentity(got.Info.MessageSource); pn != peer || !lid.IsEmpty() {
				t.Fatalf("invalid CRM destination %v %v", pn, lid)
			}
			if tc.sent && tc.sender.IsBot() && privateMessageSender(got, "whatsapp_external").Name != "Agente de WhatsApp" {
				t.Fatal("missing agent attribution")
			}
			if evt.Info.IsFromMe || evt.Info.PushName != "Centro" || evt.Info.Sender != tc.sender {
				t.Fatal("provider input changed")
			}
		})
	}
}

func TestPrivateAuthorshipHistoryRequiresBoundSelfAuthor(t *testing.T) {
	own := privateSession{pn: types.NewJID("12025550101", types.DefaultUserServer)}
	peer := types.NewJID("9002", types.HiddenUserServer)
	for _, tc := range []struct {
		name, id, remote, author string
		outgoing                 bool
	}{
		{"matching self author", "m", peer.String(), own.pn.String(), true},
		{"business bot flag alone", "m", peer.String(), "", false},
		{"foreign author", "m", peer.String(), peer.String(), false},
		{"other chat", "m", own.pn.String(), own.pn.String(), false},
		{"other message", "other", peer.String(), own.pn.String(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evt := &events.Message{SourceWebMsg: &waWeb.WebMessageInfo{
				Key: &waCommon.MessageKey{ID: &tc.id, RemoteJID: &tc.remote}, OriginalSelfAuthorUserJIDString: &tc.author,
				Is1PBizBotMessage: proto.Bool(true),
			}}
			evt.Info.ID, evt.Info.Chat, evt.Info.Sender, evt.Info.PushName = "m", peer, peer, "Centro"
			got := own.project(evt)
			if got.Info.IsFromMe != tc.outgoing || peerAuthoredMessage(got) || evt.Info.Sender != peer {
				t.Fatal("incorrect history attribution")
			}
			if tc.outgoing {
				sender := privateMessageSender(got, "history")
				if sender.Origin != "history" || sender.Name == "" || got.Info.Sender != own.pn || inboundPrivateLID(got.Info.MessageSource) != "" {
					t.Fatal("history was reattributed to customer")
				}
			}
		})
	}
}

func TestPrivateAuthorshipPreservesProviderAndGroupEvents(t *testing.T) {
	own := privateSession{pn: types.NewJID("12025550101", types.DefaultUserServer)}
	for _, chat := range []types.JID{types.StatusBroadcastJID, types.NewJID("777", types.GroupServer), types.NewJID("999", types.NewsletterServer), own.pn} {
		evt := &events.Message{}
		evt.Info.Chat, evt.Info.Sender = chat, own.pn
		if own.project(evt) != evt {
			t.Fatalf("changed unrelated chat %v", chat)
		}
	}
	evt := &events.Message{}
	evt.Info.Chat = types.NewJID("12025550102", types.DefaultUserServer)
	evt.Info.IsFromMe = true
	if own.project(evt) != evt || acceptProfileEvent(evt.Info.Chat, &evt.Info) {
		t.Fatal("outgoing message may not rename the peer")
	}
	evt.Info.RecipientAlt = own.pn
	if !own.project(evt).Info.RecipientAlt.IsEmpty() {
		t.Fatal("own recipient alias entered the contact")
	}
	evt.Info.Chat = types.NewJID("9002", types.HiddenUserServer)
	evt.Info.Sender, evt.Info.SenderAlt, evt.Info.IsFromMe = evt.Info.Chat, own.pn, false
	got := own.project(evt)
	if !got.Info.SenderAlt.IsEmpty() || !peerAuthoredMessage(got) || evt.Info.SenderAlt != own.pn {
		t.Fatal("own alternate address is not proof of ownership or of peer identity")
	}
}

func TestAutomaticOriginIsNotProofOfOwnership(t *testing.T) {
	peer := types.NewJID("12025550102", types.DefaultUserServer)
	origin := &waAICommon.BotMessageOrigin{}
	evt := &events.Message{Message: &waE2E.Message{MessageContextInfo: &waE2E.MessageContextInfo{
		BotMetadata: &waAICommon.BotMetadata{BotMessageOriginMetadata: &waAICommon.BotMessageOriginMetadata{
			Origins: []*waAICommon.BotMessageOrigin{nil, origin},
		}},
	}}}
	evt.Info.Chat, evt.Info.Sender, evt.Info.PushName = peer, peer, "Centro"
	if !peerAuthoredMessage(evt) {
		t.Fatal("default or missing enum was treated as evidence")
	}
	origin.Type = waAICommon.BotMessageOrigin_BOT_MESSAGE_ORIGIN_TYPE_AI_INITIATED.Enum()
	got := (privateSession{}).project(evt)
	if peerAuthoredMessage(got) || got.Info.IsFromMe || got.Info.PushName != "" || privateMessageSender(got, "whatsapp_external").WhatsAppAuthor != "unverified" {
		t.Fatal("unconfirmed agent was treated as a human or as our own")
	}
	evt.Info.IsFromMe = true
	if privateMessageSender(evt, "whatsapp_external").WhatsAppAuthor != "agent" {
		t.Fatal("missing verified agent")
	}
	evt.IsBotForwarded = true
	if privateMessageSender(evt, "whatsapp_external").WhatsAppAuthor != "" {
		t.Fatal("forwarded content attributed to the agent")
	}
}

func TestPrivateAgentDeliveryAndReply(t *testing.T) {
	p, d, db, ctx := privateHistoryFixture(t)
	p.hub = ws.NewHub()
	peer := types.NewJID("12025550102", types.DefaultUserServer)
	bot := types.NewJID("777", types.BotServer)
	chat, err := p.repos.Chat.GetOrCreateFromMessage(ctx, d.AccountID, d.ID, peer.String(), "Perfil inicial")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "UPDATE contacts SET custom_name='Nombre elegido' WHERE account_id=$1 AND id=$2", d.AccountID, chat.ContactID); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).UTC()
	agent := &events.Message{Message: &waE2E.Message{
		Conversation: proto.String("Seguimiento"),
		MessageContextInfo: &waE2E.MessageContextInfo{BotMetadata: &waAICommon.BotMetadata{
			InvokerJID: proto.String(d.Client.Store.GetLID().String()),
		}},
	}}
	agent.Info.Chat, agent.Info.Sender, agent.Info.MsgMetaInfo.TargetChat = peer, bot, peer
	agent.Info.ID, agent.Info.PushName, agent.Info.Timestamp = "agent", "Centro", at
	p.handleEvent(ctx, d, agent)
	p.handleEvent(ctx, d, agent)
	check := func(id, status, author, sender, profile string, unread int) {
		t.Helper()
		var gotStatus, gotAuthor, gotSender, custom, name, chatName, push string
		var gotUnread int
		var sent bool
		err := db.QueryRow(ctx, `SELECT m.status,COALESCE(m.sender->>'whatsapp_author',''),m.from_jid,m.is_from_me,
			c.custom_name,c.name,h.name,c.push_name,h.unread_count
			FROM messages m JOIN chats h ON h.id=m.chat_id AND h.account_id=m.account_id
			JOIN contacts c ON c.id=h.contact_id AND c.account_id=h.account_id
			WHERE m.account_id=$1 AND m.chat_id=$2 AND m.message_id=$3`, d.AccountID, chat.ID, id).
			Scan(&gotStatus, &gotAuthor, &gotSender, &sent, &custom, &name, &chatName, &push, &gotUnread)
		if err != nil {
			t.Fatal(err)
		}
		if gotStatus != status || sent != (status == "sent") || gotAuthor != author || gotSender != sender ||
			custom != "Nombre elegido" || name != "Perfil inicial" || chatName != name || push != profile || gotUnread != unread {
			t.Fatalf("%s: %s %t %q %q names=%q/%q/%q profile=%q unread=%d", id, gotStatus, sent, gotAuthor, gotSender, custom, name, chatName, push, gotUnread)
		}
	}
	check("agent", "sent", "agent", bot.String(), "Perfil inicial", 0)
	for i, raw := range []*waE2E.Message{
		{BotForwardedMessage: &waE2E.FutureProofMessage{Message: agent.Message}},
		{BotInvokeMessage: &waE2E.FutureProofMessage{Message: agent.Message}},
	} {
		uncertain := *agent
		uncertain.Info.ID = []string{"forwarded", "invoked"}[i]
		uncertain.RawMessage = raw
		uncertain.Info.Timestamp = at.Add(time.Duration(i+1) * time.Second)
		p.handleEvent(ctx, d, &uncertain)
		check(uncertain.Info.ID, "received", "unverified", bot.String(), "Perfil inicial", i+1)
	}
	reply := &events.Message{Message: &waE2E.Message{Conversation: proto.String("Seguimiento")}}
	reply.Info.Chat, reply.Info.Sender = peer, peer
	reply.Info.ID, reply.Info.PushName, reply.Info.Timestamp = "reply", "Centro", at.Add(39*time.Second)
	p.handleEvent(ctx, d, reply)
	check("reply", "received", "", peer.String(), "Centro", 3)
}
