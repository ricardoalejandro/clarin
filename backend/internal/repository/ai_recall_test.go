package repository

import (
	"slices"
	"strings"
	"testing"
)

func TestAIRecallTerms(t *testing.T) {
	for _, tc := range []struct {
		question string
		want     []string
	}{
		{"Sí, 🙏", nil},
		{"%_.* (Tiempo) 'Cerámica' CERA\u0301MICA /ceramica/", []string{"tiempo", "ceramica"}},
		{"Cerámica, gracias por preguntar dónde puedo ver horarios sobre dibujo en acuarela.", []string{"ceramica", "gracias", "preguntar", "sobre", "dibujo", "acuarela"}},
		{"aula " + strings.Repeat("z", 65) + " 019999888777", []string{"aula"}},
	} {
		if got := recallTerms(tc.question); !slices.Equal(got, tc.want) {
			t.Errorf("recallTerms(%q)=%q, want %q", tc.question, got, tc.want)
		}
	}
	if recallPattern(nil) != "" || recallPattern(recallTerms("¿Hora?")) != `\m(?:h[oó]r[aá])\M` {
		t.Error("expected empty or bounded whole-word recall")
	}
}
