package whatsapp

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/types"
	"golang.org/x/sync/singleflight"
)

const (
	privateLinkTimeout  = 2 * time.Second
	privateLinkCooldown = time.Minute
)

// One queue per socket generation. Concurrent first messages share the check,
// never a phone, an identity or a chat chosen by another receive operation.
type privateLinkLookups struct {
	flights singleflight.Group
	mu      sync.Mutex
	retry   map[string]time.Time
	active  int
}

func needsPrivateLink(source types.MessageSource, identity peerIdentityResolution) bool {
	return identity.Pending && !source.IsGroup && transportAddress(identity.LID, types.HiddenUserServer) &&
		source.Chat.ToNonAD() == identity.LID && (source.IsFromMe || privatePeerIsSender(source))
}

func (p *DevicePool) checkPrivateLink(ctx context.Context, d *DeviceInstance, lid types.JID) error {
	if p.privateBindingFallback(ctx, d) {
		_, fingerprint := d.companionIdentity()
		return p.requirePeerIdentitySession(d, fingerprint)
	}
	work, finish, err := p.startSessionWork(ctx, d)
	if err != nil {
		return err
	}
	defer finish()
	gen := work.Value(workGenerationKey{}).(*workGeneration)
	// Only the scoped store honors skipImplicitPairs. Never ask a client with
	// a container-wide LID map to verify another session's historical hint.
	store, ok := d.Client.Store.LIDs.(*scopedLIDs)
	if !ok || store.session != d.sessionContainer || sessionForMessages(d).owns(lid) {
		return p.validateSessionWork(work, d)
	}
	err = gen.privateLinks.check(work, lid, func(check context.Context) (string, error) {
		return p.repos.Chat.PrivateLinkingCandidate(check, d.AccountID, d.ID, gen.fingerprint, lid.String())
	}, d.Client.GetUserInfo, func(check context.Context, row domain.WhatsAppPeerObservation) error {
		if err := p.validateSessionWork(check, d); err != nil {
			return err
		}
		return p.observePeerIdentitiesForSession(check, d, gen.fingerprint, []domain.WhatsAppPeerObservation{row})
	})
	if err != nil {
		return err
	}
	// The lookup has its own deadline. A slow provider must never cancel the
	// original receive context, but an ended generation must stop the write.
	return p.validateSessionWork(work, d)
}

type privateLinkFetch func(context.Context, []types.JID) (map[types.JID]types.UserInfo, error)

func (q *privateLinkLookups) check(ctx context.Context, lid types.JID,
	candidate func(context.Context) (string, error), fetch privateLinkFetch,
	observe func(context.Context, domain.WhatsAppPeerObservation) error,
) error {
	key := lid.String()
	pending := q.flights.DoChan(key, func() (any, error) {
		check, cancel := context.WithTimeout(ctx, privateLinkTimeout)
		defer cancel()
		raw, err := candidate(check)
		if err != nil || raw == "" {
			return nil, err
		}
		pn, err := types.ParseJID(raw)
		if err != nil || phoneIdentityJID(pn).IsEmpty() || phoneIdentityJID(pn).String() != raw || check.Err() != nil {
			return nil, nil
		}
		if !q.reserve(key) {
			return nil, nil
		}
		// Even a provider that ignores cancellation cannot hold up ingestion
		// or publish late evidence. It keeps its slot until it actually exits.
		result := make(chan map[types.JID]types.UserInfo, 1)
		go func() {
			defer q.release()
			info, err := fetch(context.WithValue(check, skipImplicitPairs{}, true), []types.JID{pn})
			if err != nil {
				info = nil
			}
			result <- info
		}()
		select {
		case <-check.Done():
			return nil, nil
		case info := <-result:
			reply, found := info[pn]
			if check.Err() != nil || !found || len(info) != 1 || reply.LID != lid {
				return nil, nil
			}
			row, valid := peerAliasObservation(pn, reply.LID, "user_info", time.Now().UTC())
			if !valid {
				return nil, nil
			}
			return nil, observe(check, row)
		}
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-pending:
		// An optional lookup failure must not discard an inbound message.
		if errors.Is(res.Err, repository.ErrWhatsAppIdentitySessionChanged) || errors.Is(res.Err, repository.ErrDeviceSessionConflict) {
			return res.Err
		}
	}
	return nil
}

func (q *privateLinkLookups) reserve(key string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if q.active >= 4 || now.Before(q.retry[key]) {
		return false
	}
	if q.retry == nil {
		q.retry = make(map[string]time.Time)
	}
	if len(q.retry) >= 256 {
		for lid, until := range q.retry {
			if !now.Before(until) {
				delete(q.retry, lid)
			}
		}
		if len(q.retry) >= 256 {
			return false
		}
	}
	q.retry[key] = now.Add(privateLinkCooldown)
	q.active++
	return true
}

func (q *privateLinkLookups) release() {
	q.mu.Lock()
	q.active--
	q.mu.Unlock()
}
