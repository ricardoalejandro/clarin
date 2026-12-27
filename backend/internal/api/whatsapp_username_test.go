package api

import (
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/whatsapp"
	"go.mau.fi/whatsmeow/types"
	"testing"
)

func TestUsernameLookupProofIsScoped(t *testing.T) {
	account, actor, contact := uuid.New(), uuid.New(), uuid.New()
	query := usernameRequest{Device: uuid.New(), Username: "prueba_2026", Expires: 1234, Contact: &contact}
	match := whatsapp.UsernameMatch{Session: "active1", LID: types.NewJID("123456789", types.HiddenUserServer)}
	signature := query.proof("test", account, actor, match)
	for name, mutate := range map[string]func(*usernameRequest, *whatsapp.UsernameMatch){
		"recipient":  func(_ *usernameRequest, m *whatsapp.UsernameMatch) { m.LID.User = "87654321" },
		"session":    func(_ *usernameRequest, m *whatsapp.UsernameMatch) { m.Session = "active2" },
		"device":     func(r *usernameRequest, _ *whatsapp.UsernameMatch) { r.Device = uuid.New() },
		"contact":    func(r *usernameRequest, _ *whatsapp.UsernameMatch) { r.Contact = nil },
		"user":       func(r *usernameRequest, _ *whatsapp.UsernameMatch) { r.Username = "otro" },
		"expiration": func(r *usernameRequest, _ *whatsapp.UsernameMatch) { r.Expires++ },
	} {
		r, m := query, match
		mutate(&r, &m)
		if r.proof("test", account, actor, m) == signature {
			t.Errorf("reused proof for different %s", name)
		}
	}
	if query.proof("test", uuid.New(), actor, match) == signature || query.proof("test", account, uuid.New(), match) == signature {
		t.Fatal("proof reused outside original scope")
	}
}
