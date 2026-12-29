package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestMCPGoogleContactIsolationAndReceipts(t *testing.T) {
	f := newTimeQueryFixture(t)
	p := f.line(t, nil, "12025550121").actor
	other := f.line(t, nil, "12025550122").actor
	a, b, foreign := uuid.New(), uuid.New(), uuid.New()
	f.exec(t, `UPDATE mcp_clients SET contact_tools=ARRAY['get_contact_google_sync','sync_contact_google'] WHERE id=$1`, p.Client)
	f.exec(t, `UPDATE mcp_sessions s SET contact_revision=c.contact_revision FROM mcp_clients c WHERE s.client_id=c.id AND s.id=$1`, p.Session)
	f.exec(t, `INSERT INTO contacts(id,account_id,jid,name) VALUES ($1,$4,'one@lid','One'),($2,$4,'two@lid','Two'),($3,$5,'one@lid','Other')`, a, b, foreign, p.Account, other.Account)
	f.exec(t, `INSERT INTO subscriptions(account_id,plan_code) VALUES($1,'free')`, p.Account)
	f.exec(t, `UPDATE accounts SET google_email='qa@example.invalid',google_access_token='fake-access',google_refresh_token='fake-refresh',google_connected_at=now(),google_sync_limit=1 WHERE id=$1`, p.Account)
	r := f.repos.MCP
	read := MCPGoogleRequest{MCPChatActor: p, Contact: a, Configured: true, Tool: "get_contact_google_sync"}
	q := MCPGoogleRequest{MCPChatActor: p, Contact: a, Configured: true, Tool: "sync_contact_google", KeyHash: "first", RequestHash: "first-contact"}
	deny := func(req MCPGoogleRequest, want error) {
		t.Helper()
		v, call, err := r.StartGoogleContact(f.ctx, req)
		if !errors.Is(err, want) || v != nil || call {
			t.Fatalf("Google operation should fail with %v, got %v", want, err)
		}
	}
	get := func(req MCPGoogleRequest, dispatch bool, action, status string) *MCPGoogleResult {
		t.Helper()
		v, call, err := r.StartGoogleContact(f.ctx, req)
		if err != nil || v == nil || call != dispatch || v.Status != status || v.Action != action {
			t.Fatalf("unexpected Google action %+v, dispatch=%v, err=%v", v, call, err)
		}
		data, _ := json.Marshal(v)
		for _, secret := range []string{"@example.invalid", "fake-access", "fake-refresh", "people/"} {
			if strings.Contains(string(data), secret) {
				t.Fatal("Google credential or identifier exposed")
			}
		}
		return v
	}
	deny(q, ErrMCPGoogleUnavailable)
	f.exec(t, `UPDATE subscriptions SET plan_code='pro',status='suspended' WHERE account_id=$1`, p.Account)
	deny(q, ErrMCPGoogleUnavailable)
	f.exec(t, `UPDATE subscriptions SET status='active' WHERE account_id=$1`, p.Account)
	broken := q
	broken.Contact = foreign
	deny(broken, pgx.ErrNoRows)
	broken = q
	broken.Session = other.Session
	deny(broken, ErrMCPContactAccess)
	broken = q
	broken.Configured = false
	deny(broken, ErrMCPGoogleUnavailable)
	q.DryRun = true
	get(q, false, "enable", "disabled")
	get(read, false, "", "disabled")
	q.DryRun = false
	type attempt struct {
		result   *MCPGoogleResult
		dispatch bool
		err      error
	}
	replies := make(chan attempt, 2)
	for i := 0; i < 2; i++ {
		go func() {
			result, dispatch, err := r.StartGoogleContact(f.ctx, q)
			replies <- attempt{result, dispatch, err}
		}()
	}
	var receipt *MCPGoogleResult
	for i := 0; i < 2; i++ {
		got := <-replies
		if got.err != nil || got.result.Status != "processing" || got.result.Replayed == got.dispatch {
			t.Fatal("unexpected concurrent Google request", got.err)
		}
		if got.dispatch {
			if receipt != nil {
				t.Fatal("concurrent requests both created the same Google contact")
			}
			receipt = got.result
		}
	}
	if receipt == nil {
		t.Fatal("no Google operation reserved")
	}
	if !get(q, false, "enable", "processing").Replayed {
		t.Fatal("missing replay")
	}
	get(read, false, "", "processing")
	second := q
	second.KeyHash = "second"
	deny(second, ErrMCPGoogleReview)
	second.Contact = b
	second.RequestHash = "different"
	deny(second, ErrMCPGoogleLimit)
	second.KeyHash = "first"
	deny(second, ErrMCPGoogleKey)
	contact, err := f.repos.Contact.GetByIDForAccount(f.ctx, p.Account, a)
	if err != nil || contact == nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.repos.Contact.GoogleContactAccess(f.ctx, contact, false); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("profile mirror raced initial create", err)
	}
	if _, _, _, err = f.repos.Contact.GoogleContactAccess(f.ctx, contact, true); err != nil {
		t.Fatal(err)
	}
	if err = f.repos.Contact.SaveGoogleContactResult(f.ctx, contact, "revoked-refresh", "people/old", ""); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("accepted superseded Google link", err)
	}
	if err = f.repos.Contact.SaveGoogleContactResult(f.ctx, contact, "fake-refresh", "people/fixture", ""); err != nil {
		t.Fatal(err)
	}
	if err = r.FinishGoogleContact(f.ctx, q, receipt, true); err != nil || receipt.Status != "synced" {
		t.Fatal(err)
	}
	get(q, false, "enable", "synced")
	get(read, false, "", "synced")
	q.KeyHash = "noop"
	get(q, false, "unchanged", "synced")
	q.KeyHash = "refresh"
	q.Refresh = true
	q.RequestHash = "refresh-profile"
	linked := get(q, true, "refresh", "processing")
	if err = r.FinishGoogleContact(f.ctx, q, linked, false); err != nil {
		t.Fatal(err)
	}
	get(q, false, "refresh", "uncertain")
	get(read, false, "", "uncertain")
	q.KeyHash, q.Refresh = "implicit", false
	deny(q, ErrMCPGoogleReview)
	f.exec(t, `UPDATE accounts SET google_sync_limit=2 WHERE id=$1`, p.Account)
	second.KeyHash = "attempt"
	firstTry := get(second, true, "enable", "processing")
	if err = r.FinishGoogleContact(f.ctx, second, firstTry, false); err != nil {
		t.Fatal(err)
	}
	second.KeyHash = "retry"
	deny(second, ErrMCPGoogleReview)
	f.exec(t, `UPDATE mcp_clients SET contact_tools=ARRAY['get_contact_google_sync'] WHERE id=$1`, p.Client)
	deny(read, ErrMCPContactAccess)
	deny(q, ErrMCPContactAccess)
}
