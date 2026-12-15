package repository

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"testing"
)

func TestOwnerDeliveryBinding(t *testing.T) {
	actor := MCPChatActor{Account: uuid.New(), Client: uuid.New(), User: uuid.New(), Session: uuid.New()}
	n := &noticeDispatch{RecipientID: uuid.New(), Key: uuid.New(), Phone: "+12025550100", owner: &ownerDelivery{actor: actor, fileID: "card", name: "card.png", mime: "image/png"}}
	file := domain.MCPChatFile{ID: "card", Name: "card.png", MIME: "image/png", DownloadURL: "https://files.example.invalid/one"}
	ctx := context.WithValue(context.Background(), noticeDispatchKey{}, n)
	if a, b := n.sendIDs(); a != nil || b != nil || *n.ownerID() != n.RecipientID {
		t.Fatal("inconsistent delivery partition")
	}
	if n.checkTransport(ctx) == nil {
		t.Fatal("missing native attachment")
	}
	original := domain.WithMCPChatFile(ctx, file)
	if err := n.checkText(original, n.Key, "", nil); err != nil {
		t.Fatal(err)
	}
	if n.checkText(original, n.Key, "changed", nil) == nil || n.checkText(original, n.Key, "", []uuid.UUID{uuid.New()}) == nil || n.checkText(original, uuid.New(), "", nil) == nil {
		t.Fatal("changed delivery accepted")
	}
	if n.checkTransport(context.WithValue(original, mcpEventReplyKey{}, mcpEventReply{eventID: "evt_test"})) == nil {
		t.Fatal("mixed delivery")
	}
	other := actor
	other.Account = uuid.New()
	if !errors.Is(n.validate(original, nil, other, true), errNoticeDenied) {
		t.Fatal("other account")
	}
	file.DownloadURL = ""
	staged := domain.WithMCPChatFile(ctx, file.WithContent([]byte("bytes")))
	if err := n.checkTransport(staged); err != nil {
		t.Fatal("staging removed the file binding", err)
	}
	for _, change := range []func(*domain.MCPChatFile){
		func(f *domain.MCPChatFile) { f.ID = "other" },
		func(f *domain.MCPChatFile) { f.Name = "new.png" },
		func(f *domain.MCPChatFile) { f.AsDocument = true },
		func(f *domain.MCPChatFile) { f.MIME = "text/plain" },
	} {
		bad := file
		change(&bad)
		if n.checkTransport(domain.WithMCPChatFile(ctx, bad)) == nil {
			t.Fatal("owner file changed")
		}
	}
	n.NoticeID = uuid.New()
	if n.checkTransport(staged) == nil {
		t.Fatal("mixed owner and notice")
	}
}
