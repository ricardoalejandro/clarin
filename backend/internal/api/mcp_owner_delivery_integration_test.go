package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
)

// Reuse the disposable PostgreSQL account from TestMCPChatMessagingIntegration.
// The owner has no previous chat, incoming event or notice.
func testMCPOwnerFileDelivery(t *testing.T, s *Server, p repository.MCPChatActor, manual mcpManualDevice) {
	ctx := context.Background()
	db := s.repos.DB()
	exec := func(sql string, args ...any) {
		t.Helper()
		result, err := db.Exec(ctx, sql, args...)
		if err != nil || result.RowsAffected() != 1 {
			t.Fatal("owner fixture setup failed", err)
		}
	}
	device, epoch, owner := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO devices(id,account_id,name,status,phone) VALUES($1,$2,'Owner QA','connected','12025550100')`, device, p.Account)
	exec(`INSERT INTO whatsapp_conversation_owners(id,account_id,own_pn) VALUES($1,$2,'12025550100@s.whatsapp.net')`, owner, p.Account)
	exec(`INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint) VALUES($1,$2,$3,$4,'owner-qa-fp')`, epoch, p.Account, device, owner)
	const phone, jid = "+12025550103", "12025550103@s.whatsapp.net"
	on := true
	client, err := s.repos.MCP.CreateMessagingClient(ctx, p.Account, p.User, "Dot owner QA", "https://chatgpt.com/connector/oauth/owner-"+uuid.NewString(),
		&repository.MCPSenderSelection{DeviceID: device, EpochID: epoch}, repository.MCPClientSettings{
			SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhones: &[]string{phone},
			NoticeMembers: &[]domain.MCPNoticeMember{{Phone: phone, Name: "Titular"}}, NoticeProactive: &on, NoticeConsent: &on,
		})
	if err != nil {
		t.Fatal(err)
	}
	p.Client, p.Session = client.ID, uuid.New()
	exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at)
  VALUES($1,$2,$3,'owner-delivery-qa','mcp:send',now()+interval '1 hour')`, p.Session, p.Client, p.User)
	exec(`INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
  SELECT $1,account_id,id,$2,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3`, p.Session, p.User, p.Client)
	exec(`INSERT INTO mcp_notice_grants(session_id,account_id,client_id,user_id,notice_revision)
  SELECT $1,account_id,id,$2,notice_revision FROM mcp_clients WHERE id=$3`, p.Session, p.User, p.Client)
	directory, err := s.repos.NoticeMembers(ctx, p)
	if err != nil || len(directory.Recipients) != 1 {
		t.Fatal("missing owner", err)
	}
	member := directory.Recipients[0].ID

	card := image.NewRGBA(image.Rect(0, 0, 64, 32))
	card.SetRGBA(1, 1, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, card); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	digest := sha256.Sum256(data)
	file := domain.MCPChatFile{ID: "file-owner-card", Name: "tarjeta.png", MIME: "image/png", DownloadURL: "https://files.oaiusercontent.com/fixture"}
	checks, downloads, stored, uploads, sends := 0, 0, 0, 0, 0
	resolve := func(c context.Context, actor repository.MCPChatActor, dest string, key uuid.UUID) (uuid.UUID, error) {
		return s.resolveMCPSendPhoneVia(c, actor, dest, key, func(_ context.Context, d uuid.UUID, phones []string) ([]domain.WhatsAppCheckResult, error) {
			if d != device || len(phones) != 1 || phones[0] != phone {
				t.Fatal("unexpected WhatsApp lookup")
			}
			checks++
			return []domain.WhatsAppCheckResult{{IsOnWhatsApp: true, Phone: phone, JID: jid}}, nil
		})
	}
	prepare := func(c context.Context, actor repository.MCPChatActor, f domain.MCPChatFile, caption string) (context.Context, error) {
		if actor != p || f.DownloadURL != file.DownloadURL || caption != "" {
			t.Fatal("unexpected owner download")
		}
		downloads++
		return s.stageMCPChatFile(c, p.Account, f, caption, service.MCPFileDownload{Data: data, Filename: file.Name, ContentType: file.MIME},
			func(_ context.Context, key string, contents []byte, mime string) (string, error) {
				stored++
				if !strings.HasPrefix(key, p.Account.String()+"/mcp-attachments/") || mime != "image/png" || !bytes.Equal(contents, data) {
					t.Fatal("invalid stored PNG")
				}
				return "", nil
			})
	}
	var beforeUpload, beforeSend func()
	var assetID uuid.UUID
	transport := func(c context.Context, d uuid.UUID, to, body string, q *repository.MCPChatQuote) (*domain.Message, error) {
		f, ok := domain.MCPChatFileFromContext(c)
		op, has := domain.MessageSendContextFrom(c)
		if !ok || !has || d != device || to != jid || q != nil || body != "" || op.AccountID != p.Account || op.OperationID == nil ||
			op.BeforeProviderSend == nil || f.BeforeUpload == nil || f.AssetID == uuid.Nil || f.DownloadURL != "" || f.AsDocument ||
			f.MediaType != "image" || f.DisplayName != file.Name || f.MIME != file.MIME || !bytes.Equal(f.ContentSHA256, digest[:]) {
			t.Fatal("owner payload is not a native private image")
		}
		if beforeUpload != nil {
			beforeUpload()
			beforeUpload = nil
		}
		if err := f.BeforeUpload(c); err != nil {
			return nil, err
		}
		uploads++
		if beforeSend != nil {
			beforeSend()
			beforeSend = nil
		}
		if err := domain.ValidateMessageSendAuthorization(c); err != nil {
			return nil, err
		}
		sends++
		assetID = f.AssetID
		m := &domain.Message{AccountID: p.Account, DeviceID: &d, ChatID: op.ChatID, MessageID: op.OperationID.String(),
			SendOperationID: op.OperationID, Sender: &op.Sender, MediaURL: &f.MediaURL, MediaAssetID: &assetID,
			MessageType: &f.MediaType, Body: &body, IsFromMe: true, Timestamp: time.Now()}
		return m, s.repos.Message.Create(c, m)
	}
	send := func(c context.Context, actor repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if groups || len(replies) != 0 {
			t.Fatal("owner delivery enabled groups or replies")
		}
		return s.sendMCPChatFileVia(c, actor, chat, key, body, groups, manual, nil, transport, prepare, replies...)
	}
	run := func(key uuid.UUID) (*repository.MCPSendResult, error) {
		return s.repos.SendOwnerMessage(domain.WithMCPChatFile(ctx, file), p, member, key, "", resolve, send)
	}
	key := uuid.New()
	first, err := run(key)
	if err != nil || first == nil || first.State != "sent" || first.MessageID == nil {
		t.Fatal("owner image delivery failed", err)
	}
	file.DownloadURL += "?renewed=1"
	retry, err := run(key)
	if err != nil || retry == nil || retry.OperationID != first.OperationID || retry.State != "sent" || checks != 1 || downloads != 1 || stored != 1 || uploads != 1 || sends != 1 {
		t.Fatal("owner retry changed the receipt or repeated external work", err)
	}
	var bound bool
	err = db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM messages m
  JOIN media_assets a ON a.account_id=m.account_id AND a.id=m.media_asset_id
  JOIN storage_objects o ON o.account_id=a.account_id AND o.object_key=a.object_key
  JOIN mcp_direct_sends d ON d.account_id=m.account_id AND d.message_id=m.id
  WHERE m.account_id=$1 AND m.id=$2 AND a.id=$3 AND a.status='active' AND o.source='mcp_file'
   AND m.media_url='/api/media/file/'||a.object_key AND m.message_type='image' AND d.owner_recipient_id=$4
   AND d.event_reply_id IS NULL AND d.notice_id IS NULL AND d.id=$5)`, p.Account, *first.MessageID, assetID, member, first.OperationID).Scan(&bound)
	if err != nil || !bound {
		t.Fatal("owner receipt lost the native PNG or authorization binding", err)
	}

	// Opt out during staging and revoke consent after uploading to WhatsApp.
	// Each change must be caught by the next authorization hook.
	const optOut = `UPDATE contacts SET do_not_contact=$3 WHERE account_id=$1 AND id=(SELECT contact_id FROM chats WHERE account_id=$1 AND id=$2)`
	beforeUpload = func() { exec(optOut, p.Account, first.ChatID, true) }
	if _, err = run(uuid.New()); err == nil || beforeUpload != nil || uploads != 1 || sends != 1 {
		t.Fatal("opt-out did not stop the provider upload", err)
	}
	exec(optOut, p.Account, first.ChatID, false)
	beforeSend = func() {
		exec(`DELETE FROM mcp_notice_grants WHERE account_id=$1 AND session_id=$2`, p.Account, p.Session)
	}
	if _, err = run(uuid.New()); err == nil || beforeSend != nil || uploads != 2 || sends != 1 {
		t.Fatal("revoked consent did not stop the message", err)
	}
}
