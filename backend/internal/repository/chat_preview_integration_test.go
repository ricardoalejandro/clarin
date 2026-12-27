package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestInboxMediaPreview(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	r := NewRepositories(pool).Chat
	account, device := privatePeerFixture(t, pool)
	other, remote := privatePeerFixture(t, pool)
	direct, err := r.GetOrCreate(ctx, account, device, "7101@lid", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := r.GetOrCreate(ctx, other, remote, "7101@lid", "Foreign")
	if err != nil {
		t.Fatal(err)
	}
	load := func() *domain.Chat {
		t.Helper()
		filter := domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, Search: "Synthetic", Limit: 1}
		rows, total, err := r.GetByAccountIDWithFilters(ctx, account, filter)
		if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != direct.ID {
			t.Fatalf("load page: total=%d rows=%d err=%v", total, len(rows), err)
		}
		if err = r.HydrateGroups(ctx, account, append(rows, foreign)); err != nil {
			t.Fatal(err)
		}
		chat := rows[0]
		if chat.LastMessageFromName != nil || chat.LastMessageFromMe != nil || foreign.LastMessageType != "" {
			t.Fatal("private author or cross-account preview leaked")
		}
		return chat
	}
	if empty := load(); empty.LastMessageType != "" || empty.LastMessageAt != nil {
		t.Fatal("empty chat acquired an invented preview")
	}
	at := time.Now().UTC().Truncate(time.Second)
	for i, tc := range []struct {
		kind, body, wantKind, wantBody string
		voice, once, revoked           bool
	}{
		{"image", "", "image", "", false, false, false},
		{"sticker", "", "sticker", "", false, false, false},
		{"document", "", "document", "", false, false, false},
		{"video", "Caption", "video", "Caption", false, false, false},
		{"audio", "Voice placeholder", "voice", "", true, false, false},
		{"audio", "", "audio", "", false, false, false},
		{"image", "Private", "image", "", false, true, false},
		{"text", "Deleted", "revoked", "", false, false, true},
		{"text", "[image]", "text", "[image]", false, false, false},
	} {
		stamp := at.Add(time.Duration(i) * time.Second)
		integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,message_type,body,from_name,
			is_from_me,audio_ptt,is_view_once,is_revoked,timestamp)
			VALUES($1,$2,$3,$4,$5,$6,'Private author',TRUE,$7,$8,$9,$10)`, account, device, direct.ID,
			uuid.NewString(), tc.kind, tc.body, tc.voice, tc.once, tc.revoked, stamp)
		if tc.kind == "document" {
			if err := r.UpdateLastMessage(ctx, account, direct.ID, "[document]", stamp, false); err != nil {
				t.Fatal(err)
			}
		}
		got := load()
		if got.LastMessageType != tc.wantKind || got.LastMessageAt == nil || !got.LastMessageAt.Equal(stamp) {
			t.Fatalf("case %d: unexpected kind or timestamp: %q", i, got.LastMessageType)
		}
		var preview string
		if got.LastMessage != nil {
			preview = *got.LastMessage
		}
		if preview != tc.wantBody {
			t.Fatalf("case %d: caption lost or hidden data exposed", i)
		}
	}
	// Legacy histories may have a MIME type but no activity date or message kind.
	integrityExec(t, pool, `INSERT INTO messages(account_id,device_id,chat_id,message_id,media_mimetype,timestamp)
		VALUES($1,$2,$3,'legacy','application/pdf',$4)`, account, device, direct.ID, at.Add(time.Hour))
	integrityExec(t, pool, `UPDATE chats SET last_message_at=NULL,last_message=NULL WHERE account_id=$1 AND id=$2`, account, direct.ID)
	if got := load(); got.LastMessageType != "document" || got.LastMessageAt != nil {
		t.Fatal("missing legacy type or changed pagination date")
	}
}

func TestInboxGroupPreviewUsesLatestVisibleAuthorAndKind(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	r := NewRepositories(pool).Chat
	f := conversationActionTree(t, pool)
	at := time.Now().UTC()
	image, echo := uuid.New(), uuid.New()
	conversationActionMessage(t, pool, f, f.root, uuid.New(), "old", at)
	conversationActionMessage(t, pool, f, f.alias, image, "image", at.Add(time.Second))
	conversationActionMessage(t, pool, f, f.root, echo, "echo", at.Add(2*time.Second))
	integrityExec(t, pool, `UPDATE messages SET message_type='image',body=NULL,from_name='María' WHERE account_id=$1 AND id=$2`, f.account, image)
	integrityExec(t, pool, `INSERT INTO whatsapp_message_aliases(account_id,alias_message_id,canonical_message_id)
		VALUES($1,$2,$3)`, f.account, echo, image)
	group := &domain.ChatGroup{Subject: "Group", Kind: "group", MembershipStatus: "member"}
	if err := r.SaveGroup(ctx, f.account, f.root, group, nil); err != nil {
		t.Fatal(err)
	}
	row, err := r.GetByID(ctx, f.root)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.HydrateGroups(ctx, f.account, []*domain.Chat{row}); err != nil {
		t.Fatal(err)
	}
	if row.LastMessageType != "image" || row.LastMessage != nil || row.LastMessageFromName == nil ||
		*row.LastMessageFromName != "María" || row.LastMessageFromMe == nil || *row.LastMessageFromMe {
		t.Fatal("group preview mixed the visible media with an older author or duplicate")
	}
}
