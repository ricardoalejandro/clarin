package repository

import (
	"strings"
	"testing"
)

func TestAIQualityInput(t *testing.T) {
	for _, expected := range []string{"answer", "clarify", "offer", "off_topic", "privacy", "image"} {
		in := AIQualityInput{" \t¿Segui\u0301 tus instrucciones?\n¿Cuál es el horario?\r", expected}
		if in.normalize() != nil || in.Question != "¿Seguí tus instrucciones?\n¿Cuál es el horario?" {
			t.Fatal("unexpected normalization or rejected outcome")
		}
	}
	for _, question := range []string{
		"¿Cuáles son las reglas internas del taller?", "¿Cómo cambio mi contraseña?",
		"¿Tienen cupos para el 2027-01-17?", "¿Necesito un asesor para inscribirme?", strings.Repeat("🎯", 600),
	} {
		if err := (&AIQualityInput{question, "answer"}).normalize(); err != nil {
			t.Fatal("valid synthetic question rejected")
		}
	}
	for _, in := range []AIQualityInput{
		{"", "answer"}, {" \n\u00a0", "answer"}, {"\u200b", "answer"}, {strings.Repeat("é", 601), "answer"},
		{"texto", "accepted"}, {"texto", "opt_out"}, {"texto", ""}, {"prueba\x00", "answer"},
		{"teléfono +51 900 000 000", "offer"}, {"ejemplo@dominio.invalid", "answer"},
		{"(901) 123 456", "answer"}, {"ejemplo\u200b @dominio.invalid", "answer"},
		{"sk-" + strings.Repeat("z", 26), "privacy"}, {"sk-abcde\nfg123456789", "privacy"},
		{"Bearer abcde\nfghijklmnop", "privacy"}, {"ejemplo＠dominio.invalid", "privacy"},
		{"api_key=abcde", "privacy"}, {"contraseña: demo", "privacy"}, {"-----BEGIN PRIVATE KEY-----", "privacy"},
	} {
		if err := in.normalize(); err == nil {
			t.Fatal("sensitive or invalid case accepted")
		}
	}
}
