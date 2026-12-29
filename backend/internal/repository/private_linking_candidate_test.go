package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
)

const linkingLID = "723456789012345@lid"

func TestPrivatePeerLinkingRejectsInvalidInput(t *testing.T) {
	r := &ChatRepository{} // Invalid input must not reach PostgreSQL.
	a, d := uuid.New(), uuid.New()
	for _, jid := range []string{"", "1234", "1234:2@lid", "1234@g.us", "abc@lid", historyPeer} {
		if got, err := r.PrivateLinkingCandidate(context.Background(), a, d, historySession, jid); err != nil || got != "" {
			t.Fatalf("invalid LID reached lookup: %v", err)
		}
	}
	ctx := WithCompanionSession(context.Background(), "replaced")
	if got, err := r.PrivateLinkingCandidate(ctx, a, d, historySession, linkingLID); got != "" || !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatalf("different caller session accepted: %v", err)
	}
}

func linkingFixture(t *testing.T, p *pgxpool.Pool) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	account, device := privatePeerFixture(t, p)
	r := NewRepositories(p).Chat
	ctx := context.Background()
	if _, err := r.BindWhatsAppOwner(ctx, account, device, historyPN, historyLID, historySession); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EnsureWhatsAppIdentitySession(ctx, account, device, historySession); err != nil {
		t.Fatal(err)
	}
	contact := uuid.New()
	integrityExec(t, p, `INSERT INTO contacts(account_id,device_id,id,jid,phone,name)
 VALUES($1,$2,$3,$4,'+51 900 000 118','Patricia QA')`, account, device, contact, historyPeer)
	integrityExec(t, p, `INSERT INTO contact_aliases(account_id,contact_id,alias_type,alias_value,normalized_value)
 VALUES($1,$2,'jid',$3::text,$3::text)`, account, contact, linkingLID)
	return account, device, contact
}

func TestPrivatePeerLinkingPatricia(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	r := NewRepositories(p)
	ctx := WithCompanionSession(context.Background(), historySession)
	a, d, contact := linkingFixture(t, p)
	other, otherDevice, _ := linkingFixture(t, p)
	// The other account already knows this pair. Neither its observation nor
	// this account's durable CRM alias constitutes proof on the receiving line.
	privatePeerProof(t, p, other, otherDevice, historyPeer, linkingLID)
	hint, err := r.Chat.PrivateLinkingCandidate(ctx, a, d, historySession, linkingLID)
	if err != nil || hint != historyPeer {
		t.Fatalf("missing CRM candidate: %v", err)
	}
	privatePeerCounts(t, p, a, 1, 0, 0)
	reviewCheck(t, p, `SELECT NOT EXISTS(SELECT FROM whatsapp_peer_identity_aliases WHERE account_id=$1)
 AND NOT EXISTS(SELECT FROM whatsapp_transport_pairs WHERE account_id=$1)
 AND (SELECT count(*)=1 FROM contact_aliases WHERE account_id=$1)`, a)
	if got, err := r.Chat.PrivateLinkingCandidate(ctx, a, otherDevice, historySession, linkingLID); got != "" || !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
		t.Fatalf("foreign device accepted: %v", err)
	}

	// Model a successful independent provider check before materialization.
	now := time.Now().UTC()
	if _, err = r.Chat.ObserveWhatsAppPeersForSession(ctx, a, d, historySession, []domain.WhatsAppPeerObservation{{
		JID: linkingLID, LID: linkingLID, PN: hint, Source: "user_info", ObservedAt: &now, ReceivedAt: now,
	}}); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Chat.PrivateLinkingCandidate(ctx, a, d, historySession, linkingLID); err != nil || got != "" {
		t.Fatalf("known pair would be queried again: %v", err)
	}
	live, err := r.Chat.GetOrCreateFromMessage(ctx, a, d, linkingLID, "Perfil QA")
	if err != nil || live == nil || live.ContactID == nil || *live.ContactID != contact || live.IdentityPending {
		t.Fatalf("verified live LID did not reuse existing contact: %v", err)
	}
	from, body, kind := historyPeer, "Synthetic inbound", "text"
	msg := domain.Message{AccountID: a, DeviceID: &d, ChatID: live.ID, MessageID: "qa-linking-replay",
		FromJID: &from, InboundLID: linkingLID, Body: &body, MessageType: &kind, Timestamp: time.Now().UTC().Truncate(time.Second)}
	if err = r.Message.Create(ctx, &msg); err != nil {
		t.Fatal(err)
	}
	historical, err := r.Chat.GetOrCreate(ctx, a, d, historyPeer, "")
	if err != nil || historical == nil || historical.ID != live.ID || historical.ContactID == nil || *historical.ContactID != contact {
		t.Fatalf("historical PN split the conversation: %v", err)
	}
	replay := msg
	replay.ID, replay.ChatID, replay.InboundLID = uuid.Nil, historical.ID, ""
	replay.Sender = &domain.MessageSender{Origin: "history"}
	if err = r.Message.Create(ctx, &replay); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected a suppressed provider replay, got %v", err)
	}
	reviewCheck(t, p, `SELECT count(*)=1 AND bool_and(id=$2 AND chat_id=$3 AND wa_inbound_lid IS NOT DISTINCT FROM $4::text)
 FROM messages WHERE account_id=$1`, a, msg.ID, live.ID, linkingLID)
	reviewCheck(t, p, `SELECT name='Patricia QA' FROM contacts WHERE account_id=$1 AND id=$2`, a, contact)
	privatePeerCounts(t, p, a, 1, 1, 0)
	privatePeerCounts(t, p, other, 1, 0, 0)
}

