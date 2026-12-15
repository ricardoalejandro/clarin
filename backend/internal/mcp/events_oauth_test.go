package mcp

import (
	"bytes"
	"html"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestEventsScopeIsExplicitAndDoesNotWidenHistory(t *testing.T) {
	for _, tc := range []struct {
		raw                    string
		send, minimal, enabled bool
		want                   string
		events, ok             bool
	}{
		{"mcp:send mcp:events", true, true, true, "mcp:send", true, true},
		{"mcp:read mcp:send mcp:events", true, false, true, "mcp:read mcp:send", true, true},
		{"mcp:read mcp:send mcp:events", true, true, true, "mcp:send", true, true},
		{"mcp:send", true, true, true, "mcp:send", false, true},
		{"mcp:read", false, false, false, "mcp:read", false, true},
		{"mcp:read mcp:send mcp:events", true, false, false, "mcp:read mcp:send", false, true},
		{"mcp:events mcp:read mcp:send", false, false, false, "mcp:read", false, true},
		{"mcp:send mcp:events mcp:read", true, true, false, "mcp:send", false, true},
		{"mcp:read mcp:send mcp:events", false, true, false, "", false, false},
		{"mcp:send mcp:events", true, true, false, "", false, false},
		{"mcp:read mcp:events", false, false, false, "", false, false},
		{"mcp:read mcp:send mcp:events extra", true, false, false, "", false, false},
		{"mcp:read mcp:send mcp:events mcp:events", true, false, false, "", false, false},
		{"mcp:read mcp:send mcp:read mcp:events", false, false, false, "", false, false},
		{"mcp:send mcp:send mcp:events", false, false, false, "", false, false},
		{"mcp:read unknown mcp:events", false, false, false, "", false, false},
		{"mcp:events", true, true, true, "", false, false},
		{"mcp:read mcp:events", true, false, true, "", false, false},
		{"mcp:send mcp:events mcp:events", true, true, true, "", false, false},
		{"mcp:send mcp:events", false, true, true, "", false, false},
	} {
		got, events, ok := normalizedMessagingEventScope(tc.raw, tc.send, tc.minimal, tc.enabled)
		if got != tc.want || events != tc.events || ok != tc.ok {
			t.Fatalf("%q: got base=%q events=%t ok=%t", tc.raw, got, events, ok)
		}
	}
}

func TestEventConsentBindsConfigurationRevision(t *testing.T) {
	at := time.Now()
	q := url.Values{"scope": {"mcp:send mcp:events"}}
	binding := messagingConsentBinding("browser", "mcp:send", 2, true, 3)
	proof, err := issueConsent("test", binding, q, at)
	if err != nil {
		t.Fatal(err)
	}
	if validConsent("test", messagingConsentBinding("browser", "mcp:send", 2, true, 4), q, proof, at) {
		t.Fatal("changed event number/configuration accepted old consent")
	}
	if validConsent("test", messagingConsentBinding("browser", "mcp:send", 3, true, 3), q, proof, at) {
		t.Fatal("changed line accepted old consent")
	}
	if !validConsent("test", binding, q, proof, at) {
		t.Fatal("original consent rejected")
	}
}

func TestEventConsentExplainsServerFilter(t *testing.T) {
	var out bytes.Buffer
	if err := mcpConsentPage.Execute(&out, map[string]any{"Events": true, "EventsPhone": "+12025550100"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.UnescapeString(out.String()), "+12025550100") || !strings.Contains(out.String(), "Clarín filtra") {
		t.Fatal("consent did not identify authorized number and server filter")
	}
	out.Reset()
	if err := mcpConsentPage.Execute(&out, map[string]any{"Events": false, "EventsPhone": "+12025550100"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "+12025550100") {
		t.Fatal("events phone leaked into ordinary consent")
	}
}
