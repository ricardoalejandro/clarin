package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMCPContactUpdateWaitsForPrivatePeerCreation(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := f.line(t, nil, "12025550121")
	a := line.actor
	manual := uuid.New()
	f.exec(t, `UPDATE mcp_clients SET contact_tools=ARRAY['update_contact'] WHERE id=$1`, a.Client)
	f.exec(t, `UPDATE mcp_sessions s SET contact_revision=c.contact_revision FROM mcp_clients c WHERE s.client_id=c.id AND s.id=$1`, a.Session)
	f.exec(t, `INSERT INTO contacts(id,account_id,jid,name,source) VALUES ($1,$2,$3,'Manual','manual')`,
		manual, a.Account, "manual_"+manual.String()+"@clarin.contact")

	// Reproduce the interval between the WhatsApp address lock and the
	// commit that makes the new owner visible to other transactions.
	ctx, cancel := context.WithTimeout(f.ctx, 15*time.Second)
	defer cancel()
	inbound, err := f.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer inbound.Rollback(f.ctx)
	const phone = "51900000118"
	const pn = phone + "@s.whatsapp.net"
	if _, err := inbound.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text,71142))`, a.Account.String()+"|"+pn); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result contactResult
		change *MCPContactChange
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		in := MCPContactInput{ContactID: manual, Key: "attach-phone", Name: "Changed",
			MCPContactIdentity: MCPContactIdentity{Phone: "+51 900 000 118"}}
		result, change, err := f.repos.ContactProfile.MCPContacts(ctx, a, "update_contact", in, "attach-phone-digest")
		done <- outcome{result, change, err}
	}()

	// Wait for the lock itself, not a guessed scheduling delay. A row lock
	// acquired first would invert the order used by WhatsApp ingestion.
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for blocked := false; !blocked; {
		select {
		case got := <-done:
			t.Fatalf("MCP bypassed the pending WhatsApp contact, status=%v err=%v", got.result["status"], got.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-poll.C:
			if err := inbound.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE locktype='advisory'
				AND NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := inbound.Exec(ctx, `SELECT id FROM contacts WHERE account_id=$1 AND id=$2 FOR UPDATE NOWAIT`, a.Account, manual); err != nil {
		t.Fatalf("MCP locked its target before resolving phone ownership: %v", err)
	}
	if _, err := inbound.Exec(ctx, `INSERT INTO contacts(account_id,device_id,jid,phone) VALUES ($1,$2,$3,$4)`,
		a.Account, line.device, pn, phone); err != nil {
		t.Fatal(err)
	}
	if err := inbound.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || got.change != nil || got.result["status"] != "needs_review" {
			t.Fatalf("expected review without edits, status=%v err=%v", got.result["status"], got.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	reviewCheck(t, f.db, `SELECT count(*)=2 AND count(*) FILTER (WHERE id=$2 AND name='Manual' AND phone IS NULL)=1
		AND count(*) FILTER (WHERE jid=$3 AND phone=$4)=1 FROM contacts WHERE account_id=$1`, a.Account, manual, pn, phone)
}
