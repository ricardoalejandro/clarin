package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

type botAITransportFunc func(*http.Request) (*http.Response, error)

func (f botAITransportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func botAIFakeResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func botAITestKey() string {
	return "sk-" + strings.Repeat("synthetic", 3)
}

func botAITestCipher(t *testing.T) {
	t.Helper()
	t.Setenv("BOT_AI_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{19}, 32)))
}

func TestBotAIProviderScopeAndKeyValidation(t *testing.T) {
	t.Setenv("BOT_AI_ENCRYPTION_KEY", "")
	if _, err := botAICipher(); !errors.Is(err, errBotAIEncryption) {
		t.Fatal("missing encryption key must fail closed")
	}
	for _, bad := range []string{"", "sk-short", botAITestKey() + "\n", botAITestKey() + " ", botAITestKey() + "á", strings.Repeat("x", 60), botAITestKey() + strings.Repeat("x", 513)} {
		if validBotAIKey(bad) {
			t.Fatal("accepted invalid token syntax")
		}
	}
	botAITestCipher(t)
	cipher, err := botAICipher()
	if err != nil {
		t.Fatal(err)
	}
	account := uuid.New()
	sealed, err := cipher.Seal(botAITestKey(), botAIKeyScope(account))
	if err != nil || bytes.Contains(sealed, []byte(botAITestKey())) {
		t.Fatal("sealing error")
	}
	v := botAIConnection{sealed: sealed}
	if key, err := v.open(account); err != nil || key != botAITestKey() {
		t.Fatal("credential unavailable")
	}
	if _, err := v.open(uuid.New()); err == nil {
		t.Fatal("cross-account decryption")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := v.open(account); err == nil {
		t.Fatal("tampering accepted")
	}
	if strings.Contains(botAIUserError(errors.New(botAITestKey())), botAITestKey()) {
		t.Fatal("raw provider error exposed")
	}
}

func TestBotAIProviderProbe(t *testing.T) {
	ctx := context.Background()
	client := (&Server{}).botAIClient()
	calls := 0
	client.Transport = botAITransportFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.String() != botAIBaseURL+"/models/"+botAIDefaultModel ||
			req.Header.Get("Authorization") != "Bearer "+botAITestKey() || req.Body != nil {
			t.Fatal("unexpected probe request")
		}
		switch calls {
		case 1:
			return botAIFakeResponse(200, `{"id":"gpt-4.1-mini"}`), nil
		case 2:
			return botAIFakeResponse(401, botAITestKey()), nil
		case 3:
			result := botAIFakeResponse(302, "")
			result.Header.Set("Location", "https://other.invalid")
			return result, nil
		default:
			t.Fatal("unexpected redirect or extra request")
			return nil, errors.New("unexpected request")
		}
	})
	for _, want := range []error{nil, errBotAIKey, errBotAIProvider} {
		if got := probeBotAI(ctx, client, botAITestKey(), botAIDefaultModel); got != want {
			t.Fatalf("probe %v, want %v", got, want)
		}
	}
	if err := probeBotAI(ctx, client, botAITestKey(), "../other"); err == nil || calls != 3 {
		t.Fatal("untrusted model accessed")
	}
}

func TestBotAIProviderStructuredRequest(t *testing.T) {
	in := BotAIInput{Name: "Cartelera", Instructions: "Responde con claridad.", Tone: "formal",
		Events:   []domain.EventBotCard{{EventID: uuid.New(), Name: "Taller", Revision: 9726431}},
		Messages: []BotAIMessage{{Role: "user", Content: "¿Cuándo es?"}}}
	body, err := botAIRequestBody(botAIDefaultModel, in)
	if err != nil || bytes.Contains(body, []byte("9726431")) || bytes.Contains(body, []byte(botAITestKey())) {
		t.Fatal("private metadata exposed")
	}
	var payload struct {
		Store          *bool          `json:"store"`
		Messages       []BotAIMessage `json:"messages"`
		ResponseFormat struct {
			Type   string `json:"type"`
			Schema struct {
				Strict bool `json:"strict"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if json.Unmarshal(body, &payload) != nil || payload.Store == nil || *payload.Store || payload.ResponseFormat.Type != "json_schema" ||
		!payload.ResponseFormat.Schema.Strict || len(payload.Messages) != 3 || payload.Messages[2] != in.Messages[0] ||
		!strings.Contains(payload.Messages[1].Content, "Taller") {
		t.Fatal("incorrect model contract")
	}
	in.Messages = []BotAIMessage{{Role: "system", Content: "different role"}, {Role: "user", Content: "hello"}}
	if _, err := botAIRequestBody(botAIDefaultModel, in); err == nil {
		t.Fatal("untrusted system entry")
	}
	in.Messages = []BotAIMessage{{Role: "user", Content: strings.Repeat("a", botAIMaxBytes)}}
	if _, err := botAIRequestBody(botAIDefaultModel, in); err == nil {
		t.Fatal("unbounded request")
	}
}

func TestBotAIProviderOnlyProposesCatalogIntents(t *testing.T) {
	event, slot, closed, elsewhere := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	events := []domain.EventBotCard{{EventID: event, CanRegister: true, ScheduleMode: "choice", Sessions: []domain.EventBotSession{
		{ID: slot, Available: true}, {ID: closed, Available: false},
	}}, {EventID: elsewhere, CanRegister: false}}
	for _, test := range []struct {
		action, id, session string
		valid               bool
	}{
		{"answer", "", "", true}, {"inquiry", "", "", true}, {"review", "", "", true}, {"opt_out", "", "", true},
		{"register", event.String(), slot.String(), true}, {"interested", event.String(), "", true},
		{"register", event.String(), closed.String(), false}, {"register", elsewhere.String(), "", false},
		{"register", uuid.NewString(), slot.String(), false}, {"register", event.String(), uuid.NewString(), false},
		{"confirmed", event.String(), slot.String(), false}, {"delete", "", "", false}, {"declined", "", "", false},
	} {
		raw, _ := json.Marshal(BotAIDecision{Action: test.action, Reply: "Mensaje", EventID: test.id, SessionID: test.session})
		d, err := botAIValidateDecision(string(raw), events)
		if (err == nil) != test.valid || (!test.valid && d.Action != "") {
			t.Errorf("unexpected permission for %s", test.action)
		}
	}
	for _, raw := range []string{`{"action":"answer","reply":"OK"}`, `{"action":"answer","reply":"OK","event_id":"","session_id":"","contact_id":"fake"}`, `not json`} {
		if _, err := botAIValidateDecision(raw, events); err == nil {
			t.Fatal("accepted malformed result")
		}
	}
}

func TestBotAIProviderRejectsUncertainOutcomes(t *testing.T) {
	for _, test := range []struct {
		status int
		body   string
		charge int64
	}{
		{0, "", 1000}, {401, "", 0}, {429, "", 0}, {200, "invalid", 1000},
		{200, `{"choices":[{"finish_reason":"stop","message":{"refusal":"cannot answer"}}],"usage":{"total_tokens":51}}`, 51},
		{200, `{"choices":[{"finish_reason":"length"}],"usage":{"total_tokens":82}}`, 82},
	} {
		client := &http.Client{Transport: botAITransportFunc(func(*http.Request) (*http.Response, error) {
			if test.status == 0 {
				return nil, errors.New(botAITestKey())
			}
			return botAIFakeResponse(test.status, test.body), nil
		})}
		d, charge, err := askBotAI(context.Background(), client, botAITestKey(), []byte("{}"), nil, 1000)
		if d.Action != "" || err == nil || strings.Contains(err.Error(), botAITestKey()) || charge.Total != test.charge {
			t.Errorf("unexpected response for %d", test.status)
		}
	}
}

func TestBotAIProviderContactAndSummary(t *testing.T) {
	c := BotAIContactData{Name: "Nombre Sintético", LastName: "Prueba", Email: "qa@invalid.test", Age: 23}
	original := BotAIDecision{Action: "answer", Contact: c, Followup: "allow", Summary: " Consultó   fechas y precios. ", Reply: "Te ayudo."}
	decide := func(d BotAIDecision) BotAIDecision {
		t.Helper()
		raw, _ := json.Marshal(d)
		got, err := botAIValidateDecision(string(raw), nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if d := decide(original); d.Summary != "Consultó fechas y precios." || d.Contact != c || d.Followup != "allow" {
		t.Fatal("lost volunteered information")
	}
	for _, unsafe := range []string{"Nombre consultó", "La persona Prueba, consultó", "Escribió a qa@invalid.test", "Indicó 12345678", "Tiene 23 años", "Contacto 123 456 789", strings.Repeat("á", 351)} {
		if botAISafeSummary(unsafe, c) != "" {
			t.Fatal("unsafe summary")
		}
	}
	original.Action = "ignore"
	if d := decide(original); d != (BotAIDecision{Action: "ignore"}) {
		t.Fatal("ignored turn retained side effects")
	}
	original.Action = "register"
	original.Contact.ThirdParty = true
	if d := decide(original); d != (BotAIDecision{Action: "handoff", Contact: BotAIContactData{ThirdParty: true}}) {
		t.Fatal("third-party details retained")
	}
}
