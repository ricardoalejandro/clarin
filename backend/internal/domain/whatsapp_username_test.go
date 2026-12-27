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
