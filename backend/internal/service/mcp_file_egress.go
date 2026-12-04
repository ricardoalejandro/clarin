package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/naperu/clarin/internal/domain"
)

const MCPFileWorkerSocket = "/run/clarin-mcp-fetch/worker.sock"

// The worker shares only a Unix socket with the backend. Its separate network
// has no application services, host ports, credentials or session volumes.
type mcpEgressError struct {
	Stage  string `json:"stage"`
	Class  string `json:"class"`
	Status int    `json:"status"`
}

func mcpEgressClient(socket string) *http.Client {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	return &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", socket)
			},
			DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 8192,
		},
	}
}

func downloadViaMCPEgress(ctx context.Context, u *url.URL, socket string) (MCPFileDownload, error) {
	unavailable := &mcpFileFailure{stage: "egress", class: "unavailable"}
	// A POST body keeps the signed URL out of request lines and access logs.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://worker/file", strings.NewReader(u.String()))
	if err != nil {
		return MCPFileDownload{}, unavailable
	}
	resp, err := mcpEgressClient(socket).Do(req)
	if err != nil {
		return MCPFileDownload{}, unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var problem mcpEgressError
		if json.NewDecoder(io.LimitReader(resp.Body, 512)).Decode(&problem) == nil && validMCPEgressError(problem) {
			return MCPFileDownload{}, &mcpFileFailure{stage: problem.Stage, class: problem.Class, status: problem.Status}
		}
	}
	if resp.StatusCode != http.StatusOK {
		return MCPFileDownload{}, unavailable
	}
	return readMCPFileResponse(resp)
}

func validMCPEgressError(p mcpEgressError) bool {
	if p.Status < 0 || p.Status > 599 {
		return false
	}
	switch p.Stage {
	case "url":
		return p.Class == "invalid_url" || p.Class == "invalid_request"
	case "origin":
		return p.Class == "not_allowed"
	case "http":
		return p.Class == "status"
	case "size":
		return p.Class == "too_large"
	case "body":
		if p.Class == "empty" || p.Class == "content_encoding" {
			return true
		}
		fallthrough
	case "connect":
		switch p.Class {
		case "canceled", "timeout", "dns", "tls", "address_blocked", "transport":
			return true
		}
	}
	return false
}

func mcpFileWorkerHandler(fetch func(context.Context, *url.URL) (MCPFileDownload, error)) http.Handler {
	slots := make(chan struct{}, 2)
	handler := http.NewServeMux()
	handler.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler.HandleFunc("POST /file", func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// Authorization happens in the backend, but public network checks must
		// always run here, on the machine that actually resolves and dials.
		u, err := mcpFileOrigin(string(raw), domain.MCPFilePolicy{Mode: domain.MCPFileModeTrusted}, nil)
		var file MCPFileDownload
		if err == nil {
			file, err = fetch(r.Context(), u)
		}
		if err != nil {
			var failure *mcpFileFailure
			if !errors.As(err, &failure) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(mcpEgressError{failure.stage, failure.class, failure.status})
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if file.ContentType != "" {
			w.Header().Set("Content-Type", file.ContentType)
		}
		if file.Filename != "" {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename}))
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
		_, _ = w.Write(file.Data)
	})
	return handler
}

func MCPFileWorkerHealthy(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://worker/health", nil)
	if err != nil {
		return false
	}
	resp, err := mcpEgressClient(MCPFileWorkerSocket).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}

func ServeMCPFileWorker(ctx context.Context) error {
	const socket = MCPFileWorkerSocket
	if info, err := os.Lstat(socket); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("unexpected file in worker socket directory")
		}
		c, dialErr := net.DialTimeout("unix", socket, time.Second)
		if dialErr == nil {
			c.Close()
			return errors.New("file worker is already running")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return dialErr
		}
		if err = os.Remove(socket); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(socket, 0660); err != nil {
		return err
	}
	server := &http.Server{Handler: mcpFileWorkerHandler(fetchMCPFile), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0)}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
