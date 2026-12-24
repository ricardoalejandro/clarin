package whatsapp

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/naperu/clarin/internal/repository"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

// Never expose SQLStore's container-wide LIDMap to a live client. The DB is
// the only cache: there is no stale reverse index on another replica.
type scopedLIDs struct {
	session    *activeDeviceContainer
	generation atomic.Int64
}

type skipImplicitPairs struct{}

var _ store.LIDStore = (*scopedLIDs)(nil)
var errPair = errors.New("invalid WhatsApp transport pair")

func (m *scopedLIDs) scope() (repository.TransportScope, error) {
	c := m.session
	s := c.identity.Load()
	if s == nil || c.pool == nil || c.pool.repos == nil || c.pool.repos.Chat == nil || c.revocationRecorded() {
		return repository.TransportScope{}, repository.ErrWhatsAppIdentitySessionChanged
	}
	d := c.pool.GetDevice(c.deviceID)
	if d == nil || d.sessionContainer != c || d.AccountID != c.accountID || d.isRetired() {
		return repository.TransportScope{}, repository.ErrWhatsAppIdentitySessionChanged
	}
	return repository.TransportScope{Account: c.accountID, Device: c.deviceID, Fingerprint: s.fingerprint, Generation: m.generation.Load()}, nil
}

func (m *scopedLIDs) pin(g int64) error {
	if g <= 0 || (!m.generation.CompareAndSwap(0, g) && m.generation.Load() != g) {
		return repository.ErrWhatsAppIdentitySessionChanged
	}
	return nil
}

func (m *scopedLIDs) get(ctx context.Context, keys []string) (map[string]types.JID, error) {
	scope, err := m.scope()
	if err != nil {
		return nil, err
	}
	pairs, g, err := m.session.pool.repos.Chat.TransportPairs(ctx, scope, keys)
	if err != nil {
		return nil, err
	}
	if err = m.pin(g); err != nil {
		return nil, err
	}
	result := make(map[string]types.JID, len(pairs)*2)
	for _, p := range pairs {
		lid, e := types.ParseJID(p.LID)
		if e != nil {
			return nil, errPair
		}
		pn, e := types.ParseJID(p.PN)
		if e != nil {
			return nil, errPair
		}
		result[p.PN], result[p.LID] = lid, pn
	}
	return result, nil
}

func (m *scopedLIDs) one(ctx context.Context, j types.JID, server string) (types.JID, error) {
	if j.Server != server || j.IsEmpty() {
		return types.EmptyJID, errPair
	}
	key := j.ToNonAD().String()
	pairs, err := m.get(ctx, []string{key})
	if err != nil {
		return types.EmptyJID, err
	}
	out := pairs[key]
	if !out.IsEmpty() {
		out.Device = j.Device
	}
	return out, nil
}

func (m *scopedLIDs) GetPNForLID(ctx context.Context, j types.JID) (types.JID, error) {
	return m.one(ctx, j, types.HiddenUserServer)
}
func (m *scopedLIDs) GetLIDForPN(ctx context.Context, j types.JID) (types.JID, error) {
	return m.one(ctx, j, types.DefaultUserServer)
}
func (m *scopedLIDs) GetManyLIDsForPNs(ctx context.Context, pns []types.JID) (map[types.JID]types.JID, error) {
	keys := make([]string, 0, len(pns))
	for _, j := range pns {
		if j.Server == types.DefaultUserServer && !j.IsEmpty() {
			keys = append(keys, j.ToNonAD().String())
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	pairs, err := m.get(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[types.JID]types.JID, len(keys))
	for _, j := range pns {
		if lid, ok := pairs[j.ToNonAD().String()]; ok && j.Server == types.DefaultUserServer {
			lid.Device = j.Device
			out[j] = lid
		}
	}
	return out, nil
}

func transportAddress(j types.JID, server string) bool {
	if j.Server != server || j.User == "" || len(j.User) > 32 {
		return false
	}
	for _, digit := range j.User {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}
func (m *scopedLIDs) put(ctx context.Context, values []store.LIDMapping, direct bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Historical observations are processed with their actual provenance by
	// walkPeerHistory. GetUserInfo is validated after the SDK call returns.
	if skip, _ := ctx.Value(skipImplicitPairs{}).(bool); skip || len(values) == 0 {
		return nil
	}
	scope, err := m.scope()
	if err != nil {
		return err
	}
	pairs := make([]repository.TransportPair, 0, len(values))
	for _, v := range values {
		if !transportAddress(v.PN, types.DefaultUserServer) || !transportAddress(v.LID, types.HiddenUserServer) {
			if direct {
				return errPair
			}
			continue
		}
		pairs = append(pairs, repository.TransportPair{PN: v.PN.ToNonAD().String(), LID: v.LID.ToNonAD().String()})
	}
	if len(pairs) == 0 {
		return nil
	}
	g, err := m.session.pool.repos.Chat.StoreTransportPairs(ctx, scope, pairs, direct)
	if err != nil {
		return err
	}
	return m.pin(g)
}
func (m *scopedLIDs) PutLIDMapping(ctx context.Context, lid, pn types.JID) error {
	return m.put(ctx, []store.LIDMapping{{PN: pn, LID: lid}}, true)
}
func (m *scopedLIDs) PutManyLIDMappings(ctx context.Context, pairs []store.LIDMapping) error {
	return m.put(ctx, pairs, false)
}

func inboundPrivateLID(s types.MessageSource) string {
	if s.IsFromMe || s.IsGroup || s.Chat.Server == types.GroupServer || !transportAddress(s.Sender, types.HiddenUserServer) {
		return ""
	}
	return s.Sender.ToNonAD().String()
}

func (p *DevicePool) bindTransportSession(ctx context.Context, d *DeviceInstance) error {
	g, err := p.repos.Chat.EnsureWhatsAppIdentitySession(ctx, d.AccountID, d.ID, deviceSessionFingerprint(d.Client.Store))
	if err != nil {
		return err
	}
	if scoped, ok := d.Client.Store.LIDs.(*scopedLIDs); ok {
		if err = scoped.pin(g); err != nil {
			return err
		}
		dev := d.Client.Store
		scope := repository.TransportScope{Account: d.AccountID, Device: d.ID, Fingerprint: deviceSessionFingerprint(dev), Generation: g}
		if err = p.repos.Chat.InitializeTransport(ctx, scope); err != nil {
			return err
		}
		// The SDK attempts to persist the own pair immediately after QR Save,
		// before the new epoch exists. Repeat it inside the bound session.
		if dev.ID != nil && !dev.LID.IsEmpty() {
			return p.repos.Chat.StoreOwnTransport(ctx, scope, dev.ID.ToNonAD().String(), dev.LID.ToNonAD().String())
		}
		return nil
	}
	return repository.ErrWhatsAppIdentitySessionChanged
}
