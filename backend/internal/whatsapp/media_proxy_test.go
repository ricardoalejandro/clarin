package whatsapp

import (
	"bytes"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestWhatsAppMediaProxy(t *testing.T) {
	// net/http caches proxy environment variables on first use. Isolate the
	// process from other tests and from any proxy configured on the host.
	mode := os.Getenv("CLARIN_TEST_MEDIA_PROXY")
	if mode == "" {
		for _, scenario := range []string{"direct", "managed"} {
			t.Run(scenario, func(t *testing.T) {
				cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWhatsAppMediaProxy$")
				cmd.Env = []string{"CLARIN_TEST_MEDIA_PROXY=" + scenario}
				if scenario == "managed" {
					cmd.Env = append(cmd.Env, "HTTPS_PROXY=http://managed.invalid:8080", "NO_PROXY=local.invalid")
				}
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("proxy checks failed: %v\n%s", err, out)
				}
			})
		}
		return
	}

	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	lookup := func(host string) (*url.URL, error) {
		return whatsappMediaProxy()(&http.Request{URL: &url.URL{Scheme: "https", Host: host}})
	}
	proxy, err := lookup("cdn.invalid")
	if err != nil || (mode == "direct" && proxy != nil) ||
		(mode == "managed" && (proxy == nil || proxy.String() != "http://managed.invalid:8080")) {
		t.Fatal("media route differs from the environment")
	}
	if proxy, err = lookup("local.invalid"); err != nil || proxy != nil {
		t.Fatal("NO_PROXY ignored")
	}

	for _, prefix := range []string{"socks5:", "socks5h:", "http:", "https:", ""} {
		raw := prefix + "//tester:private@dedicated.invalid:1080"
		t.Setenv("MEDIA_SOCKS5_PROXY", raw)
		for _, host := range []string{"cdn.invalid", "local.invalid"} {
			if proxy, err = lookup(host); err != nil || proxy == nil || proxy.String() != raw {
				t.Fatalf("dedicated proxy with prefix %q lost precedence", prefix)
			}
		}
	}
	for _, raw := range []string{"socks5://tester:private@dedicated.invalid:bad", "socks5://:1080", "ftp://dedicated.invalid", "relative"} {
		t.Setenv("MEDIA_SOCKS5_PROXY", raw)
		if proxy, err = lookup("cdn.invalid"); proxy != nil || err == nil || err.Error() != "invalid MEDIA_SOCKS5_PROXY" {
			t.Fatal("invalid dedicated proxy must fail closed with a safe error")
		}
	}
	for _, value := range []string{"tester", "private", ".invalid", "://"} {
		if strings.Contains(logs.String(), value) {
			t.Fatal("proxy configuration leaked to logs")
		}
	}
}
