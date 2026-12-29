package whatsapp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/types"
)

func TestPrivateLinkOnlyForUnresolvedDirectPeer(t *testing.T) {
	lid := types.NewJID("7001", types.HiddenUserServer)
	pn := types.NewJID("51900000001", types.DefaultUserServer)
	peer := peerIdentityResolution{JID: lid, LID: lid, Pending: true}
	for _, source := range []types.MessageSource{{Chat: lid, Sender: lid}, {Chat: lid, IsFromMe: true}} {
		if !needsPrivateLink(source, peer) {
			t.Fatal("missed first inbound or outgoing history message")
		}
		if needsPrivateLink(source, peerIdentityResolution{JID: pn, LID: lid}) {
			t.Fatal("looked up an already resolved peer")
		}
	}
	for _, source := range []types.MessageSource{
		{Chat: lid, Sender: lid, IsGroup: true}, {Chat: pn, Sender: lid},
		{Chat: lid, Sender: types.NewJID("7002", types.HiddenUserServer)},
		{Chat: types.NewJID("status", types.BroadcastServer), Sender: lid},
	} {
		if needsPrivateLink(source, peer) {
			t.Fatal("unrelated conversation or sender reached linking")
		}
	}
}

func TestPrivateLinkInitialBindingAndStaleSocket(t *testing.T) {
	p, d := workFixture()
	d.sessionContainer = newActiveDeviceContainer(p, d.AccountID, d.ID, d.Client.Store)
	d.work.awaitingBinding = true
	lid := types.NewJID("7001", types.HiddenUserServer)
	// No repository is installed. A pending binding must defer admission to
	// the session queue rather than issue lookups under the previous owner.
	if err := p.checkPrivateLink(t.Context(), d, lid); !errors.Is(err, ErrDeviceDisconnected) {
		t.Fatalf("admitted a pre-binding lookup: %v", err)
	}
	d.work.endSocket(true)
	if err := p.checkPrivateLink(t.Context(), d, lid); err == nil {
		t.Fatal("a disconnected socket escaped the generation fence")
	}
}

func TestPrivateLinkOnlyPersistsExactFreshProviderReply(t *testing.T) {
	pn := types.NewJID("51900000001", types.DefaultUserServer)
	other := types.NewJID("51900000002", types.DefaultUserServer)
	lid := types.NewJID("7001", types.HiddenUserServer)
	reply := map[types.JID]types.UserInfo{pn: {LID: lid}}
	unavailable := errors.New("unavailable")
	for _, tc := range []struct {
		name      string
		candidate string
		lookupErr error
		result    map[types.JID]types.UserInfo
		fetchErr  error
		saveErr   error
		fetch     bool
		observe   bool
		stale     bool
	}{
		{name: "no candidate or exact route"},
		{name: "lookup unavailable", lookupErr: unavailable},
		{name: "expired hint", lookupErr: repository.ErrWhatsAppIdentitySessionChanged, stale: true},
		{name: "not PN", candidate: lid.String()},
		{name: "not canonical", candidate: pn.User + "@c.us"},
		{name: "timeout or provider error", candidate: pn.String(), fetch: true, result: reply, fetchErr: unavailable},
		{name: "no explicit LID", candidate: pn.String(), fetch: true, result: map[types.JID]types.UserInfo{pn: {}}},
		{name: "different PN", candidate: pn.String(), fetch: true, result: map[types.JID]types.UserInfo{other: {LID: lid}}},
		{name: "different LID", candidate: pn.String(), fetch: true, result: map[types.JID]types.UserInfo{pn: {LID: types.NewJID("7002", types.HiddenUserServer)}}},
		{name: "extra result", candidate: pn.String(), fetch: true, result: map[types.JID]types.UserInfo{pn: {LID: lid}, other: {}}},
		{name: "exact", candidate: pn.String(), fetch: true, result: reply, observe: true},
		{name: "persistence unavailable", candidate: pn.String(), fetch: true, result: reply, observe: true, saveErr: unavailable},
		{name: "session rotated", candidate: pn.String(), fetch: true, result: reply, observe: true, saveErr: repository.ErrWhatsAppIdentitySessionChanged, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var q privateLinkLookups
			var fetched, observed bool
			err := q.check(t.Context(), lid, func(context.Context) (string, error) {
				return tc.candidate, tc.lookupErr
			}, func(ctx context.Context, jids []types.JID) (map[types.JID]types.UserInfo, error) {
				fetched = true
				if ctx.Value(skipImplicitPairs{}) != true || len(jids) != 1 || jids[0] != pn {
					t.Error("implicit cache writes enabled or requested an unrelated PN")
				}
				return tc.result, tc.fetchErr
			}, func(_ context.Context, row domain.WhatsAppPeerObservation) error {
				observed = true
				if row.PN != pn.String() || row.LID != lid.String() || row.Source != "user_info" || row.ObservedAt == nil {
					t.Error("invalid provider evidence")
				}
				return tc.saveErr
			})
			if fetched != tc.fetch || observed != tc.observe || (err != nil) != tc.stale {
				t.Fatalf("fetched=%v observed=%v err=%v", fetched, observed, err)
			}
		})
	}
}

func TestPrivateLinkTimeoutAndDuplicateFirstMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lid := types.NewJID("7001", types.HiddenUserServer)
		pn := types.NewJID("51900000001", types.DefaultUserServer)
		var q privateLinkLookups
		release := make(chan struct{})
		lookups, calls, saves := 0, 0, 0
		check := func(queue *privateLinkLookups) error {
			return queue.check(t.Context(), lid, func(context.Context) (string, error) {
				lookups++
				return pn.String(), nil
			}, func(context.Context, []types.JID) (map[types.JID]types.UserInfo, error) {
				calls++
				<-release // Even a late provider success must be ignored.
				return map[types.JID]types.UserInfo{pn: {LID: lid}}, nil
			}, func(context.Context, domain.WhatsAppPeerObservation) error {
				saves++
				return nil
			})
		}
		done := make(chan error, 2)
		go func() { done <- check(&q) }()
		synctest.Wait()
		go func() { done <- check(&q) }()
		synctest.Wait()
		if calls != 1 || lookups != 1 {
			t.Fatal("concurrent checks were not shared")
		}
		// A follower may be a history import that was canceled while a
		// live event still owns the check. It cannot cancel the live event.
		follower, cancel := context.WithCancel(t.Context())
		stopped := make(chan error, 1)
		go func() {
			stopped <- q.check(follower, lid, func(context.Context) (string, error) {
				t.Error("unexpected second lookup")
				return "", nil
			}, nil, nil)
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case err := <-stopped:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected follower result: %v", err)
			}
		default:
			t.Fatal("canceled history still waiting for the provider")
		}
		time.Sleep(privateLinkTimeout)
		if <-done != nil || <-done != nil || t.Context().Err() != nil {
			t.Fatal("lookup timeout canceled message ingestion")
		}
		close(release)
		synctest.Wait()
		if check(&q) != nil || calls != 1 || saves != 0 {
			t.Fatal("late result persisted or immediate retry escaped cooldown")
		}
		if check(&privateLinkLookups{}) != nil || calls != 2 || saves != 1 {
			t.Fatal("a different session inherited the cooldown")
		}
		time.Sleep(privateLinkCooldown)
		if check(&q) != nil || calls != 3 || saves != 2 {
			t.Fatal("no retry after cooldown")
		}
	})
}
