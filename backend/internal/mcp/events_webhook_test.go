package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

const eventTestSecret = "whsec_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
const eventTestMaster = "synthetic-encryption-key-at-least-32-bytes"

func TestMCPEventStandardWebhookSignatureVector(t *testing.T) {
	body := []byte(`{"text":"hola"}`)
	signature, err := mcpWebhookSignature(eventTestSecret, "evt_test", "1700000000", body)
	if err != nil || signature != "v1,F0XVrS0SIAL3k9ZPmMIO8gJEOugstfMaOYJODwkLNqk=" {
		t.Fatalf("signature vector failed: %v", err)
	}
	changed, _ := mcpWebhookSignature(eventTestSecret, "evt_test", "1700000000", append(body, ' '))
	if changed == signature {
		t.Fatal("signature did not authenticate exact body bytes")
	}
	request, err := mcpWebhookRequest(context.Background(), "https://receiver.example/callback", "sub_test", "evt_test", eventTestSecret, "", body, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if request.Method != http.MethodPost || request.Header.Get("webhook-id") != "evt_test" || request.Header.Get("webhook-signature") != signature || request.Header.Get("webhook-timestamp") != "1700000000" || request.Header.Get("X-MCP-Subscription-Id") != "sub_test" || request.Header.Get("Content-Type") != "application/json" {
		t.Fatal("invalid Standard Webhooks envelope")
	}
	serialized, _ := io.ReadAll(request.Body)
	if !bytes.Equal(serialized, body) {
		t.Fatal("request body differs from the signed bytes")
	}
}

func TestMCPEventSigningSecretBounds(t *testing.T) {
	for _, length := range []int{0, 1, 23, 65, 128} {
		secret := "whsec_" + base64.StdEncoding.EncodeToString(make([]byte, length))
		if _, err := mcpSigningKey(secret); err == nil {
			t.Fatalf("accepted signing key length %d", length)
		}
	}
	for _, length := range []int{24, 32, 64} {
		if _, err := mcpSigningKey("whsec_" + base64.StdEncoding.EncodeToString(make([]byte, length))); err != nil {
			t.Fatalf("rejected signing key length %d", length)
		}
	}
	for _, secret := range []string{"", strings.TrimPrefix(eventTestSecret, "whsec_"), "whsec_%%%", eventTestSecret + "\n"} {
		if _, err := mcpSigningKey(secret); err == nil {
			t.Fatal("accepted malformed signing key")
		}
	}
}

func TestMCPEventSecretEncryptionBindsSubscriptionAndPurpose(t *testing.T) {
	sealed, err := sealMCPEventSecret(eventTestMaster, "sub_one", eventTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	second, err := sealMCPEventSecret(eventTestMaster, "sub_one", eventTestSecret)
	if err != nil || second == sealed || strings.Contains(sealed, eventTestSecret) {
		t.Fatal("ciphertext must use a fresh random nonce")
	}
	opened, err := openMCPEventSecret(eventTestMaster, "sub_one", sealed)
	if err != nil || opened != eventTestSecret {
		t.Fatal("encrypted webhook secret did not round trip")
	}
	tampered := "A" + sealed[1:]
	if sealed[0] == 'A' {
		tampered = "B" + sealed[1:]
	}
	for _, input := range []struct{ master, sub, sealed string }{
		{eventTestMaster, "sub_two", sealed},
		{eventTestMaster + "different", "sub_one", sealed},
		{eventTestMaster, "sub_one", tampered},
		{"", "sub_one", sealed},
	} {
		if _, err := openMCPEventSecret(input.master, input.sub, input.sealed); err == nil {
			t.Fatal("decrypted a secret outside its encryption context")
		}
	}
}

func TestMCPEventCallbackNetworkPolicy(t *testing.T) {
	for _, address := range []string{"0.1.2.3", "10.1.2.3", "100.64.0.1", "127.0.0.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "192.0.0.9", "192.0.2.2", "198.18.1.1", "198.51.100.2", "203.0.113.2", "224.0.0.1", "240.1.2.3", "::", "::1", "::127.0.0.1", "::192.168.1.1", "::8.8.8.8", "::ffff:127.0.0.1", "fc00::1", "fe80::1", "fec0::1", "feff:ffff::1", "ff02::1", "64:ff9b::7f00:1", "64:ff9b:1::1", "100::1", "2001::1", "2001:db8::1", "2002:7f00:1::", "3fff::1"} {
		if mcpPublicCallbackAddress(netip.MustParseAddr(address)) {
			t.Fatalf("accepted nonpublic address %s", address)
		}
	}
	for _, address := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !mcpPublicCallbackAddress(netip.MustParseAddr(address)) {
			t.Fatalf("rejected public address %s", address)
		}
	}
	for _, raw := range []string{"http://receiver.example/", "/relative", "https:///missing", "https://user:password@receiver.example/", "https://receiver.example/#fragment", "https://[fe80::1%25eth0]/", "https://receiver.example:0/", "https://receiver.example:65536/"} {
		if _, err := mcpCallbackURL(raw); err == nil {
			t.Fatalf("accepted callback %s", raw)
		}
	}
}

func TestMCPEventCallbackClientRefusesPrivateDialAndRedirect(t *testing.T) {
	client := mcpEventHTTPClient()
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil || !transport.DisableKeepAlives || transport.MaxResponseHeaderBytes != 16<<10 {
		t.Fatal("unsafe callback transport defaults")
	}
	if err := client.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Fatal("callback redirects must not be followed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://127.0.0.1/", nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("callback connected to a private destination")
	}
}

type mcpEventTestTransport func(*http.Request) (*http.Response, error)

func (f mcpEventTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMCPEventCallbackVerificationRequiresSignedExactChallenge(t *testing.T) {
	for _, result := range []string{"success", "wrong_challenge", "oversized", "redirect", "unavailable"} {
		t.Run(result, func(t *testing.T) {
			client := &http.Client{Transport: mcpEventTestTransport(func(req *http.Request) (*http.Response, error) {
				body, _ := io.ReadAll(req.Body)
				var input struct{ Type, Challenge string }
				if json.Unmarshal(body, &input) != nil || input.Type != "verification" || len(input.Challenge) < 32 {
					t.Fatal("invalid callback challenge")
				}
				signature, _ := mcpWebhookSignature(eventTestSecret, req.Header.Get("webhook-id"), req.Header.Get("webhook-timestamp"), body)
				if req.Header.Get("webhook-signature") != signature || req.Header.Get("X-MCP-Subscription-Id") != "sub_test" {
					t.Fatal("verification was not authenticated")
				}
				status, data := http.StatusOK, map[string]string{"challenge": input.Challenge}
				if result == "wrong_challenge" {
					data["challenge"] = "wrong"
				}
				if result == "oversized" {
					data["padding"] = strings.Repeat("x", 4097)
				}
				if result == "redirect" {
					status = http.StatusFound
				}
				if result == "unavailable" {
					status = http.StatusServiceUnavailable
				}
				response, _ := json.Marshal(data)
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(response))}, nil
			})}
			err := verifyMCPEventCallback(context.Background(), client, "https://receiver.example/callback", "sub_test", eventTestSecret)
			if (err == nil) != (result == "success") {
				t.Fatalf("verification result = %v", err)
			}
		})
	}
}

func TestMCPEventWebhookLimitsAndKeyRotation(t *testing.T) {
	if _, err := mcpWebhookRequest(context.Background(), "https://receiver.example/", "sub_test", "evt_test", eventTestSecret, "", make([]byte, mcpEventMaxBytes+1), time.Now()); err == nil {
		t.Fatal("accepted an oversized event")
	}
	previous := "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	req, err := mcpWebhookRequest(context.Background(), "https://receiver.example/", "sub_test", "evt_test", eventTestSecret, previous, []byte("{}"), time.Unix(1700000000, 0))
	if err != nil || len(strings.Fields(req.Header.Get("webhook-signature"))) != 2 {
		t.Fatal("rotation must sign with both keys")
	}
}
