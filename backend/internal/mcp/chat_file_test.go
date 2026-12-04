package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestNativeChatFile(t *testing.T) {
	tool := mcp.NewTool("test", nativeChatFile)
	encoded, err := json.Marshal(tool)
	if err != nil {
		t.Fatal(err)
	}
	var descriptor struct {
		Meta struct {
			Files []string `json:"openai/fileParams"`
		} `json:"_meta"`
		InputSchema struct {
			Properties map[string]struct {
				Type       string
				Required   []string
				Properties map[string]struct{ Type string }
			}
		}
	}
	if err := json.Unmarshal(encoded, &descriptor); err != nil {
		t.Fatal(err)
	}
	wire := descriptor.InputSchema.Properties["file"]
	if !slices.Equal(descriptor.Meta.Files, []string{"file"}) || wire.Type != "object" ||
		len(wire.Required) != 2 || !slices.Contains(wire.Required, "file_id") || !slices.Contains(wire.Required, "download_url") {
		t.Fatal("invalid native file descriptor")
	}
	for _, field := range []string{"file_name", "mime_type", "file_id", "download_url"} {
		if wire.Properties[field].Type != "string" {
			t.Errorf("missing string property %s", field)
		}
	}
	file := map[string]any{"file_id": "file_qa", "download_url": "https://files.oaiusercontent.com/qa"}
	args := map[string]any{"chat_id": uuid.NewString(), "idempotency_key": uuid.NewString(), "file": file}
	input, err := parseChatTool("send_chat_message", args)
	if err != nil || input.file == nil || input.file.Name != "" || input.body != "" {
		t.Fatal("attachment-only message rejected")
	}
	args["body"] = strings.Repeat("ñ", 1025)
	if _, err = parseChatTool("send_chat_message", args); err == nil {
		t.Fatal("long caption accepted")
	}
	delete(args, "body")
	file["extra"] = "unknown"
	if _, err = parseChatTool("send_chat_message", args); err == nil {
		t.Fatal("unexpected metadata accepted")
	}
	delete(file, "extra")
	delete(file, "file_id")
	if _, err = parseChatTool("send_chat_message", args); err == nil {
		t.Fatal("missing file ID accepted")
	}
}

func TestChatFileDocumentMode(t *testing.T) {
	file := map[string]any{
		"file_id": "file_qa", "download_url": "https://files.oaiusercontent.com/qa",
		"file_name": "Informe de prueba.docx", "mime_type": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	}
	args := map[string]any{"chat_id": uuid.NewString(), "idempotency_key": uuid.NewString(), "file": file}
	for _, mode := range []any{nil, true, false} {
		if mode != nil {
			args["as_document"] = mode
		}
		in, err := parseChatTool("send_chat_message", args)
		if err != nil || in.file == nil || in.file.AsDocument != (mode == true) || in.file.Name != file["file_name"] || in.file.MIME != file["mime_type"] {
			t.Fatalf("Word attachment or document preference changed, mode %v", mode)
		}
	}
	for _, mode := range []any{"true", 1., nil} {
		args["as_document"] = mode
		if _, err := parseChatTool("send_chat_message", args); err == nil {
			t.Errorf("accepted non-boolean mode %v", mode)
		}
	}
	delete(args, "file")
	args["body"] = "synthetic text"
	for _, mode := range []bool{true, false} {
		args["as_document"] = mode
		if _, err := parseChatTool("send_chat_message", args); err == nil {
			t.Errorf("accepted file option without file, mode %t", mode)
		}
	}
}
