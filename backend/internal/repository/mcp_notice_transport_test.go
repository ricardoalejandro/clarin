package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/naperu/clarin/internal/domain"
)

func TestMCPNoticeTransportBindsApprovedIntent(t *testing.T) {
	n := &noticeDispatch{
		NoticeID: uuid.New(), RecipientID: uuid.New(), Key: uuid.New(),
		Phone: "+12025550123", Body: "Mensaje de prueba",
	}
	ctx := context.WithValue(context.Background(), noticeDispatchKey{}, n)
	if err := n.checkText(ctx, n.Key, n.Body, nil); err != nil {
		t.Fatal(err)
	}
	id, recipient := n.sendIDs()
	if id == nil || recipient == nil || *id != n.NoticeID || *recipient != n.RecipientID {
		t.Fatal("notice identifiers lost")
	}
	if id, recipient := noticeFromContext(context.Background()).sendIDs(); id != nil || recipient != nil {
		t.Fatal("ordinary send acquired notice credentials")
	}
	// Invalid intents must fail before any database or WhatsApp access.
	r := &Repositories{}
	p := MCPChatActor{}
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		key     uuid.UUID
		body    string
		replies []uuid.UUID
	}{
		{"new key", ctx, uuid.New(), n.Body, nil},
		{"changed text", ctx, n.Key, n.Body + " ", nil},
		{"quote", ctx, n.Key, n.Body, []uuid.UUID{uuid.New()}},
		{"attachment", domain.WithMCPChatFile(ctx, domain.MCPChatFile{}), n.Key, n.Body, nil},
		{"event", context.WithValue(ctx, mcpEventReplyKey{}, mcpEventReply{eventID: "evt_qa"}), n.Key, n.Body, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chat := uuid.New()
			if _, err := r.MCPFindSend(tc.ctx, p, chat, tc.key, tc.body, tc.replies...); !errors.Is(err, ErrMCPSendConflict) {
				t.Fatal("unsafe lookup", err)
			}
			if _, err := r.MCPAdmitSend(tc.ctx, p, MCPSendTarget{}, uuid.New(), chat, tc.key, tc.body, false, tc.replies...); !errors.Is(err, ErrMCPSendConflict) {
				t.Fatal("unsafe reservation", err)
			}
		})
	}
	if _, err := r.MCPRecordedPhoneTarget(ctx, p, n.Key, "+12025550124"); !errors.Is(err, ErrMCPSendConflict) {
		t.Fatal("other recipient allowed", err)
	}
	if _, err := r.MCPRecordedPhoneTarget(ctx, p, uuid.New(), n.Phone); !errors.Is(err, ErrMCPSendConflict) {
		t.Fatal("other key allowed", err)
	}
	if _, err := r.MCPOpenVerifiedPhone(ctx, p, MCPSendTarget{}, "12025550124@s.whatsapp.net", n.Phone[1:]); !errors.Is(err, ErrMCPSendConflict) {
		t.Fatal("changed route allowed", err)
	}
	for _, jid := range []string{"12025550123@s.whatsapp.net", "12025550124@s.whatsapp.net", "12025550123@g.us", "2025550123@s.whatsapp.net"} {
		err := n.checkPeer(ctx, nil, p.Account, MCPSendTarget{JID: jid}, true)
		if (jid == "12025550123@s.whatsapp.net") != (err == nil) {
			t.Fatal("incorrect phone binding", err)
		}
	}
}

func TestMCPNoticeTransportScopedLIDIntegration(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := f.line(t, nil, "12025550100")
	n := &noticeDispatch{Phone: "+12025550123"}
	target := MCPSendTarget{JID: "88@lid", DeviceID: line.device, Fingerprint: line.epoch.String()}
	check := func(account uuid.UUID, route MCPSendTarget, want bool) {
		t.Helper()
		err := n.checkPeer(f.ctx, f.db, account, route, true)
		if (want && err != nil) || (!want && !errors.Is(err, errMCPSenderChanged)) {
			t.Fatalf("expected authorized=%t, got %v", want, err)
		}
	}
	check(line.actor.Account, target, false)
	f.exec(t, `INSERT INTO whatsapp_identity_scopes(account_id,device_id,session_fingerprint,session_generation)
		VALUES($1,$2,$3,2)`, line.actor.Account, line.device, target.Fingerprint)
	// Establish a LID-only history before the phone mapping arrives.
	chat := f.chat(t, line, target.JID, "Prueba")
	f.exec(t, `INSERT INTO whatsapp_peer_identity_aliases(account_id,device_id,pn_jid,lid_jid,source,source_priority,received_at,session_generation)
		VALUES($1,$2,'12025550123@s.whatsapp.net',$3,'provider',1,NOW(),2)`, line.actor.Account, line.device, target.JID)
	check(line.actor.Account, target, true)
	t.Run("notice yields to a concurrent contact update before reservation", func(t *testing.T) {
		tx, err := f.db.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(f.ctx)
		if _, err := tx.Exec(f.ctx, `SELECT ct.id FROM contacts ct JOIN chats c ON ct.account_id=c.account_id AND c.contact_id=ct.id
            WHERE c.account_id=$1 AND c.id=$2 FOR UPDATE OF ct`, line.actor.Account, chat); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
		defer cancel()
		err = n.checkContact(ctx, f.db, line.actor.Account, chat, target.JID)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "55P03" {
			t.Fatalf("expected a nonblocking lock conflict, got %v", err)
		}
	})
	t.Run("a durable phone suppression applies to the LID even without a contact reference", func(t *testing.T) {
		const suppress = `INSERT INTO contact_suppressions(account_id,identity_type,normalized_value)
			VALUES($1,'phone','12025550123')`
		foreign := f.line(t, nil, "12025550199")
		f.exec(t, suppress, foreign.actor.Account)
		if err := n.checkContact(f.ctx, f.db, line.actor.Account, chat, target.JID); err != nil {
			t.Fatal("foreign opt-out affected current recipient", err)
		}
		f.exec(t, suppress, line.actor.Account)
		var blocked *MCPSendUnavailable
		if err := n.checkContact(f.ctx, f.db, line.actor.Account, chat, target.JID); !errors.As(err, &blocked) || errors.Is(err, errMCPSenderChanged) {
			t.Fatal("local durable opt-out ignored", err)
		}
		f.exec(t, `UPDATE contact_suppressions SET active=false WHERE account_id=$1`, line.actor.Account)
		if err := n.checkContact(f.ctx, f.db, line.actor.Account, chat, target.JID); err != nil {
			t.Fatal("released opt-out still blocking", err)
		}
	})
	check(uuid.New(), target, false)
	other := target
	other.DeviceID = uuid.New()
	check(line.actor.Account, other, false)
	other = target
	other.Fingerprint = "stale"
	check(line.actor.Account, other, false)
	n.Phone = "+12025550124"
	check(line.actor.Account, target, false)
	n.Phone = "+12025550123"
	f.exec(t, `UPDATE whatsapp_identity_scopes SET session_generation=3 WHERE account_id=$1 AND device_id=$2`, line.actor.Account, line.device)
	check(line.actor.Account, target, false)
}
