package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestMCPEventOriginalAttachmentsHTTPPreserveBytesAndRevalidateAuthority(t *testing.T) {
	if os.Getenv("MCP_TEST_DATABASE_URL") == "" {
		t.Skip("requires MCP_TEST_DATABASE_URL pointing to disposable PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	h := newDotCompatibilityHarness(t, ctx, "https://qa.example.invalid", "synthetic-original-attachment-http-setup-key")
	h.clientID = uuid.New()
	client, err := h.registerClient(ctx, "https://chatgpt.com/connector/oauth/original-attachment-fixture")
	if err != nil {
		t.Fatal("could not register isolated original-attachment client")
	}
	exec := func(query string, arguments ...any) {
		t.Helper()
		if _, err := h.db.Exec(ctx, query, arguments...); err != nil {
			t.Fatal("could not prepare isolated original-attachment fixture")
		}
	}
	grant := func(clientID uuid.UUID) (uuid.UUID, string) {
		t.Helper()
		session, token := uuid.New(), "clarin_mcp_at_"+uuid.NewString()
		exec(`INSERT INTO mcp_sessions(id,client_id,user_id,session_key_hash,scope,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$1::uuid::text,'mcp:send',NOW()+INTERVAL '1 hour')`, session, clientID, h.user)
		exec(`INSERT INTO mcp_event_session_grants(session_id,account_id,client_id,user_id,events_revision,device_id,epoch_id)
		 SELECT $1::uuid,account_id,id,$2::uuid,events_revision,sender_device_id,sender_epoch_id FROM mcp_clients WHERE id=$3::uuid`, session, h.user, clientID)
		exec(`INSERT INTO mcp_oauth_tokens(token_hash,client_id,session_id,resource,scope,expires_at) VALUES($1,$2,$3,$4,'mcp:send',NOW()+INTERVAL '1 hour')`, hashKey(token), clientID, session, mcpResourceURI)
		return session, token
	}
	session, token := grant(client.ID)
	const subscription = "sub-original-attachment-http"
	exec(`INSERT INTO mcp_event_subscriptions(id,account_id,client_id,user_id,session_id,events_revision,event_name,callback_url,secret_ciphertext,expires_at)
	 VALUES($1,$2,$3,$4,$5,$6,'whatsapp.assistant.message.received','https://receiver.example.invalid/originals','synthetic-unused-ciphertext',NOW()+INTERVAL '1 hour')`, subscription, h.account, client.ID, h.user, session, client.EventsRevision)
	type target struct {
		event, key     string
		message, asset uuid.UUID
		body           []byte
	}
	seed := func(mime, kind string, body []byte, declaredSize int64) target {
		t.Helper()
		item := target{event: "evt_" + uuid.NewString(), key: h.account.String() + "/media/original-http/" + uuid.NewString(), message: uuid.New(), body: body}
		digest := sha256.Sum256(body)
		asset, err := h.server.repos.MediaAsset.Upsert(ctx, repository.MediaAssetUpsert{AccountID: h.account, ContentHash: hex.EncodeToString(digest[:]), ObjectKey: item.key, MediaType: kind, ContentType: mime, Filename: "synthetic-original", SizeBytes: declaredSize})
		if err != nil {
			t.Fatal("could not prepare isolated original asset")
		}
		item.asset = asset.ID
		exec(`INSERT INTO messages(id,account_id,device_id,chat_id,message_id,from_jid,body,message_type,status,timestamp,media_asset_id,media_mimetype,media_filename,media_size)
		 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$1::uuid::text,'12025550101@s.whatsapp.net','synthetic original',$5::text,'received',NOW(),$6::uuid,$7::text,'synthetic-original',$8::bigint)`, item.message, h.account, h.device, h.chat, kind, item.asset, mime, declaredSize)
		exec(`INSERT INTO mcp_event_outbox(event_id,account_id,subscription_id,message_id,grant_session_id,events_revision,source_fingerprint,status)
		 VALUES($1,$2,$3,$4,$5,$6,$7,'delivered')`, item.event, h.account, subscription, item.message, session, client.EventsRevision, h.epoch.String())
		return item
	}
	var current target
	reads := 0
	var afterRead func()
	h.server.ReadEventFile = func(readContext context.Context, key string, maximum int64) ([]byte, error) {
		reads++
		if key != current.key || maximum != mcpEventMaxAttachmentBytes || readContext.Err() != nil {
			t.Error("original reader received a different key, limit or canceled context")
		}
		if afterRead != nil {
			afterRead()
		}
		return append([]byte(nil), current.body...), nil
	}
	type reply struct {
		ID     int               `json:"id"`
		Error  *mcpEventRPCError `json:"error"`
		Result struct {
			StructuredContent struct {
				MIME string `json:"mime_type"`
				Size int64  `json:"size_bytes"`
			} `json:"structuredContent"`
			Content []struct {
				Type     string `json:"type"`
				MIME     string `json:"mimeType"`
				Data     string `json:"data"`
				Resource struct {
					URI  string `json:"uri"`
					MIME string `json:"mimeType"`
					Blob string `json:"blob"`
				} `json:"resource"`
			} `json:"content"`
			Contents []struct {
				URI  string `json:"uri"`
				MIME string `json:"mimeType"`
				Blob string `json:"blob"`
			} `json:"contents"`
		} `json:"result"`
	}
	call := func(access, method string, parameters any) reply {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 17, "method": method, "params": parameters})
		request := httptest.NewRequest(http.MethodPost, mcpPublicBaseURL+"/mcp", bytes.NewReader(body)).WithContext(ctx)
		request.Header.Set("Authorization", "Bearer "+access)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("MCP-Protocol-Version", "2025-06-18")
		response := httptest.NewRecorder()
		h.server.routes().ServeHTTP(response, request)
		var parsed reply
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &parsed) != nil || parsed.ID != 17 {
			t.Fatal("original attachment HTTP protocol failed")
		}
		return parsed
	}
	attachment := func(access string) reply {
		return call(access, "tools/call", map[string]any{"name": "get_assistant_event_attachment", "arguments": map[string]string{"event_id": current.event, "attachment_id": current.asset.String()}})
	}
	t.Run("audit distinguishes message attachment and resource without content", func(t *testing.T) {
		audio := []byte("OggS\x00synthetic-audit-audio")
		current, reads = seed("audio/ogg; codecs=opus", "audio", audio, int64(len(audio))), 0
		checkAudit := func(tool string, total int) {
			t.Helper()
			var ok bool
			err := h.db.QueryRow(ctx, `SELECT count(*)=$5 AND count(*) FILTER (WHERE tool_name=$4)=1
				AND bool_and(metadata=jsonb_build_object('user_id',$6::uuid))
				FROM mcp_audit_events WHERE account_ids=ARRAY[$1::text] AND client_id=$2 AND session_id=$3
				AND event_type='event_content_read'`, h.account.String(), client.ID, session, tool, total, h.user).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("missing, duplicate or unsafe read audit for %s", tool)
			}
		}
		message := call(token, "tools/call", map[string]any{"name": "get_assistant_event_message", "arguments": map[string]string{"event_id": current.event}})
		if message.Error != nil || reads != 0 {
			t.Fatal("message lookup failed or read the attachment")
		}
		checkAudit("get_assistant_event_message", 1)
		response := attachment(token)
		if response.Error != nil || reads != 1 || len(response.Result.Content) != 2 {
			t.Fatal("attachment lookup failed")
		}
		native := response.Result.Content[1]
		if native.Type != "audio" || native.MIME != "audio/ogg" || native.Data != base64.StdEncoding.EncodeToString(audio) {
			t.Fatal("the Opus note did not reach the native audio block intact")
		}
		checkAudit("get_assistant_event_attachment", 2)
		uri := mcpEventAttachmentURI(current.event, current.asset)
		if response := call(token, "resources/read", map[string]string{"uri": uri}); response.Error != nil || reads != 2 {
			t.Fatal("resource lookup failed")
		}
		checkAudit("resources/read", 3)
		denied := call(token, "tools/call", map[string]any{"name": "get_assistant_event_attachment", "arguments": map[string]string{"event_id": current.event, "attachment_id": uuid.NewString()}})
		if denied.Error == nil || reads != 2 {
			t.Fatal("unrelated attachment reached storage")
		}
		checkAudit("get_assistant_event_attachment", 3)
	})
	fixtures := dotCompatibilityFixtures(t)
	for _, example := range []struct {
		name, mime, kind string
		data             []byte
		native           bool
	}{
		{"png", "image/png", "image", fixtures[1].Data, true},
		{"pdf", "application/pdf", "document", dotCompatibilityPDF(), false},
		{"docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document", dotCompatibilityDOCX(), false},
		// These transport fixtures prove byte preservation, not audio/video interpretation.
		{"ogg", "audio/ogg", "audio", []byte("OggS\x00synthetic-original-audio"), true},
		{"mp4", "video/mp4", "video", []byte("\x00\x00\x00\x18ftypmp42synthetic-original-video"), false},
	} {
		t.Run(example.name, func(t *testing.T) {
			current, reads = seed(example.mime, example.kind, example.data, int64(len(example.data))), 0
			response := attachment(token)
			if response.Error != nil || reads != 1 || len(response.Result.Content) == 0 {
				t.Fatal("authorized original did not reach the HTTP result exactly once")
			}
			resource := response.Result.Content[0]
			original, err := base64.StdEncoding.Strict().DecodeString(resource.Resource.Blob)
			if err != nil || resource.Type != "resource" || resource.Resource.URI != mcpEventAttachmentURI(current.event, current.asset) || resource.Resource.MIME != example.mime || !bytes.Equal(original, example.data) || sha256.Sum256(original) != sha256.Sum256(example.data) {
				t.Fatal("HTTP embedding changed original bytes, resource identity or MIME")
			}
			if response.Result.StructuredContent.MIME != example.mime || response.Result.StructuredContent.Size != int64(len(example.data)) {
				t.Fatal("attachment structured metadata changed")
			}
			if example.native && (len(response.Result.Content) != 2 || response.Result.Content[1].Data != resource.Resource.Blob) {
				t.Fatal("native block did not preserve the original encoding")
			}
			legacy := call(token, "resources/read", map[string]string{"uri": resource.Resource.URI})
			if legacy.Error != nil || len(legacy.Result.Contents) != 1 || legacy.Result.Contents[0].Blob != resource.Resource.Blob || reads != 2 {
				t.Fatal("authenticated resources/read stopped returning the same original")
			}
		})
	}
	t.Run("another authorized connection cannot read original bytes", func(t *testing.T) {
		other := &dotCompatibilityHarness{db: h.db, server: h.server, account: h.account, user: h.user, device: h.device, epoch: h.epoch, clientID: uuid.New()}
		client, err := other.registerClient(ctx, "https://chatgpt.com/connector/oauth/other-original-fixture")
		if err != nil {
			t.Fatal("could not prepare a separately authorized connection")
		}
		_, otherToken := grant(client.ID)
		reads = 0
		if response := attachment(otherToken); response.Error == nil || len(response.Result.Content) != 0 || reads != 0 {
			t.Fatal("another connection read original bytes")
		}
	})
	t.Run("revocation during storage read removes all bytes", func(t *testing.T) {
		current, reads = seed("application/pdf", "document", []byte("%PDF-revoked-original"), 21), 0
		afterRead = func() {
			exec(`UPDATE messages SET is_revoked=true WHERE account_id=$1 AND id=$2`, h.account, current.message)
		}
		defer func() { afterRead = nil }()
		if response := attachment(token); response.Error == nil || len(response.Result.Content) != 0 || reads != 1 {
			t.Fatal("revoked original escaped after-read authority revalidation")
		}
	})
	t.Run("declared oversize is denied before storage", func(t *testing.T) {
		current, reads = seed("application/pdf", "document", []byte("oversize-metadata"), mcpEventMaxAttachmentBytes+1), 0
		if response := attachment(token); response.Error == nil || reads != 0 {
			t.Fatal("oversized original reached storage")
		}
	})
	t.Run("size mismatch returns no bytes", func(t *testing.T) {
		current, reads = seed("application/pdf", "document", []byte("wrong-length"), 100), 0
		if response := attachment(token); response.Error == nil || len(response.Result.Content) != 0 || reads != 1 {
			t.Fatal("mismatched original bytes reached the client")
		}
	})
	t.Run("connection slot spans the original tool", func(t *testing.T) {
		p := &MCPPrincipal{AccountID: h.account, ClientID: client.ID, SessionID: session}
		release, err := acquireMCPEventReadSlot(ctx, p)
		if err != nil {
			t.Fatal("could not reserve original-attachment slot")
		}
		defer release()
		reads = 0
		if response := attachment(token); response.Error == nil || response.Error.Code != -32005 || reads != 0 {
			t.Fatal("HTTP original tool bypassed the connection read slot")
		}
	})
}

