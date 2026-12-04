package whatsapp

import (
	"context"
	"errors"

	"github.com/naperu/clarin/internal/domain"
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
	if (!f.CachedLID.IsEmpty() && f.CachedLID.ToNonAD() != dest) || (!f.CachedPN.IsEmpty() && f.CachedPN.ToNonAD() != f.PN) {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	return dest, nil
}

func (p *DevicePool) mcpTransportTarget(ctx context.Context, instance *DeviceInstance, requested types.JID, lookup bool) (types.JID, error) {
	requested = requested.ToNonAD()
	actor, ok := domain.MessageSendContextFrom(ctx)
	if !ok || actor.AccountID != instance.AccountID || actor.BindingRevision == nil || instance.Client == nil || instance.Client.Store == nil || instance.Client.Store.LIDs == nil {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	fp := deviceSessionFingerprint(instance.Client.Store)
	if actor.DeviceSessionFingerprint == "" || actor.DeviceSessionFingerprint != fp || p.requirePeerIdentitySession(instance, fp) != nil {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	if requested.Server == types.GroupServer {
		return requested, nil
	}
	read := func() (mcpPeerFacts, error) {
		pn, lid, e := p.repos.Chat.MCPChatPeerPair(ctx, instance.AccountID, instance.ID, actor.ChatID, *actor.BindingRevision, requested.String(), fp)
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
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	if lookup && requested.Server == types.DefaultUserServer && f.LID.IsEmpty() {
		// The existing device performs a provider lookup on the approved PN, with
		// no message content. Its authenticated response supplies the scoped fact.
		if _, e = p.getUserInfoWithIdentity(ctx, instance, []types.JID{requested}, fp); e != nil {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
		if f, e = read(); e != nil {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
	}
	if !f.PN.IsEmpty() {
		f.CachedLID, e = instance.Client.Store.LIDs.GetLIDForPN(ctx, f.PN)
		if e != nil {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
	}
	dest := f.LID
	if requested.Server == types.HiddenUserServer {
		dest = requested
	}
	if !dest.IsEmpty() {
		f.CachedPN, e = instance.Client.Store.LIDs.GetPNForLID(ctx, dest)
		if e != nil {
			return types.EmptyJID, ErrMCPDestinationUnverified
		}
	}
	if actor.DeviceSessionFingerprint == "" || actor.DeviceSessionFingerprint != fp || p.requirePeerIdentitySession(instance, fp) != nil {
		return types.EmptyJID, ErrMCPDestinationUnverified
	}
	return mcpPeerTarget(requested, f)
}

// whatsmeow rewrites a PN to a LID from its global cache before its first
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
