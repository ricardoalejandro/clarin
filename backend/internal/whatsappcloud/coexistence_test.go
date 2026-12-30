package whatsappcloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type cloudTransport func(*http.Request) (*http.Response, error)

func (f cloudTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudMediaRetrieval(t *testing.T) {
	const base = "https://lookaside.fbsbx.com/whatsapp_business/attachments/?mid=sample"
	for _, untrusted := range []string{"https://lookaside.fbsbx.com.example.org/whatsapp_business/", "http://lookaside.fbsbx.com/whatsapp_business/", "https://example.org/whatsapp_business/", "https://lookaside.fbsbx.com/other", "https://name@lookaside.fbsbx.com/whatsapp_business/path", "/whatsapp_business/"} {
		if trustedMediaURL(untrusted) {
			t.Errorf("unexpected media host %s", untrusted)
		}
	}
	for _, test := range []struct {
		name              string
		url               string
		size              int64
		badHash, redirect bool
		want              error
	}{
		{"ok", base, 4, false, false, nil},
		{"changed", base, 4, true, false, ErrMediaUnavailable},
		{"elsewhere", "https://example.org/whatsapp_business/", 4, false, false, ErrMediaUnavailable},
		{"large", base, maxCloudMedia + 1, false, false, ErrMediaTooLarge},
		{"truncated", base, 5, false, false, ErrMediaUnavailable},
		{"redirect", base, 4, false, true, ErrMediaUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			c := NewClient("https://graph.facebook.com", "v27.0", "1111", "", &http.Client{Transport: cloudTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "Bearer demo" {
					t.Fatal("missing token")
				}
				status := http.StatusOK
				headers := http.Header{}
				data := "test"
				if calls == 1 {
					if r.URL.Path != "/v27.0/12345" || r.URL.Query().Get("phone_number_id") != "54321" {
						t.Fatal("identity missing")
					}
					sum := sha256.Sum256([]byte(data))
					if test.badHash {
						sum[0]++
					}
					encoded, _ := json.Marshal(map[string]any{"mime_type": "image/jpeg", "file_size": test.size, "url": test.url, "id": "12345", "sha256": hex.EncodeToString(sum[:])})
					data = string(encoded)
				} else if r.URL.String() != base || calls > 2 {
					t.Fatal("credential left media boundary")
				} else if test.redirect {
					status = 302
					headers.Set("Location", "https://example.org")
				}
				return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(data))}, nil
			})})
			data, mime, err := c.Media(context.Background(), "demo", "54321", "12345")
			if !errors.Is(err, test.want) {
				t.Fatal(err)
			}
			if err == nil && (string(data) != "test" || mime != "image/jpeg") {
				t.Fatal("media changed")
			}
			if err != nil && len(data) > 0 {
				t.Fatal("failed download leaked partial bytes")
			}
		})
	}
}

func TestCloudTemplateContract(t *testing.T) {
	tmpl := TextTemplate{Name: "recordatorio", Language: "es", Category: "UTILITY", Header: "Inscripción", Body: "Hola {{1}}, tu reserva es el {{2}}.", Footer: "Gracias", Examples: []string{"Ana", "lunes"}}
	parts, err := tmpl.Components()
	if err != nil || !strings.Contains(string(parts), `"body_text":[["Ana","lunes"]]`) {
		t.Fatal("invalid examples", err, string(parts))
	}
	for _, change := range []func(*TextTemplate){
		func(v *TextTemplate) { v.Name = "Texto con espacios" },
		func(v *TextTemplate) { v.Category = "AUTHENTICATION" },
		func(v *TextTemplate) { v.Body = "Texto {{1}} {{1}}" },
		func(v *TextTemplate) { v.Body = strings.Repeat("á", 1025) },
		func(v *TextTemplate) { v.Header = "{{1}}" },
		func(v *TextTemplate) { v.Examples = []string{"solo un valor"} },
		func(v *TextTemplate) { v.Examples = []string{"A", " "} },
	} {
		copy := tmpl
		change(&copy)
		if _, err = copy.Components(); err == nil {
			t.Fatal("accepted invalid template")
		}
	}
}
