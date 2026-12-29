package repository

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

// The current line may have established PN/LID proof just before the
// receiver materializes the corresponding CRM aliases. The external client
// must not create a new contact during that interval.
func TestMCPContactPrivateLink(t *testing.T) {
	f := newTimeQueryFixture(t)
	local := f.line(t, nil, "12025550123")
	other := f.line(t, nil, "12025550124")
	a := local.actor
	f.exec(t, `UPDATE mcp_clients SET contact_tools=ARRAY['lookup_contacts','create_contact','update_contact'] WHERE id=$1`, a.Client)
	f.exec(t, `UPDATE mcp_sessions s SET contact_revision=c.contact_revision FROM mcp_clients c WHERE s.client_id=c.id AND s.id=$1`, a.Session)
	const phone = "51900000118"
	const pn = phone + "@s.whatsapp.net"
	const lid = "711118@lid"
	ctx := WithCompanionSession(f.ctx, local.epoch.String())
	for _, l := range []timeQueryLine{local, other} {
		if _, err := f.repos.Chat.EnsureWhatsAppIdentitySession(f.ctx, l.actor.Account, l.device, l.epoch.String()); err != nil {
			t.Fatal(err)
		}
	}
	chat, err := f.repos.Chat.GetOrCreateFromMessage(ctx, a.Account, local.device, lid, "Private QA")
	if err != nil || chat == nil || chat.ContactID == nil {
		t.Fatalf("private contact: %v", err)
	}
	private := *chat.ContactID
	observe := func(line timeQueryLine, source string) {
		t.Helper()
		now := time.Now().UTC()
		if _, err := f.repos.Chat.ObserveWhatsAppPeersForSession(f.ctx, line.actor.Account, line.device, line.epoch.String(), []domain.WhatsAppPeerObservation{
			{JID: lid, LID: lid, PN: pn, Source: source, ObservedAt: &now, ReceivedAt: now},
		}); err != nil {
			t.Fatal(err)
		}
	}
	call := func(tool string, in MCPContactInput) contactResult {
		t.Helper()
		in.Key = uuid.NewString()
		out, _, err := f.repos.ContactProfile.MCPContacts(f.ctx, a, tool, in, uuid.NewString())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	key := MCPContactIdentity{Phone: phone}
	check := func(want string) {
		t.Helper()
		out := call("lookup_contacts", MCPContactInput{Identities: []MCPContactIdentity{key}})
		item := out["results"].([]contactResult)[0]
		if item["status"] != want {
			t.Errorf("lookup status=%s want=%s", item["status"], want)
		}
		raw, _ := json.Marshal(item)
		if strings.Contains(string(raw), lid) || strings.Contains(string(raw), private.String()) || strings.Contains(string(raw), pn) {
			t.Fatal("exposed private transport identity")
		}
	}
	observe(other, "user_info")
	check("not_found")
	observe(local, "history_message")
	check("not_found")
	observe(local, "user_info")
	check("needs_review")
	for _, dry := range []bool{true, false} {
		out := call("create_contact", MCPContactInput{MCPContactIdentity: key, DryRun: dry})
		if out["status"] != "needs_review" {
			t.Errorf("duplicate allowed dry_run=%v status=%v", dry, out["status"])
		}
	}
	manual := uuid.New()
	f.exec(t, `INSERT INTO contacts(account_id,id,jid) VALUES ($1,$2,'manual_qa@clarin.contact')`, a.Account, manual)
	if out := call("update_contact", MCPContactInput{ContactID: manual, MCPContactIdentity: key}); out["status"] != "needs_review" {
		t.Fatal("attached a phone from a different contact")
	}
	reviewCheck(t, f.db, `SELECT count(*)=2 AND bool_and(coalesce(phone,'')='') FROM contacts WHERE account_id=$1`, a.Account)
	// The same private and direct evidence on one card must not introduce
	// a spurious conflict, even in a batch that contains a second phone.
	f.exec(t, `UPDATE contacts SET phone=$2 WHERE id=$1`, private, phone)
	out := call("lookup_contacts", MCPContactInput{Identities: []MCPContactIdentity{key, {Phone: "51900000119"}}})
	items := out["results"].([]contactResult)
	if ids := items[0]["contact_ids"].([]uuid.UUID); items[0]["status"] != "matched" || len(ids) != 1 || ids[0] != private || items[1]["status"] != "not_found" {
		t.Fatal("same contact or independent lookup incorrectly blocked")
	}
	f.exec(t, `UPDATE contacts SET phone=NULL WHERE id=$1`, private)
	// A historic split must not produce one unambiguous direct match.
	f.exec(t, `UPDATE contacts SET phone=$2 WHERE id=$1`, manual, phone)
	check("needs_review")
	f.exec(t, `UPDATE whatsapp_device_owner_epochs SET ended_at=now() WHERE id=$1`, local.epoch)
	check("matched")
	f.exec(t, `UPDATE contacts SET phone='51900000119',jid=$2 WHERE id=$1`, manual, pn)
	check("needs_review")
	f.exec(t, `UPDATE contacts SET jid='manual_qa@clarin.contact' WHERE id=$1`, manual)
	f.exec(t, `INSERT INTO contact_aliases(account_id,contact_id,alias_type,alias_value,normalized_value) VALUES ($1,$2,'phone',$3,$3)`, a.Account, manual, phone)
	check("needs_review")
}
