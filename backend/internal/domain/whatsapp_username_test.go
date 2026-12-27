package domain

import "testing"

func TestWhatsAppUsername(t *testing.T) {
	for _, bad := range []string{"@", "ab", "1234567", "test@email.com", "a.b.", "a..b", "@@abcd", "ab cd", "www.aaaa", "a.com", "1234@lid", "+51999999999"} {
		if _, e := NormalizeWhatsAppUsername(bad); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if got, e := NormalizeWhatsAppUsername(" @Ejemplo.123_456 "); e != nil || got != "Ejemplo.123_456" {
		t.Fatal(got, e)
	}
}

func TestUsernameLookupEligibility(t *testing.T) {
	for _, jid := range []string{"manual_a-b@clarin.contact", "98765432101@lid", "51123456789@s.whatsapp.net"} {
		c := Contact{JID: jid, WhatsAppHandle: WhatsAppHandle{WhatsAppUsername: "Clara.1"}}
		if !c.CanLookupWhatsAppUsername() {
			t.Fatalf("lookup unavailable for %s", jid)
		}
		phone := "51912345678"
		for _, deny := range []func(*Contact){
			func(c *Contact) { c.IsGroup = true },
			func(c *Contact) { c.DoNotContact = true },
			func(c *Contact) { c.Phone = &phone },
			func(c *Contact) { c.ExtraPhones = []ContactPhone{{}} },
			func(c *Contact) { c.JID = "123@g.us" },
			func(c *Contact) { c.JID = "manual_xyz@clarin.contact" },
			func(c *Contact) { c.WhatsAppUsername = "" },
			func(c *Contact) { c.WhatsAppUsername = "1234567" },
		} {
			invalid := c
			deny(&invalid)
			if invalid.CanLookupWhatsAppUsername() {
				t.Fatal("ineligible contact was offered a lookup")
			}
		}
	}
}