func TestMCPEventOriginalAttachmentResultBoundsAndMIMESafety(t *testing.T) {
	asset := &repository.MCPEventAttachment{ID: uuid.New(), MIMEType: "audio/ogg", Filename: "original.ogg", SizeBytes: 8, Availability: "available"}
	result, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, []byte("notaudio"))
	if rpcErr != nil {
		t.Fatal("original audio bytes should remain retrievable without a native audio claim")
	}
	content := result.(map[string]any)["content"].([]any)
	if len(content) != 2 || content[0].(map[string]any)["type"] != "resource" || content[1].(map[string]any)["type"] != "text" {
		t.Fatal("false native audio MIME was accepted")
	}
	asset.MIMEType = "image/png"
	if _, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, []byte("notimage")); rpcErr == nil {
		t.Fatal("false native image MIME was accepted")
	}
	asset.MIMEType = "application/pdf"
	for _, size := range []int64{-1, mcpEventMaxAttachmentBytes + 1, 9} {
		asset.SizeBytes = size
		if _, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, []byte("original")); rpcErr == nil {
			t.Fatal("invalid original size escaped encoding bounds")
		}
	}
	asset.SizeBytes = 0
	if _, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, make([]byte, mcpEventMaxAttachmentBytes+1)); rpcErr == nil {
		t.Fatal("actual oversized bytes escaped encoding bounds")
	}
	if _, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, nil); rpcErr == nil {
		t.Fatal("empty original was embedded")
	}
	large := make([]byte, mcpEventMaxInlineBytes+1)
	copy(large, []byte("\x89PNG\r\n\x1a\n"))
	asset.MIMEType = "image/png"
	largeResult, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, large)
	if rpcErr != nil || len(largeResult.(map[string]any)["content"].([]any)) != 1 {
		t.Fatal("original above native limit acquired a native block")
	}
	// Untrusted filenames and bytes remain data. Nothing is converted or inferred.
	asset.MIMEType = "application/pdf"
	asset.Filename = strings.Repeat("é", 300) + ".pdf"
	asset.SizeBytes = 8
	if _, rpcErr := mcpEventOriginalAttachmentResult("evt_original", asset, []byte("original")); rpcErr != nil {
		t.Fatal("bounded metadata rejected valid original bytes")
	}
}
