package whatsappcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestClientSendUsesBearerProofAndOfficialPayload(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer business-token" {
			t.Fatalf("missing business token bearer header")
		}
		if request.URL.Query().Get("appsecret_proof") == "" {
			t.Fatalf("missing appsecret_proof")
		}
		raw, _ := io.ReadAll(request.Body)
		body := string(raw)
		for _, expected := range []string{`"messaging_product":"whatsapp"`, `"type":"text"`, `"to":"51999999999"`} {
			if !strings.Contains(body, expected) {
				t.Fatalf("payload missing %s: %s", expected, body)
			}
		}
		return &http.Response{
			StatusCode: 200,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"contacts":[{"wa_id":"51999999999"}],"messages":[{"id":"wamid.1"}]}`)),
		}, nil
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	result, err := client.Send(context.Background(), "business-token", "phone-id", SendRequest{To: "51999999999", Text: "Hola"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if result.MessageID != "wamid.1" || result.WAID != "51999999999" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestClientSendReactionUsesTargetMessageAndEmoji(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(request.Body)
		body := string(raw)
		for _, expected := range []string{`"type":"reaction"`, `"message_id":"wamid.target"`, `"emoji":"👍"`} {
			if !strings.Contains(body, expected) {
				t.Fatalf("reaction payload missing %s: %s", expected, body)
			}
		}
		if strings.Contains(body, `"text"`) || strings.Contains(body, `"template"`) {
			t.Fatalf("reaction payload mixed message types: %s", body)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"messages":[{"id":"wamid.reaction"}]}`))}, nil
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	_, err := client.Send(context.Background(), "business-token", "phone-id", SendRequest{To: "51999999999", Reaction: &ReactionMessage{MessageID: "wamid.target", Emoji: "👍"}})
	if err != nil {
		t.Fatalf("Send reaction: %v", err)
	}
}

func TestClientSendIndividualRecipient(t *testing.T) {
	for _, address := range []struct {
		name, value, field, contact, waID string
	}{
		{"phone", "16505550101", "to", `{"wa_id":"16505550101"}`, "16505550101"},
		{"international", "+16505550101", "to", `{"wa_id":"16505550101"}`, "16505550101"},
		{"bsuid", "PE.0000123456789", "recipient", `{"user_id":"PE.0000123456789"}`, ""},
		{"alphanumeric", "US." + strings.Repeat("Az09", 32), "recipient", `{}`, ""},
		{"parent", "US.ENT.00aZ19", "recipient", `{"input":"US.ENT.00aZ19"}`, ""},
	} {
		for _, message := range []struct {
			kind  string
			input SendRequest
			body  string
		}{
			{"text", SendRequest{Text: "Hola"}, `{"preview_url":false,"body":"Hola"}`},
			{"reaction", SendRequest{Reaction: &ReactionMessage{MessageID: "wamid.target", Emoji: "👍"}}, `{"message_id":"wamid.target","emoji":"👍"}`},
			{"template", SendRequest{Template: &TemplateMessage{
				Name: "reserva", Language: "es", Components: json.RawMessage(`[{"type":"body","parameters":[{"type":"text","text":"lunes"}]}]`),
			}}, `{"name":"reserva","language":{"code":"es"},"components":[{"type":"body","parameters":[{"type":"text","text":"lunes"}]}]}`},
		} {
			t.Run(address.name+"/"+message.kind, func(t *testing.T) {
				transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
					if request.Method != http.MethodPost || request.URL.Path != "/v27.0/1000020/messages" {
						t.Fatal("unexpected messages endpoint")
					}
					var got map[string]any
					if err := json.NewDecoder(request.Body).Decode(&got); err != nil {
						t.Fatal(err)
					}
					var body any
					if err := json.Unmarshal([]byte(message.body), &body); err != nil {
						t.Fatal(err)
					}
					want := map[string]any{
						"messaging_product": "whatsapp", "recipient_type": "individual", address.field: address.value,
						"type": message.kind, message.kind: body,
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("payload = %#v, want %#v", got, want)
					}
					response := `{"contacts":[` + address.contact + `],"messages":[{"id":"wamid.sent"}]}`
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
				})
				client := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: transport})
				input := message.input
				input.To = " " + address.value + " "
				got, err := client.Send(context.Background(), "fixture", "1000020", input)
				if err != nil || got == nil || got.MessageID != "wamid.sent" || got.WAID != address.waID {
					t.Fatalf("send result = %#v, err = %v", got, err)
				}
			})
		}
	}
}

func TestClientSendRejectsMalformedRecipientBeforeTransport(t *testing.T) {
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid recipient reached the transport")
		return nil, nil
	})
	client := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: transport})
	for _, recipient := range []string{"", "PE.", "PE.ENT.", "PE.AB-12", "PE." + strings.Repeat("a", 129), "opaque@bsuid", "16505550101@s.whatsapp.net", "16505550101@lid"} {
		if _, err := client.Send(context.Background(), "fixture", "1000020", SendRequest{To: recipient, Text: "Hola"}); err == nil || errors.Is(err, ErrSendOutcomeUnknown) {
			t.Errorf("expected definitive validation error for %q", recipient)
		}
	}
}

