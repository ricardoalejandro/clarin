package repository

import (
	"context"
	"github.com/google/uuid"
	"testing"
)

func TestContactStatusPeersCurrentLine(t *testing.T) {
	pool := programSurveyIntegrityPool(t)
	account, device := privatePeerFixture(t, pool)
	other, second := privatePeerFixture(t, pool)
	r := NewRepositories(pool).Chat
	ctx := context.Background()
	const fp = "synthetic-private-session"
	const pn, lid = "51900000001@s.whatsapp.net", "7001@lid"
	if _, err := r.BindWhatsAppOwner(ctx, account, device, "51900000002@s.whatsapp.net", "7002@lid", fp); err != nil {
		t.Fatal(err)
	}
	privatePeerProof(t, pool, account, device, pn, lid)
	chat, err := r.GetOrCreate(ctx, account, device, pn, "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	check := func(a, d uuid.UUID, f string, want int) {
		t.Helper()
		peers, err := r.ContactStatusPeers(ctx, a, d, f, []uuid.UUID{chat.ID})
		if err != nil || len(peers) != want || (want == 2 && (peers[pn] != chat.ID || peers[lid] != chat.ID)) {
			t.Fatalf("peers=%d want=%d err=%v", len(peers), want, err)
		}
	}
	check(account, device, fp, 2)
	check(account, device, "replaced", 0)
	check(other, device, fp, 0)
	check(account, second, fp, 0)
	integrityExec(t, pool, `UPDATE devices SET receive_messages=false WHERE account_id=$1 AND id=$2`, account, device)
	check(account, device, fp, 0)
}
