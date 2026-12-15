package mcp

import (
	"github.com/google/uuid"
	"maps"
	"strings"
	"testing"
)

func TestOwnerDeliveryContract(t *testing.T) {
	base := map[string]any{"recipient_id": uuid.NewString(), "idempotency_key": uuid.NewString()}
	file := map[string]any{"file_id": "card", "file_name": "agenda.png", "mime_type": "image/png", "download_url": "https://files.example.invalid/card"}
	parse := func(input map[string]any) (noticeArgs, error) {
		raw := maps.Clone(base)
		maps.Copy(raw, input)
		return parseNoticeTool(ownerMessageTool, raw)
	}
	if _, e := parse(map[string]any{"body": strings.Repeat("á", 4096)}); e != nil {
		t.Fatal(e)
	}
	for _, doc := range []bool{false, true} {
		v, e := parse(map[string]any{"file": file, "as_document": doc, "body": strings.Repeat("á", 1024)})
		if e != nil || v.file == nil || v.file.ID != "card" || v.file.AsDocument != doc {
			t.Fatal("native file lost")
		}
	}
	for _, k := range []string{"team", "purpose", "event_id", "notice_id", "chat_id", "recipient_phone", "reply_to_message_id", "send_at", "account_id", "session_id", "phone", "owner_approved"} {
		if _, err := parse(map[string]any{"body": "Agenda", k: uuid.NewString()}); err == nil {
			t.Errorf("allowed selector %s", k)
		}
	}
	for i, v := range []map[string]any{
		{}, {"body": " "}, {"body": "texto\x00"}, {"recipient_id": uuid.Nil.String(), "body": "Agenda"},
		{"body": strings.Repeat("a", 4097)}, {"file": file, "body": strings.Repeat("a", 1025)},
		{"body": "Agenda", "as_document": true}, {"file": file, "as_document": "true"},
		{"file": "agenda.png"}, {"file": map[string]any{"file_id": "card"}}, {"file": file, "idempotency_key": ""},
	} {
		if _, err := parse(v); err == nil {
			t.Errorf("accepted invalid request %d", i)
		}
	}
	if _, err := parseNoticeTool(sendNoticeTool, map[string]any{"notice_id": uuid.NewString(), "file": file}); err == nil {
		t.Fatal("attachment escaped into a confirmed notice")
	}
}
