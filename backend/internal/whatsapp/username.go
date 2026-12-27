package whatsapp

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

var (
	ErrUsernameNotFound    = errors.New("usuario no encontrado")
	ErrUsernameKey         = errors.New("clave requerida o incorrecta")
	ErrUsernameLimit       = errors.New("consulta limitada por WhatsApp")
	ErrUsernameUnavailable = errors.New("consulta de usuario no disponible")
	usernameKeyPattern     = regexp.MustCompile(`^([0-9]{4}|[A-Z0-9]{6})$`)
)

func ValidUsernameKey(key string) bool { return key == "" || usernameKeyPattern.MatchString(key) }

// Isolate the missing upstream operation here until whatsmeow#1414 ships.
// A username is an exact contact query. Never send it through the phone API.
func usernameQuery(handle, key string) whatsmeow.DangerousInfoQuery {
	attrs := waBinary.Attrs{"username": handle}
	if key != "" {
		attrs["pin"] = key
	}
	query := waBinary.Node{Tag: "query", Content: []waBinary.Node{
		{Tag: "contact", Attrs: waBinary.Attrs{"addressing_mode": "lid"}},
		{Tag: "business", Content: []waBinary.Node{{Tag: "verified_name"}}},
	}}
	user := waBinary.Node{Tag: "user", Content: []waBinary.Node{{Tag: "contact", Attrs: attrs}}}
	list := waBinary.Node{Tag: "list", Content: []waBinary.Node{user}}
	sync := waBinary.Node{Tag: "usync", Attrs: waBinary.Attrs{"sid": uuid.NewString(), "context": "interactive", "mode": "query", "index": "0", "last": "true"}, Content: []waBinary.Node{query, list}}
	return whatsmeow.DangerousInfoQuery{Namespace: "usync", Type: "get", To: types.ServerJID, NoRetry: true, Timeout: 8 * time.Second, Content: []waBinary.Node{sync}}
}

func parseUsernameReply(reply *waBinary.Node, handle string) (types.JID, error) {
	if reply == nil {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	if failure, ok := reply.GetOptionalChildByTag("usync", "result", "contact", "error"); ok {
		switch failure.AttrGetter().OptionalInt("code") {
		case 42901, 42902, 429:
			return types.EmptyJID, ErrUsernameLimit
		}
		return types.EmptyJID, ErrUsernameUnavailable
	}
	list, ok := reply.GetOptionalChildByTag("usync", "list")
	if !ok {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	users := list.GetChildren()
	if len(users) == 0 {
		return types.EmptyJID, ErrUsernameNotFound
	}
	if len(users) != 1 || users[0].Tag != "user" {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	contact, ok := users[0].GetOptionalChildByTag("contact")
	if !ok {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	if contact.AttrGetter().OptionalString("type") == "out" {
		return types.EmptyJID, ErrUsernameNotFound
	}
	got := strings.TrimPrefix(contact.AttrGetter().OptionalString("username"), "@")
	if got != "" && !strings.EqualFold(got, handle) {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	lid := users[0].AttrGetter().OptionalJIDOrEmpty("jid").ToNonAD()
	if lid.IsEmpty() {
		return types.EmptyJID, ErrUsernameKey
	}
	if !transportAddress(lid, types.HiddenUserServer) {
		return types.EmptyJID, ErrUsernameUnavailable
	}
	return lid, nil
}

type UsernameMatch struct {
	LID     types.JID
	Session string
}

func (p *DevicePool) LookupUsername(ctx context.Context, account, device uuid.UUID, handle, key string) (UsernameMatch, error) {
	var out UsernameMatch
	handle, err := domain.NormalizeWhatsAppUsername(handle)
	if err != nil || !ValidUsernameKey(key) {
		return out, ErrUsernameUnavailable
	}
	ctx, release, err := p.retainDeviceOperation(ctx, account, device)
	if err != nil {
		return out, err
	}
	defer release()
	d, err := p.reportDevice(account, device)
	if err != nil {
		return out, err
	}
	session, err := p.DeviceIdentitySession(ctx, account, device)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	resp, err := d.Client.DangerousInternals().SendIQ(ctx, usernameQuery(handle, key))
	if err != nil {
		return out, ErrUsernameUnavailable
	}
	if err = p.requirePeerIdentitySession(d, session); err != nil {
		return out, err
	}
	lid, err := parseUsernameReply(resp, handle)
	if err != nil {
		return out, err
	}
	if lid == d.Client.Store.LID.ToNonAD() {
		return out, ErrUsernameUnavailable
	}
	return UsernameMatch{LID: lid, Session: session}, nil
}
func (p *DevicePool) RecordOpenedUsername(ctx context.Context, account, device uuid.UUID, match UsernameMatch, handle string) error {
	d, err := p.reportDevice(account, device)
	if err != nil {
		return err
	}
	at := time.Now().UTC()
	return p.observePeerIdentitiesForSession(ctx, d, match.Session, []domain.WhatsAppPeerObservation{peerObservation(match.LID, types.EmptyJID, "usync_check", &at, map[string]string{"username": handle})})
}