func TestGraphErrorDoesNotExposeCredentials(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 400,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Invalid business-token for app-secret","code":100}}`)),
		}, nil
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	_, err := client.Send(context.Background(), "business-token", "phone-id", SendRequest{To: "51999999999", Text: "Hola"})
	if err == nil {
		t.Fatal("expected Graph error")
	}
	if strings.Contains(err.Error(), "business-token") || strings.Contains(err.Error(), "app-secret") {
		t.Fatalf("error exposed a credential: %v", err)
	}
}

func TestSubscribeAppRequiresExplicitConfirmation(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		payload string
		success bool
	}{
		{"confirmed", 200, `{"success":true}`, true},
		{"false", 200, `{"success":false}`, false},
		{"absent", 200, `{}`, false},
		{"null", 200, `null`, false},
		{"empty", 204, "", false},
		{"wrong type", 200, `{"success":"true"}`, false},
		{"malformed", 200, `{"success":true`, false},
		{"contradictory", 200, `{"success":true,"error":{"code":10}}`, false},
		{"rejected", 403, `{"error":{"code":10,"message":"private value"}}`, false},
		{"unavailable", 503, `{"success":true}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			client := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/v27.0/12345/subscribed_apps" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatal("incorrect subscription request")
				}
				return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(test.payload))}, nil
			})})
			err := client.SubscribeApp(context.Background(), "fixture", "12345")
			if calls != 1 || (err == nil) != test.success || err != nil && strings.Contains(err.Error(), "private value") {
				t.Fatalf("calls = %d, error = %v", calls, err)
			}
		})
	}
}

func TestListTemplatesRequiresExplicitDataOnEveryPage(t *testing.T) {
	const first = `{"data":[{"id":"101"}],"paging":{"next":"https://graph.example/v27.0/12345/message_templates?after=cursor"}}`
	for _, test := range []struct {
		name  string
		pages []string
		want  int // -1 means no usable catalog
	}{
		{"empty catalog", []string{`{"data":[]}`}, 0},
		{"complete catalog", []string{first, `{"data":[{"id":"102"}]}`}, 2},
		{"empty final page", []string{first, `{"data":[]}`}, 1},
		{"empty body", []string{""}, -1},
		{"null", []string{`null`}, -1},
		{"missing data", []string{`{}`}, -1},
		{"null data", []string{`{"data":null}`}, -1},
		{"error envelope", []string{`{"data":[],"error":{"code":10}}`}, -1},
		{"missing final page", []string{first, `{}`}, -1},
		{"invalid final page", []string{first, `{"data":null}`}, -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			client := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if calls >= len(test.pages) || r.Method != http.MethodGet || r.URL.Path != "/v27.0/12345/message_templates" {
					t.Fatal("unexpected catalog request")
				}
				body := test.pages[calls]
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})})
			templates, err := client.ListTemplates(context.Background(), "fixture", "12345")
			if calls != len(test.pages) {
				t.Fatalf("received %d of %d pages", calls, len(test.pages))
			}
			if test.want < 0 {
				if err == nil || templates != nil {
					t.Fatal("incomplete catalog must not replace synced templates")
				}
			} else if err != nil || templates == nil || len(templates) != test.want {
				t.Fatalf("catalog length = %d, want %d, err = %v", len(templates), test.want, err)
			}
		})
	}
}

func TestIsDefinitiveRejection(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   int
		response string
		want     bool
	}{
		{"invalid parameter", 400, `{"error":{"code":100,"message":"invalid private value"}}`, true},
		{"expired authorization", 401, `{"error":{"code":190}}`, true},
		{"permission missing", 403, `{"error":{"code":131005}}`, true},
		{"service window closed", 400, `{"error":{"code":131047}}`, true},
		{"template mismatch", 400, `{"error":{"code":132000,"is_transient":false}}`, true},
		{"unsupported BSUID", 400, `{"error":{"code":131062}}`, true},
		{"transient flag", 400, `{"error":{"code":100,"is_transient":true}}`, false},
		{"throttle", 400, `{"error":{"code":130429}}`, false},
		{"recipient throttle", 400, `{"error":{"code":131056}}`, false},
		{"temporary failure", 400, `{"error":{"code":131016}}`, false},
		{"undocumented", 400, `{"error":{"code":999999}}`, false},
		{"timeout", 408, `{"error":{"code":100}}`, false},
		{"too early", 425, `{"error":{"code":100}}`, false},
		{"rate limit", 429, `{"error":{"code":100}}`, false},
		{"retry after", 400, `{"error":{"code":100}}`, false},
		{"unavailable", 503, `{"error":{"code":100}}`, false},
		{"redirect", 302, `{"error":{"code":100}}`, false},
		{"missing code", 400, `{"error":{"message":"private value"}}`, false},
		{"missing envelope", 400, `{"code":100}`, false},
		{"partially decoded", 400, `{"error":{"code":100,"is_transient":"invalid"}}`, false},
		{"invalid response", 400, "private value", false},
		{"missing send result", 200, `{}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			headers := make(http.Header)
			if test.name == "retry after" {
				headers.Set("Retry-After", "30")
			}
			client := NewClient("https://graph.example", "v27.0", "", "", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Header: headers, Body: io.NopCloser(strings.NewReader(test.response))}, nil
			})})
			_, err := client.Send(context.Background(), "fixture", "12345", SendRequest{To: "16505550101", Text: "Hola"})
			if err == nil || strings.Contains(err.Error(), "private value") {
				t.Fatalf("expected safe send error, got %v", err)
			}
			if got := IsDefinitiveRejection(fmt.Errorf("send: %w", err)); got != test.want {
				t.Fatalf("definitive = %t for %v", got, err)
			}
		})
	}
	for _, err := range []error{nil, context.DeadlineExceeded, context.Canceled, ErrSendOutcomeUnknown, errors.New("invalid format")} {
		if IsDefinitiveRejection(err) {
			t.Fatal("non-Graph error classified as a rejection")
		}
	}
}

