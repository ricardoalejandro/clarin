package whatsapp

import (
	"context"
	"errors"
	"log"

	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// A definitive pre-transport refusal. Never retry a user-approved message to
// a different recipient based on the provider container's shared LID cache.
var ErrMCPDestinationUnverified = errors.New("no se pudo verificar la identidad del destinatario en esta conversación")

type mcpPeerFacts struct {
	PN, LID             types.JID // proven for this exact account, device, session and chat
	CachedLID, CachedPN types.JID // hints only; never authorize a destination
}

// Only bounded reason codes. Do not log the peer, the payload, session keys
// or provider response. All failures use the same external error.
func refuseMCPDestination(reason string) (types.JID, error) {
	log.Printf("[MCP] transport_refused reason=%s", reason)
	return types.EmptyJID, ErrMCPDestinationUnverified
}

func mcpPeerTarget(requested types.JID, f mcpPeerFacts) (types.JID, error) {
	requested = requested.ToNonAD()
	var dest types.JID
	switch requested.Server {
	case types.GroupServer:
		return requested, nil // caller enforces verified membership and group binding
	case types.DefaultUserServer:
		if requested.IsEmpty() || f.PN != requested || f.LID.IsEmpty() || f.LID.Server != types.HiddenUserServer {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
		dest = f.LID
	case types.HiddenUserServer:
		if requested.IsEmpty() || (!f.LID.IsEmpty() && f.LID != requested) {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
		dest = requested
	default:
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	if !f.CachedLID.IsEmpty() && f.CachedLID.ToNonAD() != dest {
		return refuseMCPDestination("forward_conflict")
	}
	if !f.CachedPN.IsEmpty() && f.CachedPN.ToNonAD() != f.PN {
		return refuseMCPDestination("inverse_conflict")
	}
	return dest, nil
}

func (p *DevicePool) mcpTransportTarget(ctx context.Context, instance *DeviceInstance, requested types.JID, lookup bool) (types.JID, error) {
	requested = requested.ToNonAD()
	actor, ok := domain.MessageSendContextFrom(ctx)
	if !ok || instance == nil || actor.AccountID != instance.AccountID || actor.BindingRevision == nil || instance.Client == nil || instance.Client.Store == nil || instance.Client.Store.LIDs == nil {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	fp := deviceSessionFingerprint(instance.Client.Store)
	if actor.DeviceSessionFingerprint == "" || actor.DeviceSessionFingerprint != fp || p.requirePeerIdentitySession(instance, fp) != nil {
		return refuseMCPDestination("session_changed")
	}
	if requested.Server == types.GroupServer {
		return requested, nil
	}
	var verified bool
	read := func() (mcpPeerFacts, error) {
		pn, lid, trusted, e := p.repos.Chat.MCPChatPeerEvidence(ctx, instance.AccountID, instance.ID, actor.ChatID, *actor.BindingRevision, requested.String(), fp)
		verified = trusted
		f := mcpPeerFacts{}
		if e != nil {
			return f, e
		}
		if pn != "" {
			f.PN, e = types.ParseJID(pn)
			if e != nil {
				return f, e
			}
		}
		if lid != "" {
			f.LID, e = types.ParseJID(lid)
		}
		return f, e
	}
	f, e := read()
	if e != nil {
		return refuseMCPDestination("chat_changed")
	}
	if requested.Server == types.DefaultUserServer && !verified {
		if !lookup {
			return refuseMCPDestination("proof_missing")
		}
		// An undated FULL is only a hint. Verify the exact requested phone
		// once, outside a DB transaction. A changed peer requires a new request.
		previous := f.LID
		results, err := p.getUserInfoWithIdentity(ctx, instance, []types.JID{requested}, fp)
		if err != nil {
			return refuseMCPDestination("provider_lookup_failed")
		}
		result, ok := results[requested]
		if !ok || !transportAddress(result.LID, types.HiddenUserServer) {
			return refuseMCPDestination("provider_pair_missing")
		}
		confirmed := result.LID.ToNonAD()
		if f, e = read(); e != nil || !verified || f.LID != confirmed || (!previous.IsEmpty() && previous != confirmed) {
			return refuseMCPDestination("provider_pair_changed")
		}
	}
	if requested.Server == types.HiddenUserServer && !f.PN.IsEmpty() && !verified {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	dest := f.LID
	if requested.Server == types.HiddenUserServer {
		dest = requested
	}
	if scoped, ok := instance.Client.Store.LIDs.(*scopedLIDs); ok {
		// Read both directions in a single snapshot. In particular, a
		// reassignment cannot look like two independent cache misses.
		pairs, err := scoped.get(ctx, []string{f.PN.String(), dest.String()})
		if err != nil {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
		f.CachedLID = pairs[f.PN.String()]
		f.CachedPN = pairs[dest.String()]
		if !f.PN.IsEmpty() && (f.CachedLID.IsEmpty() || f.CachedPN.IsEmpty()) {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
	} else {
		if !f.PN.IsEmpty() {
			f.CachedLID, e = instance.Client.Store.LIDs.GetLIDForPN(ctx, f.PN)
			if e != nil {
				return types.EmptyJID, ErrMCPDestinationUnverified
			}
		}
		if !dest.IsEmpty() {
			f.CachedPN, e = instance.Client.Store.LIDs.GetPNForLID(ctx, dest)
			if e != nil {
				return types.EmptyJID, ErrMCPDestinationUnverified
			}
		}
	}
	if actor.DeviceSessionFingerprint == "" || actor.DeviceSessionFingerprint != fp || p.requirePeerIdentitySession(instance, fp) != nil {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	if !repository.MCPEventPeerMatches(ctx, dest.String()) {
		return refuseMCPDestination("event_peer_changed")
	}
	return mcpPeerTarget(requested, f)
}

// whatsmeow rewrites a PN to a LID from the provider store before its first
// send. Supply the verified LID directly. Both preflight and final validation
// must agree; the actual provider call happens at most once, including on 463.
func deliverMCPChatOnce(approved types.JID, resolve func(bool) (types.JID, error), authorize func(types.JID) error, send func(types.JID) (whatsmeow.SendResponse, error)) (whatsmeow.SendResponse, types.JID, error) {
	to, e := resolve(true)
	if e != nil {
		return whatsmeow.SendResponse{}, types.EmptyJID, e
	}
	if e = authorize(to); e != nil {
		return whatsmeow.SendResponse{}, types.EmptyJID, e
	}
	current, e := resolve(false)
	if e != nil || current != to {
		return whatsmeow.SendResponse{}, types.EmptyJID, ErrMCPDestinationUnverified
	}
	resp, e := send(to)
	return resp, approved, e
}