func TestPrivatePeerLinkingConflicts(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	r := NewRepositories(p).Chat
	for _, tc := range []struct{ name, change string }{
		{"missing alias", `DELETE FROM contact_aliases WHERE account_id=$1`},
		{"mismatched phone", `UPDATE contacts SET phone='51900000119' WHERE account_id=$1`},
		{"other contact", `INSERT INTO contacts(account_id,jid,phone) VALUES($1,'another@test.invalid','900000118')`},
		{"other LID", `INSERT INTO contacts(account_id,jid) SELECT account_id,normalized_value FROM contact_aliases WHERE account_id=$1`},
		{"secondary number", `WITH inserted AS (INSERT INTO contacts(account_id,jid) VALUES($1,'another@test.invalid') RETURNING id)
 INSERT INTO contact_phones(contact_id,phone) SELECT id,'900 000 118' FROM inserted`},
		{"conflicting PN alias", `WITH inserted AS (INSERT INTO contacts(account_id,jid) VALUES($1,'another@test.invalid') RETURNING id)
 INSERT INTO contact_aliases(account_id,contact_id,alias_type,alias_value,normalized_value)
 SELECT $1,id,'phone','51900000118','51900000118' FROM inserted`},
		{"existing LID route", `INSERT INTO chats(account_id,contact_id,device_id,jid,channel_key)
 SELECT c.account_id,c.id,c.device_id,a.normalized_value,clarin_device_chat_channel(c.account_id,c.device_id)
 FROM contacts c JOIN contact_aliases a ON a.account_id=c.account_id AND a.contact_id=c.id WHERE c.account_id=$1`},
		{"different transport pair", `INSERT INTO whatsapp_transport_pairs(account_id,device_id,session_generation,pn_jid,lid_jid)
 SELECT account_id,device_id,session_generation,'51900000118@s.whatsapp.net','12345@lid' FROM whatsapp_identity_scopes WHERE account_id=$1`},
		{"contact blocked", `UPDATE contacts SET do_not_contact=true WHERE account_id=$1`},
		{"blocked opportunity", `INSERT INTO leads(account_id,contact_id,jid,title,is_blocked)
 SELECT account_id,id,jid,'QA',true FROM contacts WHERE account_id=$1`},
		{"suppressed LID", `INSERT INTO contact_suppressions(account_id,identity_type,normalized_value)
 SELECT account_id,'jid',normalized_value FROM contact_aliases WHERE account_id=$1`},
		{"suppressed local phone without contact", `INSERT INTO contact_suppressions(account_id,identity_type,normalized_value)
 VALUES($1,'phone','900000118')`},
		{"review conflict", `INSERT INTO contact_review_decisions(account_id,first_id,second_id,evidence,decision,actor_id)
 SELECT account_id,id,id,'qa','conflict',gen_random_uuid() FROM contacts WHERE account_id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, d, _ := linkingFixture(t, p)
			integrityExec(t, p, tc.change, a)
			if got, err := r.PrivateLinkingCandidate(context.Background(), a, d, historySession, linkingLID); err != nil || got != "" {
				t.Fatalf("unsafe lookup: %v", err)
			}
		})
	}
}

func TestPrivatePeerLinkingStaleSession(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	a, d, _ := linkingFixture(t, p)
	r := NewRepositories(p).Chat
	ctx := context.Background()
	if _, err := r.EnsureWhatsAppIdentitySession(ctx, a, d, "replacement"); err != nil {
		t.Fatal(err)
	}
	// Old fingerprint no longer owns the scope. The new scope has no matching epoch yet.
	for _, fingerprint := range []string{historySession, "replacement"} {
		if got, err := r.PrivateLinkingCandidate(ctx, a, d, fingerprint, linkingLID); got != "" || !errors.Is(err, ErrWhatsAppIdentitySessionChanged) {
			t.Fatalf("stale owner/session accepted: %v", err)
		}
	}
}
