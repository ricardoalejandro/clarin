package whatsapp

import (
	"errors"
	"testing"

	"github.com/naperu/clarin/internal/repository"
)

func TestLineAvatarUsesOnlyPairedIdentity(t *testing.T) {
	const own = "51900000001@s.whatsapp.net"
	const companion = "51900000001:8@s.whatsapp.net"
	const session = "paired-session"
	for _, address := range []string{companion, own} {
		jid, err := lineAvatarJID(address, session, own, session)
		if err != nil || jid.String() != own || jid.Device != 0 {
			t.Fatalf("invalid normalized sender: %v", err)
		}
	}
	for _, scenario := range [][4]string{
		{companion, session, "51900000002@s.whatsapp.net", session},
		{companion, session, own, "repaired"},
		{companion, "", own, ""},
		{"", session, "", session},
		{"12003001@g.us", session, "12003001@g.us", session},
		{"70001@lid", session, "70001@lid", session},
	} {
		jid, err := lineAvatarJID(scenario[0], scenario[1], scenario[2], scenario[3])
		if !errors.Is(err, repository.ErrWhatsAppIdentitySessionChanged) || !jid.IsEmpty() {
			t.Fatal("unverified identity was allowed to select a profile photo")
		}
	}
}
