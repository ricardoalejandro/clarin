package aibot

import (
	"bytes"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestFollowSchemaAndPrivacy(t *testing.T) {
	p := profile()
	b, err := payload(p, "Hello", nil)
	if err != nil || bytes.Contains(b, []byte(`"follow"`)) {
		t.Fatal("changed disabled schema")
	}
	p.FollowUp = domain.AIFollowSettings{Enabled: true, First: 3, Days: 127, End: 24}
	b, err = payload(p, "Hello", nil)
	if err != nil || !bytes.Contains(b, []byte(`"follow"`)) {
		t.Fatal("missing enabled schema")
	}
	for _, safety := range []string{"clear", "protected"} {
		data := sample(`{"safety":"` + safety + `","intent":"answer","text":"Hola","media_index":0,"follow":{"status":"waiting","session":0,"when":"","evidence":"recuérdame"}}`)
		reply, err := parseAgentReply([]byte(data), p)
		if err != nil || (reply.Observation.Follow.Evidence != "") != (safety == "clear") {
			t.Fatalf("unexpected follow result %v", err)
		}
		if ResolveTurn(p, reply, "hola").Reply.Observation.Follow.Evidence != "" {
			t.Fatal("private evidence leaked")
		}
	}
	review := FollowReview{Original: "Hola"}
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{`{"action":"send","text":"¿Te interesa conocer los horarios?"}`, true},
		{`{"action":"close","text":"Debe descartarse"}`, false},
		{`{"action":"send","text":"Hola"}`, false},
		{`{"action":"send","text":"http://example.org"}`, false},
		{`{"action":"send","text":"Hola, ¿te ayudo?","phone":"x"}`, false},
	} {
		text, err := parseFollowReview([]byte(sample(tc.raw)), p.EffectiveModel(), "test-secret", review)
		if (text != "" && err == nil) != tc.ok {
			t.Fatalf("review action err=%v", err)
		}
	}
}
