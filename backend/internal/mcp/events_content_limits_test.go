package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestMCPEventFileSlotsBoundConnectionsAndTotalMemory(t *testing.T) {
	p := &MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), SessionID: uuid.New()}
	release, err := acquireMCPEventReadSlot(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	sameConnection := *p
	sameConnection.SessionID = uuid.New()
	if other, err := acquireMCPEventReadSlot(context.Background(), &sameConnection); !errors.Is(err, errMCPEventReadBusy) {
		if other != nil {
			other()
		}
		t.Fatal("another session bypassed connection read limit")
	}
	p2 := *p
	p2.ClientID = uuid.New()
	releaseSecond, err := acquireMCPEventReadSlot(context.Background(), &p2)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	p3 := *p
	p3.ClientID = uuid.New()
	if other, err := acquireMCPEventReadSlot(context.Background(), &p3); !errors.Is(err, errMCPEventReadBusy) {
		if other != nil {
			other()
		}
		t.Fatal("third concurrent binary response bypassed global limit")
	}
	releaseSecond()
	releaseSecond() // Repeated cleanup cannot release someone else's slot.
	releaseThird, err := acquireMCPEventReadSlot(context.Background(), &p3)
	if err != nil {
		t.Fatal("completed response did not release capacity", err)
	}
	releaseThird()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if other, err := acquireMCPEventReadSlot(ctx, &p2); !errors.Is(err, context.Canceled) {
		if other != nil {
			other()
		}
		t.Fatal("cancelled request acquired capacity")
	}
}

type mcpEventInspectWrite struct {
	*httptest.ResponseRecorder
	onWrite   func()
	deadlines []time.Time
}

func (w *mcpEventInspectWrite) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func (w *mcpEventInspectWrite) Write(body []byte) (int, error) {
	w.onWrite()
	return w.ResponseRecorder.Write(body)
}

func TestMCPEventFileSlotRemainsOwnedUntilResponseIsWritten(t *testing.T) {
	p := &MCPPrincipal{AccountID: uuid.New(), ClientID: uuid.New(), SessionID: uuid.New()}
	writes := 0
	writer := &mcpEventInspectWrite{ResponseRecorder: httptest.NewRecorder(), onWrite: func() {
		writes++
		release, err := acquireMCPEventReadSlot(context.Background(), p)
		if release != nil {
			release()
		}
		if !errors.Is(err, errMCPEventReadBusy) {
			t.Error("slot was released before HTTP encoding/write finished")
		}
	}}
	s := &MCPServer{}
	req := httptest.NewRequest("POST", "/mcp", nil)
	s.serveMCPEventRead(writer, req, p, mcpEventRPCRequest{Method: "resources/read", ID: json.RawMessage("1"), Params: json.RawMessage(`{"uri":"invalid-resource"}`)})
	if writes == 0 {
		t.Fatal("response was not written")
	}
	if len(writer.deadlines) != 2 || writer.deadlines[0].IsZero() || !writer.deadlines[1].IsZero() || writer.deadlines[0].After(time.Now().Add(mcpEventFileReadTimeout)) {
		t.Fatal("original attachment deadline did not span the HTTP response and reset after completion")
	}
	release, err := acquireMCPEventReadSlot(context.Background(), p)
	if err != nil {
		t.Fatal("HTTP completion leaked its slot", err)
	}
	release()
	if rpcErr := mcpEventReadRPCError(errMCPEventReadBusy); rpcErr.Code != -32005 {
		t.Fatal("capacity failure is not retryable")
	}
}

func TestMCPEventWebhookBoundsQuoteAndFilenameWithoutMutatingOriginal(t *testing.T) {
	body := strings.Repeat("漢字", 60000)
	filename := strings.Repeat("é", 300) + ".pdf"
	payload := &repository.MCPEventPayload{Text: strings.Repeat("á", 30000), ReplyTo: &repository.MCPChatQuote{ID: uuid.New(), Body: body}, Attachments: []repository.MCPEventAttachment{{ID: uuid.New(), Filename: filename, Kind: "document", MIMEType: "application/pdf", Availability: "available"}}}
	data := mcpEventPayloadData(payload, true)
	quote := data["reply_to"].(*repository.MCPChatQuote)
	if !data["text_truncated"].(bool) || !data["reply_to_truncated"].(bool) || len(quote.Body) > 8<<10 || !utf8.ValidString(quote.Body) {
		t.Fatal("large quote was not safely bounded")
	}
	attachment := data["attachments"].([]any)[0].(map[string]any)
	if !attachment["filename_truncated"].(bool) || len(attachment["filename"].(string)) > 255 || !utf8.ValidString(attachment["filename"].(string)) {
		t.Fatal("filename truncation corrupted UTF-8 or exceeded bound")
	}
	encoded, err := json.Marshal(data)
	if err != nil || len(encoded) > mcpEventMaxBytes {
		t.Fatal("bounded content cannot fit webhook", err)
	}
	if payload.ReplyTo.Body != body || payload.Attachments[0].Filename != filename {
		t.Fatal("webhook projection mutated canonical message")
	}
	full := mcpEventPayloadData(payload, false)
	if full["reply_to"].(*repository.MCPChatQuote).Body != body || full["reply_to_truncated"].(bool) {
		t.Fatal("authorized read lost full quote")
	}
}

func TestMCPEventReadToolMetadataRequestsBothRequiredPermissions(t *testing.T) {
	for _, raw := range mcpEventReadTools() {
		tool := raw.(map[string]any)
		schemes := tool["securitySchemes"].([]any)
		scopes := schemes[0].(map[string]any)["scopes"].([]string)
		if len(scopes) != 2 || scopes[0] != "mcp:send" || scopes[1] != "mcp:events" {
			t.Fatal("incremental OAuth cannot request the required send+events grant")
		}
	}
}

func TestMCPEventInlineMediaRejectsFalseAudioAndImageMIME(t *testing.T) {
	ogg := []byte("OggS\x00synthetic-container-signature")
	wav := []byte("RIFF\x00\x00\x00\x00WAVEsynthetic-container-signature")
	mp3 := []byte("ID3\x04\x00\x00synthetic-container-signature")
	png := []byte("\x89PNG\r\n\x1a\nsynthetic-container-signature")
	for _, tc := range []struct {
		mime string
		body []byte
		want bool
	}{
		{"audio/ogg", ogg, true}, {"audio/wav", wav, true}, {"audio/x-wav", wav, true}, {"audio/mpeg", mp3, true}, {"image/png", png, true},
		{"audio/ogg", []byte("%PDF-1.7 synthetic document"), false}, {"audio/ogg", png, false}, {"audio/mpeg", ogg, false}, {"audio/wav", mp3, false},
		{"image/png", ogg, false}, {"audio/mp4", []byte("ordinary text"), false}, {"text/plain", png, false},
	} {
		if got := mcpEventInlineMediaMatches(tc.mime, tc.body); got != tc.want {
			t.Fatalf("MIME %s: native allowed=%t want=%t", tc.mime, got, tc.want)
		}
	}
}
