package repository

import (
	"testing"

	"github.com/google/uuid"
)

func TestMCPConnectionLineReplacement(t *testing.T) {
	f := newTimeQueryFixture(t)
	original := eventTestLine(t, f)
	a, repo := original.actor, f.repos.MCP
	sub := eventTestSubscribe(t, f, original, "sub-replacement")
	check := func(want string) {
		t.Helper()
		c, err := repo.GetMessagingClientWithCheck(f.ctx, a.Account, a.Client)
		if err != nil || c.EventsCheck == nil {
			t.Fatal("missing connection check", err)
		}
		if c.EventsCheck.State != want {
			t.Errorf("want %s, got %s", want, c.EventsCheck.State)
		}
		if want != "active" && (c.EventsStatus == "active" || c.EventsCheck.LastDeliveredAt != nil || c.EventsCheck.ExpiresAt != nil) {
			t.Error("stale subscription presented as effective")
		}
		if c.EventsCheck.State == "active" && c.EventsStatus != "active" {
			t.Error("missing active status")
		}
	}
	check("active")
	checkImpact := func(device *uuid.UUID, want int, pending, notices int64) {
		t.Helper()
		impact, err := repo.MessagingDeviceImpact(f.ctx, a.Account, device)
		if err != nil || len(impact) != want || (want > 0 && (impact[0].ClientID != a.Client || impact[0].Deliveries != pending || impact[0].Notices != notices)) {
			t.Errorf("expected %d connections with %d deliveries and %d notices, got %d connections, err=%v", want, pending, notices, len(impact), err)
		}
	}
	checkImpact(nil, 0, 0, 0)
	checkImpact(&original.device, 1, 0, 0)
	f.exec(t, `UPDATE devices SET status='disconnected' WHERE id=$1`, original.device)
	checkImpact(nil, 0, 0, 0) // No new consent for a temporary disconnection.
	f.exec(t, `UPDATE devices SET status='logged_out' WHERE id=$1`, original.device)
	check("unavailable")
	checkImpact(nil, 1, 0, 0) // Revocation can precede the end of the epoch.
	f.exec(t, `UPDATE devices SET status='connected' WHERE id=$1`, original.device)
	// One notice for two recipients, one already cancelled and one expired.
	f.exec(t, `WITH inserted AS (
		INSERT INTO mcp_notices(account_id,client_id,user_id,notice_revision,request_key,request_hash,
		   purpose,requester_name,team,body,send_at,cancelled_at,created_at)
		SELECT c.account_id,c.id,$1,c.notice_revision,gen_random_uuid(),'qa','test','QA',false,
		    'fixture',NOW(),CASE WHEN i=2 THEN NOW() END,CASE WHEN i=3 THEN NOW()-interval '1 hour' ELSE NOW() END
		FROM mcp_clients c CROSS JOIN generate_series(1,3) i WHERE c.id=$2
		RETURNING account_id,client_id,id
	)
	INSERT INTO mcp_notice_recipients(account_id,client_id,notice_id,recipient_id,name)
	SELECT account_id,client_id,id,gen_random_uuid(),'QA' FROM inserted CROSS JOIN generate_series(1,2)`, a.User, a.Client)
	checkImpact(&original.device, 1, 0, 1)
	// Retire the original device through the normal local deletion lifecycle.
	if _, err := f.repos.Device.BeginDeletion(f.ctx, a.Account, original.device, "", ""); err != nil {
		t.Fatal(err)
	}
	job, err := f.repos.Device.ClaimDeletion(f.ctx)
	if err != nil || job == nil {
		t.Fatal("missing deletion", err)
	}
	conn, err := f.db.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.repos.Device.FinishLocalDeletion(f.ctx, job, conn)
	conn.Release()
	if err != nil {
		t.Fatal(err)
	}
	foreign := f.line(t, nil, "51900000000") // Another account with the same number is not a candidate.
	check("retired")
	checkImpact(nil, 1, 0, 1)
	checkImpact(&foreign.device, 0, 0, 0)
	next := original
	next.device, next.epoch = uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO devices(id,account_id,name,status) VALUES ($1,$2,'Equipo nuevo QA','connected')`, next.device, a.Account)
	f.exec(t, `INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint,started_at)
        VALUES($1,$2,$3,$4,$5,now()-interval '1 minute')`, next.epoch, a.Account, next.device, next.owner, next.epoch.String())
	// A reissued number with a different owner must not suggest a replacement.
	f.exec(t, `UPDATE whatsapp_conversation_owners SET own_pn='51900000009@s.whatsapp.net' WHERE id=$1`, next.owner)
	impostor := f.line(t, &original, "51900000000")
	check("retired")
	f.exec(t, `UPDATE whatsapp_conversation_owners SET own_pn='51900000008@s.whatsapp.net' WHERE id=$1`, impostor.owner)
	f.exec(t, `UPDATE whatsapp_conversation_owners SET own_pn='51900000000@s.whatsapp.net' WHERE id=$1`, next.owner)
	check("replaced")
	checkImpact(&next.device, 0, 0, 0)
	var stale bool
	err = f.db.QueryRow(f.ctx, `SELECT c.sender_device_id=$3 AND c.sender_epoch_id=$4 AND s.status='active' AND s.expires_at>NOW()
        AND NOT EXISTS (SELECT FROM mcp_authorized_event_grants g WHERE g.session_id=s.session_id)
        AND NOT EXISTS (SELECT FROM mcp_active_event_grants g WHERE g.session_id=s.session_id)
        FROM mcp_clients c JOIN mcp_event_subscriptions s ON s.client_id=c.id AND s.account_id=c.account_id
        WHERE c.id=$1 AND s.id=$2`, a.Client, sub.ID, original.device, original.epoch).Scan(&stale)
	if err != nil || !stale {
		t.Fatal("expected a stored lease without an effective grant", err)
	}
	eventTestMessage(t, f, next, "51900000001", true, nil)
	if eventTestCount(t, f) != 0 {
		t.Fatal("another device inherited the original subscription")
	}
	if err = repo.ChangeMessagingClient(f.ctx, a.Account, a.User, a.Client, "", "", &MCPSenderSelection{DeviceID: next.device, EpochID: next.epoch}, MCPClientSettings{}); err != nil {
		t.Fatal(err)
	}
	check("changed")
	client, err := repo.GetMessagingClient(f.ctx, a.Account, a.Client)
	if err != nil {
		t.Fatal(err)
	}
	next, _ = phoneEventSession(t, f, next, client, false)
	check("missing")
	eventTestMessage(t, f, next, "51900000001", true, nil)
	if eventTestCount(t, f) != 0 {
		t.Fatal("new permission alone revived a subscription")
	}
	eventTestSubscribe(t, f, next, "sub-current")
	check("active")
	eventTestMessage(t, f, next, "51900000001", true, nil)
	jobs, err := repo.ClaimMCPEventDeliveries(f.ctx, 2)
	if err != nil || len(jobs) != 1 || jobs[0].Actor != next.actor {
		t.Fatal("expected one delivery to the newly authorized session", err)
	}
	checkImpact(nil, 0, 0, 0)
	checkImpact(&next.device, 1, 1, 0)
	// Same device but a different verified epoch must not silently reuse the grant either.
	f.exec(t, `UPDATE whatsapp_device_owner_epochs SET ended_at=NOW() WHERE id=$1`, next.epoch)
	next.epoch = uuid.New()
	f.exec(t, `INSERT INTO whatsapp_device_owner_epochs(id,account_id,device_id,owner_id,session_fingerprint,started_at)
        VALUES($1,$2,$3,$4,$5,now())`, next.epoch, a.Account, next.device, next.owner, next.epoch.String())
	check("replaced")
}
