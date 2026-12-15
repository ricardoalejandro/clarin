package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
)

// Exercise the same OAuth, MCP, recipient lookup and PostgreSQL admission
// used by a scheduled task. Only the file download and provider are simulated.
func TestNoticeOwnerDeliveryHTTP(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-owner-delivery")
	repos := h.server.repos
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE devices SET phone='12025550100' WHERE account_id=$1 AND id=$2`, h.account, h.device)
	owner := domain.MCPNoticeMember{Name: "Titular", Phone: "+12025550103"} // no prior chat
	other := domain.MCPNoticeMember{Name: "Otro", Phone: "+12025550102"}
	settings := func(list ...domain.MCPNoticeMember) repository.MCPClientSettings {
		on := true
		var phones []string
		for _, m := range list {
			phones = append(phones, m.Phone)
		}
		return repository.MCPClientSettings{SendOnly: &on, EventsEnabled: &on, EventsAuthorizedPhones: &phones,
			NoticeMembers: &list, NoticeProactive: &on, NoticeTeam: &on, NoticeDelegated: &on, NoticeConsent: &on}
	}
	client, err := repos.MCP.CreateMessagingClient(ctx, h.account, h.user, "Dot de prueba", "https://chatgpt.com/connector/oauth/task-"+uuid.NewString(),
		&repository.MCPSenderSelection{DeviceID: h.device, EpochID: h.epoch}, settings(owner))
	if err != nil {
		t.Fatal(err)
	}
	noNotices := noticeTestSession(t, ctx, h, client.ID, false)
	token := noticeTestSession(t, ctx, h, client.ID, true)
	var card dotCompatibilityFixture
	for _, f := range h.fixtures {
		if f.MIME == "image/png" {
			card = f
			break
		}
	}
	if http.DetectContentType(card.Data) != "image/png" {
		t.Fatal("missing PNG fixture")
	}

	h.server.ResolveSendPhone = func(c context.Context, p repository.MCPChatActor, phone string, key uuid.UUID) (uuid.UUID, error) {
		if p.Account != h.account || p.Client != client.ID || phone != owner.Phone {
			t.Error("task tried to reach another recipient")
			return uuid.Nil, repository.ErrMCPSendConflict
		}
		if prior, err := repos.MCPRecordedPhoneTarget(c, p, key, phone); err != nil || prior != uuid.Nil {
			return prior, err
		}
		line, err := repos.MCPPhoneLine(c, p)
		if err != nil {
			return uuid.Nil, err
		}
		digits := strings.TrimPrefix(phone, "+")
		return repos.MCPOpenVerifiedPhone(c, p, line, digits+"@s.whatsapp.net", digits)
	}
	var sends []string
	var beforeAdmission func(uuid.UUID)
	uncertain := false
	const summary = "Agenda de hoy, reunión a las nueve."
	h.server.SendChat = func(c context.Context, p repository.MCPChatActor, chat, key uuid.UUID, body string, groups bool, replies ...uuid.UUID) (*repository.MCPSendResult, error) {
		if groups || len(replies) > 0 {
			t.Error("task attempted a group or quote")
		}
		if prior, err := repos.MCPFindSend(c, p, chat, key, body, replies...); err != nil || prior != nil {
			return prior, err
		}
		target, err := repos.MCPResolveSendTarget(c, p, chat, groups)
		if err != nil {
			return nil, err
		}
		if target.DeviceID != h.device || target.JID != strings.TrimPrefix(owner.Phone, "+")+"@s.whatsapp.net" {
			t.Error("task target changed")
		}
		kind := "text"
		if f, ok := domain.MCPChatFileFromContext(c); ok {
			if f.ID != "file-owner-card" || f.Name != card.Name || f.MIME != card.MIME || f.AsDocument || f.DownloadURL == "" {
				t.Error("native attachment metadata changed")
			}
			c = domain.WithMCPChatFile(c, f.WithContent(card.Data))
			kind = "image"
		}
		if beforeAdmission != nil {
			hook := beforeAdmission
			beforeAdmission = nil
			hook(chat)
		}
		op := uuid.New()
		if prior, err := repos.MCPAdmitSend(c, p, target, op, chat, key, body, groups, replies...); err != nil || prior != nil {
			return prior, err
		}
		sends = append(sends, kind)
		if uncertain {
			return repos.MCPFinishSend(c, p, op, nil)
		}
		if kind == "text" && !strings.Contains(body, summary) {
			t.Error("summary missing from delivery")
		}
		msg := uuid.New()
		exec(`INSERT INTO messages(id,account_id,chat_id,device_id,message_id,from_jid,body,is_from_me,timestamp,send_operation_id,sender,status,message_type)
            VALUES($1,$2,$3,$4,$5,'fixture@lid',$6,true,clock_timestamp(),$7,jsonb_build_object('origin','mcp','user_id',$8::text),'sent',$9)`,
			msg, p.Account, chat, h.device, msg.String(), body, op, p.User.String(), kind)
		return repos.MCPFinishSend(c, p, op, &msg)
	}

	const send = "send_owner_whatsapp_message"
	type args = map[string]any
	handler := h.server.routes()
	call := func(name string, params args, out any) {
		t.Helper()
		body, err := json.Marshal(args{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": args{"name": name, "arguments": params}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, mcpPublicBaseURL+"/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var rpc struct {
			Error  *mcpEventRPCError
			Result *struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &rpc) != nil || rpc.Error == nil && rpc.Result == nil {
			t.Fatalf("%s invalid response HTTP %d", name, res.Code)
		}
		if rpc.Error != nil || rpc.Result.IsError {
			if out != nil {
				t.Fatalf("%s unexpected rejection", name)
			}
			return
		}
		if out == nil {
			t.Fatalf("%s unexpectedly allowed", name)
		}
		if bytes.Contains(res.Body.Bytes(), []byte("12025550")) || bytes.Contains(res.Body.Bytes(), []byte("card.example.invalid")) {
			t.Fatal("private routing detail in receipt")
		}
		if len(rpc.Result.Content) != 1 || json.Unmarshal([]byte(rpc.Result.Content[0].Text), out) != nil {
			t.Fatalf("%s invalid result", name)
		}
	}
	var directory noticeTestReceipt
	call(noticeRecipientsTool, args{}, &directory)
	if len(directory.Recipients) != 1 || directory.Recipients[0].ID == "" {
		t.Fatal("missing unique recipient")
	}
	recipient := directory.Recipients[0].ID
	text := args{"recipient_id": recipient, "idempotency_key": uuid.New(), "body": summary}
	file := args{"file_id": "file-owner-card", "file_name": card.Name, "mime_type": card.MIME, "download_url": "https://card.example.invalid/first"}
	image := args{"recipient_id": recipient, "idempotency_key": uuid.New(), "file": file}
	authorized := token
	token = noNotices
	call(send, text, nil)
	token = authorized
	call("send_chat_message", args{"recipient_phone": owner.Phone, "body": summary, "idempotency_key": uuid.New()}, nil)
	var first, second, simultaneous, repeat repository.MCPSendResult
	call(send, text, &first)
	// Both PNG requests pass their initial lookup. The second request
	// finishes between the first one's lookup and its final reservation.
	beforeAdmission = func(uuid.UUID) { call(send, image, &simultaneous) }
	call(send, image, &second)
	if simultaneous.OperationID == uuid.Nil || second.OperationID != simultaneous.OperationID {
		t.Fatal("interleaved file reservations did not converge")
	}
	call(send, text, &repeat)
	if first.State != "sent" || first.OperationID == uuid.Nil || repeat.OperationID != first.OperationID || repeat.State != first.State {
		t.Fatal("text retry lost its receipt")
	}
	file["download_url"] = "https://card.example.invalid/renewed"
	call(send, image, &repeat)
	if second.State != "sent" || second.OperationID == uuid.Nil || second.OperationID == first.OperationID || repeat.OperationID != second.OperationID || repeat.State != second.State {
		t.Fatal("image retry lost its receipt")
	}
	if len(sends) != 2 || sends[0] != "text" || sends[1] != "image" {
		t.Fatal("expected exactly one summary followed by one native card")
	}
	var verified bool
	digest := sha256.Sum256(card.Data)
	err = h.db.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT chat_id)=1
        AND bool_and(owner_recipient_id IS NOT DISTINCT FROM $3 AND notice_id IS NULL AND event_reply_id IS NULL)
        AND bool_or(id=$4 AND substring(request_hash FROM octet_length(request_hash)-31)=$5::bytea)
        AND NOT EXISTS (SELECT FROM mcp_event_outbox WHERE account_id=$1)
        AND NOT EXISTS (SELECT FROM mcp_notices WHERE account_id=$1 AND client_id=$2)
        FROM mcp_direct_sends WHERE account_id=$1 AND client_id=$2`, h.account, client.ID, recipient, second.OperationID, digest[:]).Scan(&verified)
	if err != nil || !verified {
		t.Fatal("owner, file digest or isolated route was not preserved", err)
	}

	// Model a receipt owned by a different administrator. The actor-scoped
	// lookup cannot return it, but the connection must still reject the key.
	const setActor = "UPDATE mcp_direct_sends SET user_id=$1 WHERE account_id=$2 AND client_id=$3 AND id=$4"
	exec(setActor, uuid.New(), h.account, client.ID, first.OperationID)
	call(send, text, nil)
	exec(setActor, h.user, h.account, client.ID, first.OperationID)
	if len(sends) != 2 {
		t.Fatal("changed administrator duplicated an owner delivery")
	}

	text["body"] = "Contenido distinto"
	call(send, text, nil)
	file["file_id"] = "file-other"
	call(send, image, nil)
	if len(sends) != 2 {
		t.Fatal("conflicting intent reached the provider")
	}

	// A timeout after admission conserves the key even when there is no receipt.
	uncertain = true
	text["idempotency_key"] = uuid.New()
	call(send, text, &first)
	call(send, text, &repeat)
	if first.State != "uncertain" || first.OperationID == uuid.Nil || repeat.OperationID != first.OperationID || repeat.State != first.State || len(sends) != 3 {
		t.Fatal("indeterminate dispatch was replayed")
	}
	uncertain = false

	// Simulate a contact opt-out after target validation and before admission.
	const contact = `UPDATE contacts SET do_not_contact=$3 WHERE account_id=$1
        AND id=(SELECT contact_id FROM chats WHERE account_id=$1 AND id=$2)`
	var blockedChat uuid.UUID
	beforeAdmission = func(chat uuid.UUID) {
		blockedChat = chat
		exec(contact, h.account, chat, true)
	}
	text["idempotency_key"] = uuid.New()
	call(send, text, nil)
	if blockedChat == uuid.Nil {
		t.Fatal("opt-out race not exercised")
	}
	exec(contact, h.account, blockedChat, false)

	// Expanding the directory must not convert the owner's task into a team
	// delivery. Replacing the sole recipient must never redirect a saved task.
	for _, list := range [][]domain.MCPNoticeMember{{owner, other}, {other}, {owner}} {
		if err := repos.MCP.ChangeMessagingClient(ctx, h.account, h.user, client.ID, "", "", nil, settings(list...)); err != nil {
			t.Fatal(err)
		}
		token = noticeTestSession(t, ctx, h, client.ID, true)
		text["idempotency_key"] = uuid.New()
		call(send, text, nil)
	}
	if len(sends) != 3 {
		t.Fatal("delivery performed after restriction or re-enrollment")
	}
}
