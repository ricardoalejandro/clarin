package whatsapp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/storage"
	"github.com/naperu/clarin/pkg/config"
)

func TestStoredUploadOneBoundedGet(t *testing.T) {
	var gets, other atomic.Int32
	account := uuid.New()
	const path = "/uploads/compressed.jpg"
	test := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("location") {
			fmt.Fprint(w, "<LocationConstraint>us-east-1</LocationConstraint>")
			return
		}
		if r.Method == "DELETE" {
			w.WriteHeader(204)
			return
		}
		if r.URL.Query().Has("policy") || strings.HasSuffix(r.URL.Path, "/") {
			return
		}
		if r.Method != "GET" {
			other.Add(1)
			w.WriteHeader(405)
			return
		}
		gets.Add(1)
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("Last-Modified", "Mon, 01 Jun 2026 00:00:00 GMT")
		switch r.URL.Path {
		case "/synthetic/" + account.String() + path:
			fmt.Fprint(w, "compressed")
		case "/synthetic/" + account.String() + "/uploads/large.jpg":
			w.Header().Set("Content-Length", "104857601")
		case "/synthetic/" + account.String() + "/uploads/broken.jpg":
			w.Header().Set("Content-Length", "16")
			fmt.Fprint(w, "broken")
		default:
			w.WriteHeader(404)
		}
	}))
	defer test.Close()
	host := strings.TrimPrefix(test.URL, "http://")
	store, err := storage.New(storage.Config{Endpoint: host, Bucket: "synthetic", AccessKey: "synthetic", SecretKey: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	p := DevicePool{storage: store, cfg: &config.Config{MinioEndpoint: host, MinioBucket: "synthetic"}}
	base := "/api/media/file/" + account.String()
	data, typ, err := p.loadMediaForUpload(context.Background(), account, base+path)
	if err != nil || string(data) != "compressed" || typ != "image/webp" {
		t.Fatalf("media did not match GET: %q, %v", typ, err)
	}
	if _, _, err = p.loadMediaForUpload(context.Background(), uuid.New(), base+path); err == nil {
		t.Fatal("foreign file allowed")
	}
	if gets.Load() != 1 || other.Load() != 0 {
		t.Fatalf("expected exactly one GET; got %d GETs and %d other calls", gets.Load(), other.Load())
	}
	for _, name := range []string{"large", "broken"} {
		if data, _, err = p.loadMediaForUpload(context.Background(), account, base+"/uploads/"+name+".jpg"); err == nil || data != nil {
			t.Fatal("unsafe file passed through", name)
		}
	}
}
