package whatsappcloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestAgentReadAndTypeNeverSendsContentOrChangesManualRead(t *testing.T) {
	var calls int
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		if request.Method != http.MethodPost || request.URL.Path != "/v27.0/1000020/messages" ||
			request.Header.Get("Authorization") != "Bearer fixture" || request.URL.Query().Get("appsecret_proof") == "" {
			t.Fatal("wrong Cloud activity route or credentials")
		}
		var received map[string]any
		if err := json.NewDecoder(request.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"messaging_product": "whatsapp", "status": "read", "message_id": "wamid.incoming"}
		if calls == 1 {
			want["typing_indicator"] = map[string]any{"type": "text"}
		}
		if !reflect.DeepEqual(received, want) {
			t.Fatalf("unexpected activity payload: %#v", received)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true}`))}, nil
	})
	c := NewClient("https://graph.example", "v27.0", "", "secret", &http.Client{Transport: transport})
	if err := c.MarkReadAndType(context.Background(), "fixture", "1000020", "wamid.incoming"); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkRead(context.Background(), "fixture", "1000020", "wamid.incoming"); err != nil {
		t.Fatal(err)
	}
	if c.MarkReadAndType(context.Background(), "fixture", "1000020", " ") == nil ||
		c.MarkReadAndType(context.Background(), "fixture", "", "wamid.incoming") == nil || calls != 2 {
		t.Fatal("invalid read target reached transport")
	}
}
