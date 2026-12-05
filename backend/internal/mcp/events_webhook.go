package mcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/naperu/clarin/internal/whatsappcloud"
	"golang.org/x/crypto/hkdf"
)

const mcpEventMaxBytes = 256 << 10
const mcpEventCallbackTimeout = 10 * time.Second

// Callback errors deliberately contain categories only. A subscriber-selected
// server must never turn this endpoint into an HTTP response/credential oracle.
type mcpCallbackError struct{ reason string }

func (e *mcpCallbackError) Error() string { return "MCP callback " + e.reason }

func mcpCallbackURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Hostname(), "%") {
		return nil, errors.New("callback must be an absolute HTTPS URL without userinfo or fragment")
	}
	if port := u.Port(); port != "" {
		v, e := strconv.Atoi(port)
		if e != nil || v < 1 || v > 65535 {
			return nil, errors.New("invalid callback port")
		}
	}
	return u, nil
}

var mcpNonPublicNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("fec0::/10"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func mcpPublicCallbackAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, block := range mcpNonPublicNetworks {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

// Resolve at the actual connection boundary and dial that exact validated IP.
// TLS continues to authenticate the URL hostname. No ambient proxy, redirect,
// keep-alive connection, or alternate DNS lookup can bypass this check.
func mcpEventHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true, DisableCompression: true,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		MaxResponseHeaderBytes: 16 << 10,
		TLSHandshakeTimeout:    5 * time.Second, ResponseHeaderTimeout: mcpEventCallbackTimeout,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || strings.Contains(host, "%") {
				return nil, &mcpCallbackError{"connection_refused"}
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(addresses) == 0 {
				return nil, &mcpCallbackError{"connection_refused"}
			}
			for _, ip := range addresses {
				if !mcpPublicCallbackAddress(ip) {
					return nil, &mcpCallbackError{"connection_refused"}
				}
			}
			dialer := &net.Dialer{Timeout: 5 * time.Second}
			for _, ip := range addresses {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}
				if ctx.Err() != nil {
					break
				}
			}
			return nil, &mcpCallbackError{"connection_refused"}
		},
	}
	return &http.Client{Transport: transport, Timeout: mcpEventCallbackTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func mcpSigningKey(secret string) ([]byte, error) {
	raw, ok := strings.CutPrefix(secret, "whsec_")
	if !ok || len(raw) > 88 || strings.ContainsAny(raw, " \r\n\t") {
		return nil, errors.New("invalid webhook signing secret")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(raw)
	if err != nil {
		key, err = base64.RawStdEncoding.Strict().DecodeString(raw)
	}
	if err != nil || len(key) < 24 || len(key) > 64 {
		return nil, errors.New("invalid webhook signing secret")
	}
	return key, nil
}

func mcpWebhookSignature(secret, id, timestamp string, body []byte) (string, error) {
	key, err := mcpSigningKey(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + "." + timestamp + "."))
	_, _ = mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

func sealMCPEventSecret(master, subscription, secret string) (string, error) {
	cipher, err := mcpEventSecretCipher(master)
	if err != nil {
		return "", err
	}
	sealed, err := cipher.Seal(secret, []byte(subscription))
	if err != nil {
		return "", errors.New("could not protect webhook secret")
	}
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func openMCPEventSecret(master, subscription, ciphertext string) (string, error) {
	cipher, err := mcpEventSecretCipher(master)
	if err != nil {
		return "", err
	}
	sealed, err := base64.RawStdEncoding.Strict().DecodeString(ciphertext)
	if err != nil {
		return "", errors.New("invalid protected webhook secret")
	}
	return cipher.Open(sealed, []byte(subscription))
}

func mcpEventSecretCipher(master string) (*whatsappcloud.TokenCipher, error) {
	if len(master) < 32 {
		return nil, errors.New("webhook secret protection unavailable")
	}
	key := make([]byte, 32)
	reader := hkdf.New(sha256.New, []byte(master), []byte("clarin-mcp-events-v1"), []byte("webhook-secret-encryption"))
	if _, err := io.ReadFull(reader, key); err != nil {
		return nil, errors.New("webhook secret protection unavailable")
	}
	return whatsappcloud.NewTokenCipher(base64.StdEncoding.EncodeToString(key))
}

func mcpWebhookRequest(ctx context.Context, callback, subscription, id, secret, previousSecret string, body []byte, now time.Time) (*http.Request, error) {
	if len(body) > mcpEventMaxBytes {
		return nil, errors.New("event exceeds 256 KiB")
	}
	if _, err := mcpCallbackURL(callback); err != nil {
		return nil, err
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	signature, err := mcpWebhookSignature(secret, id, timestamp, body)
	if err != nil {
		return nil, err
	}
	if previousSecret != "" {
		oldSignature, err := mcpWebhookSignature(previousSecret, id, timestamp, body)
		if err != nil {
			return nil, err
		}
		signature += " " + oldSignature
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, callback, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid webhook request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", timestamp)
	req.Header.Set("webhook-signature", signature)
	req.Header.Set("X-MCP-Subscription-Id", subscription)
	return req, nil
}

func mcpCallbackFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	var callbackErr *mcpCallbackError
	if errors.As(err, &callbackErr) {
		return callbackErr.reason
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return "tls_error"
	}
	return "connection_refused"
}

func verifyMCPEventCallback(ctx context.Context, client *http.Client, callback, subscription, secret string) error {
	challengeBytes := make([]byte, 32)
	if _, err := rand.Read(challengeBytes); err != nil {
		return &mcpCallbackError{"challenge_failed"}
	}
	challenge := base64.RawURLEncoding.EncodeToString(challengeBytes)
	body, _ := json.Marshal(map[string]string{"type": "verification", "challenge": challenge})
	id := "verification_" + base64.RawURLEncoding.EncodeToString(challengeBytes[:16])
	req, err := mcpWebhookRequest(ctx, callback, subscription, id, secret, "", body, time.Now())
	if err != nil {
		return &mcpCallbackError{"challenge_failed"}
	}
	response, err := client.Do(req)
	if err != nil {
		return &mcpCallbackError{mcpCallbackFailure(err)}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &mcpCallbackError{"challenge_failed"}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(data) > 4096 {
		return &mcpCallbackError{"challenge_failed"}
	}
	var answer struct {
		Challenge string `json:"challenge"`
	}
	if json.Unmarshal(data, &answer) != nil || subtle.ConstantTimeCompare([]byte(challenge), []byte(answer.Challenge)) != 1 {
		return &mcpCallbackError{"challenge_failed"}
	}
	return nil
}