func TestExchangeCodeKeepsOAuthSecretsOutOfURL(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost {
			t.Fatalf("expected POST token exchange, got %s", request.Method)
		}
		if request.URL.Query().Get("client_secret") != "" || strings.Contains(request.URL.String(), "one-time-code") {
			t.Fatalf("OAuth credential leaked into URL: %s", request.URL.String())
		}
		raw, _ := io.ReadAll(request.Body)
		body := string(raw)
		if !strings.Contains(body, "client_secret=app-secret") || !strings.Contains(body, "code=one-time-code") {
			t.Fatalf("OAuth form is incomplete: %s", body)
		}
		return &http.Response{
			StatusCode: 200,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"access_token":"business-token","token_type":"bearer"}`)),
		}, nil
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	result, err := client.ExchangeCode(context.Background(), "one-time-code")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if result.AccessToken != "business-token" {
		t.Fatalf("unexpected token response")
	}
}

func TestSanitizePagingURLRemovesProviderCredentials(t *testing.T) {
	clean := sanitizePagingURL("https://graph.example/v23.0/items?after=cursor&access_token=secret&appsecret_proof=proof", "https://graph.example")
	if strings.Contains(clean, "secret") || strings.Contains(clean, "proof") || !strings.Contains(clean, "after=cursor") {
		t.Fatalf("unexpected sanitized URL: %s", clean)
	}
	if malicious := sanitizePagingURL("https://attacker.example/steal?after=cursor", "https://graph.example"); malicious != "" {
		t.Fatalf("cross-origin paging URL was accepted: %s", malicious)
	}
}

func TestFindCoexistencePhoneRequiresMetaCoexistenceFlags(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v23.0/12345/phone_numbers" {
			t.Fatalf("unexpected path: %s", request.URL.Path)
		}
		return &http.Response{
			StatusCode: 200,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"data":[
				{"id":"11111","display_phone_number":"+51 999 999 999","verified_name":"Clarin","is_on_biz_app":true,"platform_type":"CLOUD_API"},
				{"id":"22222","display_phone_number":"+51 988 888 888","is_on_biz_app":false,"platform_type":"CLOUD_API"}
			]}`)),
		}, nil
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	phone, err := client.FindCoexistencePhone(context.Background(), "business-token", "12345", "")
	if err != nil {
		t.Fatalf("FindCoexistencePhone: %v", err)
	}
	if phone.ID != "11111" || !phone.IsOnBizApp || phone.PlatformType != "CLOUD_API" {
		t.Fatalf("unexpected coexistence phone: %#v", phone)
	}
	if _, err := client.FindCoexistencePhone(context.Background(), "business-token", "12345", "22222"); err == nil {
		t.Fatal("a standard Cloud API number was accepted as Coexistence")
	}
}

func TestSendNetworkFailureHasUnknownOutcome(t *testing.T) {
	transport := roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return nil, errors.New("connection reset")
	})
	client := NewClient("https://graph.example", "v23.0", "app-id", "app-secret", &http.Client{Transport: transport})
	_, err := client.Send(context.Background(), "business-token", "phone-id", SendRequest{To: "51999999999", Text: "Hola"})
	if !errors.Is(err, ErrSendOutcomeUnknown) {
		t.Fatalf("network failure must have an ambiguous send outcome: %v", err)
	}
	if strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("transport detail escaped the Cloud API boundary: %v", err)
	}
}
