package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestOpenUsernameChat(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	ctx := context.Background()
	chats := NewRepositories(pool).Chat
	profiles := NewContactProfileRepository(pool)
	const username, lid = "Persona.Prueba", "987654321012345@lid"
	const stale, current = "username-session-old", "username-session-current"
	account, device := privatePeerFixture(t, pool)
	other, second := privatePeerFixture(t, pool)

	bind := func(a, d uuid.UUID, session string) int64 {
		t.Helper()
		if _, err := chats.BindWhatsAppOwner(ctx, a, d, "51900000002@s.whatsapp.net", "7002@lid", session); err != nil {
			t.Fatal(err)
		}
		generation, err := chats.EnsureWhatsAppIdentitySession(ctx, a, d, session)
		if err != nil {
			t.Fatal(err)
		}
		return generation
	}
	previous := bind(account, device, stale)
	if bind(account, device, current) <= previous {
		t.Fatal("expected a new WhatsApp session generation")
	}
	bind(other, second, current)

	manual := func(a uuid.UUID, name string) *domain.Contact {
		t.Helper()
		jid := "manual_" + uuid.NewString() + "@clarin.contact"
		contact, err := profiles.CreateManual(ctx, a, jid, "", ContactProfilePatch{
			WhatsAppUsernameSet: true, WhatsAppUsername: username,
			NameSet: true, Name: &name, CustomNameSet: true, CustomName: &name,
		}, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if contact.JID != jid || contact.WhatsAppUsername != username || contact.Phone != nil ||
			contact.CustomName == nil || *contact.CustomName != name {
			t.Fatal("manual contact did not preserve the declared username without a phone")
		}
		return contact
	}
	selected := manual(account, "First contact")
	foreign := manual(other, "Other account")

	reject := func(d uuid.UUID, session, handle string, id uuid.UUID, want error) {
		t.Helper()
		got, err := chats.OpenUsernameChat(ctx, account, d, lid, session, handle, &id)
		if got != nil || !errors.Is(err, want) {
			t.Fatalf("expected no chat and %v, got chat=%t err=%v", want, got != nil, err)
		}
	}
	reject(device, stale, username, selected.ID, ErrWhatsAppIdentitySessionChanged)
	reject(second, current, username, selected.ID, ErrWhatsAppIdentitySessionChanged)
	reject(device, current, username, foreign.ID, ErrContactIdentityConflict)
	reject(device, current, "Different.Alias", selected.ID, ErrContactIdentityConflict)
	if err := chats.CheckUsernameContact(ctx, account, selected.ID, "persona.prueba"); err != nil {
		t.Fatal(err)
	}
	integrityExec(t, pool, `UPDATE contacts SET do_not_contact=true WHERE account_id=$1 AND id=$2`, account, selected.ID)
	if err := chats.CheckUsernameContact(ctx, account, selected.ID, username); !errors.Is(err, ErrUsernameContactBlocked) {
		t.Fatal("a blocked contact was eligible for a lookup")
	}
	reject(device, current, username, selected.ID, ErrUsernameContactBlocked)
	integrityExec(t, pool, `UPDATE contacts SET do_not_contact=false WHERE account_id=$1 AND id=$2`, account, selected.ID)
	integrityExec(t, pool, `INSERT INTO contact_phones (contact_id,phone) VALUES($1,'51911111111')`, selected.ID)
	reject(device, current, username, selected.ID, ErrContactIdentityConflict)
	integrityExec(t, pool, `DELETE FROM contact_phones WHERE contact_id=$1`, selected.ID)
	privatePeerCounts(t, pool, account, 1, 0, 0)
	privatePeerCounts(t, pool, other, 1, 0, 0)

	open := func(c *domain.Contact, d uuid.UUID) uuid.UUID {
		t.Helper()
		chat, err := chats.OpenUsernameChat(ctx, c.AccountID, d, lid, current, "persona.prueba", &c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if chat == nil || chat.ID == uuid.Nil || chat.AccountID != c.AccountID || chat.DeviceID == nil || *chat.DeviceID != d ||
			chat.ContactID == nil || *chat.ContactID != c.ID || chat.ContactCreated || chat.JID != lid || chat.ContactPhone != nil {
			t.Fatal("expected a private LID chat for the selected account, device and contact without a phone")
		}
		stored, err := profiles.Get(ctx, c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.JID != lid || stored.DeviceID == nil || *stored.DeviceID != d || stored.Phone != nil || len(stored.ExtraPhones) != 0 ||
			stored.CustomName == nil || *stored.CustomName != *c.CustomName || stored.WhatsAppUsername != username {
			t.Fatal("binding the LID changed CRM data or manufactured a phone number")
		}
		return chat.ID
	}
	first := open(selected, device)
	// A retry after linking must re-check the declared handle and CRM block
	// even when a canonical chat is already an exact transport match.
	reject(device, current, "Changed.Alias", selected.ID, ErrContactIdentityConflict)
	integrityExec(t, pool, `UPDATE contacts SET do_not_contact=true WHERE account_id=$1 AND id=$2`, account, selected.ID)
	reject(device, current, username, selected.ID, ErrUsernameContactBlocked)
	integrityExec(t, pool, `UPDATE contacts SET do_not_contact=false WHERE account_id=$1 AND id=$2`, account, selected.ID)
	const unrelated = "987654321012347@lid"
	if bad, err := chats.OpenUsernameChat(ctx, account, device, unrelated, current, username, &selected.ID); bad != nil || !errors.Is(err, ErrContactIdentityConflict) {
		t.Fatalf("a different LID replaced the selected parent: %v", err)
	}
	duplicate := manual(account, "Same declared username")
	reject(device, current, username, duplicate.ID, ErrContactIdentityConflict)
	unchanged, err := profiles.Get(ctx, account, duplicate.ID)
	if err != nil || unchanged.JID != duplicate.JID || unchanged.DeviceID != nil {
		t.Fatalf("conflict modified the unlinked contact: %v", err)
	}
	if open(selected, device) != first {
		t.Fatal("retry did not reuse the original chat")
	}
	if open(foreign, second) == first {
		t.Fatal("same LID reused another account's chat")
	}
	privatePeerCounts(t, pool, account, 2, 1, 0)
	privatePeerCounts(t, pool, other, 1, 1, 0)

	t.Run("observed handles stay inside the active account and generation", func(t *testing.T) {
		now := time.Now().UTC()
		observation := domain.WhatsAppPeerObservation{JID: lid, LID: lid, Source: "usync_check", ObservedAt: &now, Fields: map[string]string{"username": "Sin_Numero"}}
		if _, err := chats.ObserveWhatsAppPeersForSession(ctx, account, device, current, []domain.WhatsAppPeerObservation{observation}); err != nil {
			t.Fatal(err)
		}
		filter := domain.ChatFilter{Provider: domain.DeviceProviderWhatsAppWeb, Limit: 10, Search: "@sin_numero"}
		rows, total, err := chats.GetByAccountIDWithFilters(ctx, account, filter)
		if err != nil || total != 1 || len(rows) != 1 || rows[0].ObservedUsername != "Sin_Numero" || rows[0].WhatsAppUsername != username || rows[0].ID != first || rows[0].ContactPhone != nil {
			t.Fatalf("chat lookup returned %d: %v", total, err)
		}
		if err = chats.HydrateContinuity(ctx, account, rows); err != nil || rows[0].BindingState == "conflict" || rows[0].BindingState == "pending" || rows[0].WhatsAppOwnerID == nil {
			t.Fatalf("fresh username chat not bound to verified line: %v %v", rows[0].BindingState, err)
		}
		if _, total, err = chats.GetByAccountIDWithFilters(ctx, other, filter); err != nil || total != 0 {
			t.Fatalf("foreign user matched: %d %v", total, err)
		}
		contacts := NewRepositories(pool).Contact
		matches, total, err := contacts.GetByAccountIDWithFilters(ctx, account, domain.ContactFilter{Search: "@Sin_N", Limit: 10})
		if err != nil || total != 1 || len(matches) != 1 || matches[0].ID != selected.ID || matches[0].ObservedUsername != "Sin_Numero" {
			t.Fatalf("contact lookup returned %d: %v", total, err)
		}
		if _, total, err = contacts.GetByAccountIDWithFilters(ctx, account, domain.ContactFilter{Search: "@SinXN", Limit: 10}); err != nil || total != 0 {
			t.Fatal("unexpected username match")
		}
		later := now.Add(time.Second)
		observation.ObservedAt = &later
		observation.Fields["username"] = ""
		if _, err = chats.ObserveWhatsAppPeersForSession(ctx, account, device, current, []domain.WhatsAppPeerObservation{observation}); err != nil {
			t.Fatal(err)
		}
		if _, total, err = chats.GetByAccountIDWithFilters(ctx, account, filter); err != nil || total != 0 {
			t.Fatalf("withdrawn username matched: %d %v", total, err)
		}
	})
	t.Run("declared username alone cannot select a contact", func(t *testing.T) {
		const newLID = "987654321012346@lid"
		direct, err := chats.OpenUsernameChat(ctx, other, second, newLID, current, username, nil)
		if err != nil {
			t.Fatal(err)
		}
		if direct == nil || direct.ContactID == nil || *direct.ContactID == foreign.ID ||
			!direct.ContactCreated || direct.JID != newLID || direct.ContactPhone != nil {
			t.Fatal("a different LID with the same username must create its own identity")
		}
		retry, err := chats.OpenUsernameChat(ctx, other, second, newLID, current, username, nil)
		if err != nil || retry == nil || retry.ID != direct.ID || retry.ContactCreated {
			t.Fatalf("retry without a selected contact did not reuse its chat: %v", err)
		}
		privatePeerCounts(t, pool, other, 2, 2, 0)
	})
}
