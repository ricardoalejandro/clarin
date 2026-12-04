package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestNativeChatFile(t *testing.T) {
	tool := mcp.NewTool("test", nativeChatFile)
	encoded, err := json.Marshal(tool)
	if err != nil || !strings.Contains(string(encoded), `"openai/fileParams":["file"]`) {
		t.Fatal("missing native file parameter")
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
