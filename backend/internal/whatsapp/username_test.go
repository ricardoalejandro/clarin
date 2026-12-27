package whatsapp

import (
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
	"testing"
)

func TestUsernameReplyRequiresLID(t *testing.T) {
	for _, tc := range []struct {
		server, name, kind string
		want               error
	}{
		{types.HiddenUserServer, "Prueba.123", "in", nil},
		{types.DefaultUserServer, "Prueba.123", "in", ErrUsernameUnavailable},
		{types.HiddenUserServer, "otro", "in", ErrUsernameUnavailable},
		{"", "", "in", ErrUsernameKey}, {"", "", "out", ErrUsernameNotFound},
	} {
		attrs := waBinary.Attrs{}
		if tc.server != "" {
			attrs["jid"] = types.NewJID("123456789", tc.server)
		}
		c := waBinary.Node{Tag: "contact", Attrs: waBinary.Attrs{"type": tc.kind, "username": tc.name}}
		u := waBinary.Node{Tag: "user", Attrs: attrs, Content: []waBinary.Node{c}}
		list := waBinary.Node{Tag: "list", Content: []waBinary.Node{u}}
		result := waBinary.Node{Content: []waBinary.Node{{Tag: "usync", Content: []waBinary.Node{list}}}}
		got, err := parseUsernameReply(&result, "prueba.123")
		if err != tc.want || (err == nil && got.String() != "123456789@lid") {
			t.Errorf("%v %v %v", tc, got, err)
		}
	}
}
