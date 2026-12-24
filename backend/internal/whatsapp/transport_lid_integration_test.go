package whatsapp

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"github.com/naperu/clarin/pkg/database"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestScopedTransportFullMCP(t *testing.T) {
	ctx := context.Background()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	raw := os.Getenv("CLARIN_TRANSPORT_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires isolated clarin_transport_test database")
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Database != "clarin_transport_test" || !(strings.HasPrefix(cfg.ConnConfig.Host, "/") || cfg.ConnConfig.Host == "localhost" || cfg.ConnConfig.Host == "127.0.0.1") {
		t.Fatal("requires disposable local clarin_transport_test")
	}
	db, e := pgxpool.New(ctx, raw)
	ok(e)
	t.Cleanup(db.Close)
	ok(database.Migrate(db))
	shared, e := sqlstore.New(ctx, "pgx", raw, nil)
	ok(e)
	t.Cleanup(func() { _ = shared.Close() })
	ok(shared.LIDMap.FillCache(ctx))
	p := &DevicePool{repos: repository.NewRepositories(db), hub: ws.NewHub(), store: shared, devices: map[uuid.UUID]*DeviceInstance{}}
	p.deletionOnce.Do(func() {})
	makeLine := func(i int, a uuid.UUID) *DeviceInstance {
		id := uuid.New()
		s := shared.NewDevice()
		j := types.NewADJID(fmt.Sprintf("1202555%04d", 1000+i), 0, 7)
		s.ID = &j
		s.LID = types.NewJID(fmt.Sprintf("99000000%d", i), types.HiddenUserServer)
		s.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
		ok(shared.PutDevice(ctx, s))
		deferCleanup := func() {
			_, _ = db.Exec(context.Background(), "DELETE FROM accounts WHERE id=$1", a)
			_ = shared.DeleteDevice(context.Background(), s)
		}
		t.Cleanup(deferCleanup)
		_, e := db.Exec(ctx, "INSERT INTO accounts(id,name) VALUES ($1,'Test account') ON CONFLICT DO NOTHING", a)
		ok(e)
		_, e = db.Exec(ctx, "INSERT INTO devices(id,account_id,name,status,jid) VALUES ($1,$2,'Test line','connected',$3)", id, a, j.String())
		ok(e)
		act := newActiveDeviceContainer(p, a, id, s)
		s.Container = act
		d := &DeviceInstance{ID: id, AccountID: a, Client: whatsmeow.NewClient(s, nil), sessionContainer: act, ReceiveMessages: true, Status: domain.DeviceStatusConnected}
		p.devices[id] = d
		fp := deviceSessionFingerprint(s)
		_, e = p.repos.Chat.BindWhatsAppOwner(ctx, a, id, j.ToNonAD().String(), s.LID.ToNonAD().String(), fp)
		ok(e)
		ok(p.bindTransportSession(ctx, d))
		if own, e := s.LIDs.GetLIDForPN(ctx, j.ToNonAD()); e != nil || own != s.LID.ToNonAD() {
			t.Fatal("own pair missing after binding", e)
		}
		return d
	}
	a := makeLine(1, uuid.New())
	pn := types.NewJID("12025550109", types.DefaultUserServer)
	lidA := types.NewJID("880000001", types.HiddenUserServer)
	lidB := types.NewJID("880000002", types.HiddenUserServer)
	setObserved := func(d *DeviceInstance, source string) {
		at := time.Now().UTC().Add(-time.Hour)
		ok(p.observePeerIdentities(ctx, d, []domain.WhatsAppPeerObservation{peerObservation(pn, lidA, source, &at, nil)}))
	}
	ok(shared.LIDMap.PutLIDMapping(ctx, lidB, pn)) // deliberately contradictory legacy store
	setObserved(a, "usync_check")
	// Simulate upgrading an existing, paired line. The new transport table
	// starts empty while the line already has both verified and historic data.
	hint := types.NewJID("12025550177", types.DefaultUserServer)
	hintLID := types.NewJID("880000077", types.HiddenUserServer)
	ok(p.observePeerIdentities(ctx, a, []domain.WhatsAppPeerObservation{peerObservation(hint, hintLID, "history_contact", nil, nil)}))
	var historical int
	ok(db.QueryRow(ctx, `SELECT count(*) FROM whatsapp_peer_identity_aliases
		WHERE account_id=$1 AND device_id=$2 AND pn_jid=$3 AND observed_at IS NULL`,
		a.AccountID, a.ID, hint.String()).Scan(&historical))
	if historical != 1 {
		t.Fatal("missing historical fixture")
	}
	_, e = db.Exec(ctx, "DELETE FROM whatsapp_transport_pairs WHERE account_id=$1 AND device_id=$2", a.AccountID, a.ID)
	ok(e)
	a.Client.Store.LIDs = &scopedLIDs{session: a.sessionContainer}
	ok(p.bindTransportSession(ctx, a))
	if v, err := a.Client.Store.LIDs.GetLIDForPN(ctx, hint); err != nil || !v.IsEmpty() {
		t.Fatal("unverified history was promoted on upgrade", err)
	}
	if v, err := a.Client.Store.LIDs.GetPNForLID(ctx, lidA); err != nil || v != pn {
		t.Fatal("verified identity missing after upgrade", err)
	}
	if v, err := a.Client.Store.LIDs.GetPNForLID(ctx, lidB); err != nil || !v.IsEmpty() {
		t.Fatal("shared identity imported on upgrade", err)
	}
	chat, e := p.repos.Chat.GetOrCreate(ctx, a.AccountID, a.ID, pn.String(), "Test")
	ok(e)
	if chat.JID != pn.String() {
		t.Fatal("wrong fixture address")
	}
	var rev int64
	ok(db.QueryRow(ctx, "SELECT binding_revision FROM chats WHERE id=$1", chat.ID).Scan(&rev))
	actx := domain.WithMessageSendContext(ctx, domain.MessageSendContext{AccountID: a.AccountID, ChatID: chat.ID, BindingRevision: &rev, DeviceSessionFingerprint: deviceSessionFingerprint(a.Client.Store), Sender: domain.MessageSender{Origin: "mcp"}})
	var b *DeviceInstance
	check := func(phase string, want types.JID, blocked bool) {
		t.Helper()
		for _, d := range []*DeviceInstance{a, b} {
			if d == nil {
				continue
			}
			local, e := p.repos.Chat.WhatsAppPeerAliases(ctx, d.AccountID, d.ID, []string{pn.String(), lidA.String()})
			ok(e)
			if local.LIDForPN[pn.String()] != lidA.String() || local.PNForLID[lidA.String()] != pn.String() {
				t.Fatal("local pair changed", phase)
			}
		}
		cached, e := a.Client.Store.LIDs.GetLIDForPN(ctx, pn)
		ok(e)
		if cached != want {
			t.Fatal("unexpected cache", phase)
		}
		var records int
		ok(db.QueryRow(ctx, "SELECT count(*) FROM whatsmeow_lid_map WHERE pn=$1 AND lid=$2", pn.User, lidB.User).Scan(&records))
		if records != 1 {
			t.Fatal("not persisted", phase)
		}
		var total, accounts int
		ok(db.QueryRow(ctx, "SELECT count(*) FROM whatsmeow_lid_map WHERE pn=$1", pn.User).Scan(&total))
		ok(db.QueryRow(ctx, "SELECT count(*) FROM chats WHERE account_id=$1", a.AccountID).Scan(&accounts))
		if total != 1 || accounts != 1 {
			t.Fatal("unexpected duplicate", phase, total, accounts)
		}
		src := types.MessageSource{Chat: lidA, Sender: lidA}
		id := p.resolveMessagePeerIdentity(ctx, a, src)
		if id.JID != pn || id.LID != lidA || id.Pending {
			t.Fatal("inbound not identified", phase)
		}
		nas, nmock := 0, 0
		_, _, e = deliverMCPChatOnce(pn, func(lookup bool) (types.JID, error) { return p.mcpTransportTarget(actx, a, pn, lookup) }, func(dest types.JID) error {
			nas++
			if dest != lidA {
				t.Fatal("invalid destination")
			}
			return nil
		}, func(dest types.JID) (whatsmeow.SendResponse, error) {
			nmock++
			if dest != lidA {
				t.Fatal("test would redirect")
			}
			return whatsmeow.SendResponse{}, nil
		})
		if blocked {
			if !errors.Is(e, ErrMCPDestinationUnverified) || nmock != 0 || nas != 0 {
				t.Fatal("expected refusal", phase, e, nmock, nas)
			}
		} else if e != nil || nmock != 1 || nas != 1 {
			t.Fatal("expected acceptance", phase, e, nmock, nas)
		}
		t.Logf("%s local=A transportIsA=%t inbound=A chats=1 pnRows=1 blocked=%t mockCalls=%d", phase, cached == lidA, blocked, nmock)
	}
	check("before_link", lidA, false)
	b = makeLine(2, uuid.New())
	setObserved(b, "contact_action")
	check("link_only", lidA, false)
	history := func(d *DeviceInstance, to types.JID, offset int) {
		t.Helper()
		h := &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_FULL.Enum()}
		for i := 0; i < 96; i++ {
			u, v := fmt.Sprintf("1202555%04d", 1000+offset+i)+"@s.whatsapp.net", fmt.Sprintf("%d@lid", 880003000+offset+i)
			if i == 47 {
				u = pn.String()
				v = to.String()
			}
			h.PhoneNumberToLidMappings = append(h.PhoneNumberToLidMappings, &waHistorySync.PhoneNumberToLIDMapping{PnJID: &u, LidJID: &v})
		}
		wire, e := proto.Marshal(h)
		ok(e)
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, e = w.Write(wire)
		ok(e)
		ok(w.Close())
		n := &waE2E.HistorySyncNotification{InitialHistBootstrapInlinePayload: buf.Bytes(), SyncType: waE2E.HistorySyncType_FULL.Enum()}
		work, finish, e := p.startSessionWork(ctx, d)
		ok(e)
		defer finish()
		payload, e := p.downloadHistory(work, d, n)
		ok(e)
		if len(payload.Data.GetPhoneNumberToLidMappings()) != 96 {
			t.Fatal("wrong import size")
		}
		fromSDK, e := shared.LIDMap.GetLIDForPN(ctx, pn)
		ok(e)
		if fromSDK != lidB {
			t.Fatal("global map changed at SDK stage")
		}
		if current, err := d.Client.Store.LIDs.GetLIDForPN(ctx, pn); err != nil || current != lidA {
			t.Fatal("transient conflict before handler", err)
		}
		if !p.handleHistorySync(work, d, payload) {
			t.Fatal("history handler failed")
		}
	}
	// Simultaneous writes from a sibling line and a different tenant,
	// including inverse collisions, must never leak to this reader.
	sibling := makeLine(3, a.AccountID)
	results := make(chan error, 2)
	for _, line := range []*DeviceInstance{sibling, b} {
		go func(d *DeviceInstance) {
			for n := 0; n < 24; n++ {
				next := lidA
				if n%2 != 0 {
					next = lidB
				}
				if err := d.Client.Store.LIDs.PutLIDMapping(ctx, next, pn); err != nil {
					results <- err
					return
				}
				if v, err := d.Client.Store.LIDs.GetPNForLID(ctx, next); err != nil || v != pn {
					results <- errors.New("writer lost inverse")
					return
				}
			}
			results <- nil
		}(line)
	}
	for n := 0; n < 48; n++ {
		if v, err := p.mcpTransportTarget(actx, a, pn, false); err != nil || v != lidA {
			t.Fatal("concurrent reader crossed scope", err)
		}
	}
	ok(<-results)
	ok(<-results)
	ok(b.Client.Store.LIDs.PutLIDMapping(ctx, lidA, pn))
	history(b, lidA, 0)
	check("full_same", lidA, false)
	history(b, lidB, 0)
	check("full_conflict_other_line", lidA, false)
	history(b, lidB, 0)
	check("repeated_full_conflict", lidA, false)
	// Remove the synthetic importing device from the SDK store without touching account A.
	ok(shared.DeleteDevice(ctx, b.Client.Store))
	delete(p.devices, b.ID)
	b = nil
	check("after_removing_importing_device_from_sdk", lidA, false)
	// A new reader has no process-local state.
	a.Client.Store.LIDs = &scopedLIDs{session: a.sessionContainer}
	check("reloaded_from_db", lidA, false)
	history(a, lidB, 0)
	check("full_conflict_own_line", lidA, false)
	m := a.Client.Store.LIDs
	ok(m.PutLIDMapping(ctx, lidA, pn))
	ad := pn
	ad.Device = 33
	got, err := m.GetManyLIDsForPNs(ctx, []types.JID{pn, ad, lidA})
	if err != nil || len(got) != 2 || got[pn] != lidA || got[ad].Device != 33 {
		t.Fatal("batch lost device", err)
	}
	after := &scopedLIDs{session: a.sessionContainer}
	if reverse, err := after.GetPNForLID(ctx, lidA); err != nil || reverse != pn {
		t.Fatal("reverse lookup after restart", err)
	}
	ok(m.PutManyLIDMappings(ctx, []store.LIDMapping{{PN: pn, LID: lidB}}))
	check("undated_bulk", lidA, false)
	// A fresh contradiction must stop both preflight and provider handoff.
	ok(m.PutLIDMapping(ctx, lidB, pn))
	check("live_conflict", lidB, true)
	if reverse, err := after.GetPNForLID(ctx, lidA); err != nil || !reverse.IsEmpty() {
		t.Fatal("obsolete inverse", err)
	}
	ok(m.PutLIDMapping(ctx, lidA, pn))
	other := types.NewJID("12025550119", types.DefaultUserServer)
	ok(m.PutLIDMapping(ctx, lidA, other))
	check("live_inverse_conflict", types.EmptyJID, true)
	ok(m.PutLIDMapping(ctx, lidA, pn))
	// A subsequent assignment of the conflicting LID must not reveal
	// the superseded address again, even after reconnecting.
	ok(m.PutLIDMapping(ctx, lidB, pn))
	ok(m.PutLIDMapping(ctx, lidB, other))
	ok(p.bindTransportSession(ctx, a))
	if old, e := m.GetLIDForPN(ctx, pn); e != nil || !old.IsEmpty() {
		t.Fatal("superseded alias resurrected", e)
	}
	now := time.Now().UTC()
	ok(p.observePeerIdentities(ctx, a, []domain.WhatsAppPeerObservation{peerObservation(pn, lidA, "user_info", &now, nil)}))
	check("fresh_confirmation", lidA, false)
	// A bulk hint with no local alias is superseded atomically by a fresh verification.
	spare := types.NewJID("12025550189", types.DefaultUserServer)
	oldHint := types.NewJID("880000021", types.HiddenUserServer)
	current := types.NewJID("880000022", types.HiddenUserServer)
	ok(m.PutManyLIDMappings(ctx, []store.LIDMapping{{PN: spare, LID: oldHint}}))
	ok(p.observePeerIdentities(ctx, a, []domain.WhatsAppPeerObservation{peerObservation(spare, current, "user_info", &now, nil)}))
	if v, err := m.GetLIDForPN(ctx, spare); err != nil || v != current {
		t.Fatal("verified reassignment shadowed", err)
	}
	if v, err := m.GetPNForLID(ctx, oldHint); err != nil || !v.IsEmpty() {
		t.Fatal("old inverse survived", err)
	}
	var calls int
	_, _, e = deliverMCPChatOnce(pn, func(lookup bool) (types.JID, error) { return p.mcpTransportTarget(actx, a, pn, lookup) }, func(types.JID) error { return m.PutLIDMapping(ctx, lidB, pn) }, func(types.JID) (whatsmeow.SendResponse, error) { calls++; return whatsmeow.SendResponse{}, nil })
	if !errors.Is(e, ErrMCPDestinationUnverified) || calls != 0 {
		t.Fatal("redirect during admission")
	}
	ok(m.PutLIDMapping(ctx, lidA, pn))
	// An imported alias alone must not be enough to authorize transport.
	_, e = db.Exec(ctx, "UPDATE whatsapp_peer_identity_aliases SET source='history_contact',source_priority=30,observed_at=NULL WHERE account_id=$1 AND pn_jid=$2", a.AccountID, pn.String())
	ok(e)
	if _, err := p.mcpTransportTarget(actx, a, pn, false); !errors.Is(err, ErrMCPDestinationUnverified) {
		t.Fatal("weak authorization")
	}
	_, e = p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, a.AccountID, a.ID, "replacement")
	ok(e)
	if e = m.PutLIDMapping(ctx, lidB, pn); !errors.Is(e, repository.ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("stale client wrote", e)
	}
	if _, e = m.GetLIDForPN(ctx, pn); !errors.Is(e, repository.ErrWhatsAppIdentitySessionChanged) {
		t.Fatal("stale client read", e)
	}
}

func TestNativeSenderProvenance(t *testing.T) {
	lid := types.NewJID("880000001", types.HiddenUserServer)
	pn := types.NewJID("12025550109", types.DefaultUserServer)
	if inboundPrivateLID(types.MessageSource{Chat: lid, Sender: lid}) != lid.String() {
		t.Fatal("native LID missing")
	}
	for _, s := range []types.MessageSource{{Chat: pn, Sender: pn, SenderAlt: lid}, {Sender: lid, IsFromMe: true}, {Sender: lid, IsGroup: true}} {
		if inboundPrivateLID(s) != "" {
			t.Fatal("alternate/group/outgoing sender was trusted")
		}
	}
}
