package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/naperu/clarin/internal/domain"
)

func TestMCPTrustedFilesRequireIsolatedWorker(t *testing.T) {
	trusted := domain.MCPFilePolicy{Mode: domain.MCPFileModeTrusted}
	const raw = "https://media.example.com/file?fixture=private"
	var problem *mcpFileFailure
	if _, err := DownloadMCPChatFile(context.Background(), raw, trusted, nil, ""); !errors.As(err, &problem) || problem.stage != "egress" {
		t.Fatal("trusted download without worker did not fail closed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("production worker uses Linux Unix sockets")
	}
	socket := filepath.Join(t.TempDir(), "w")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mcpFileWorkerHandler(func(_ context.Context, u *url.URL) (MCPFileDownload, error) {
		if u.Query().Get("fixture") != "private" {
			return MCPFileDownload{}, &mcpFileFailure{stage: "http", class: "status", status: 403}
		}
		return MCPFileDownload{Data: []byte("fixture"), ContentType: "text/plain", Filename: "á.txt"}, nil
	})}
	go server.Serve(listener)
	defer server.Close()
	got, err := DownloadMCPChatFile(context.Background(), raw, trusted, nil, socket)
	if err != nil || string(got.Data) != "fixture" || got.Filename != "á.txt" || got.ContentType != "text/plain" {
		t.Fatal("original file failed to cross isolated worker", err)
	}
	_, err = DownloadMCPChatFile(context.Background(), "https://media.example.com/file", trusted, nil, socket)
	if !errors.As(err, &problem) || problem.stage != "http" || problem.status != 403 {
		t.Fatal("upstream response lost", err)
	}
	_, err = DownloadMCPChatFile(context.Background(), raw, domain.MCPFilePolicy{Mode: domain.MCPFileModeRestricted}, nil, socket)
	if !errors.As(err, &problem) || problem.stage != "origin" {
		t.Fatal("restricted policy was not checked before worker")
	}
}
