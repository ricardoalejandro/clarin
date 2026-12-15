package repository

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNoticePurposeRequiresItsOwnPermission(t *testing.T) {
	id := uuid.New()
	delegated := NoticeInput{Key: uuid.New(), EventID: "verified", RecipientID: id, Body: "Reunión", Purpose: "reminder"}
	team := delegated
	team.Team, team.RecipientID, team.Purpose = true, uuid.Nil, "team_notice"
	proactive := NoticeInput{Key: uuid.New(), RecipientID: id, Body: "Horario", Purpose: "work_suggestion"}
	test := proactive
	test.Body, test.Purpose = "Test de prueba", "test"
	for _, tc := range []struct {
		d    NoticeDirectory
		want []bool
	}{
		{NoticeDirectory{}, []bool{false, false, false, false}},
		{NoticeDirectory{Team: true}, []bool{false, true, false, false}},
		{NoticeDirectory{Delegated: true}, []bool{true, false, false, false}},
		{NoticeDirectory{Proactive: true}, []bool{false, false, true, true}},
	} {
		for i, in := range []NoticeInput{delegated, team, proactive, test} {
			if tc.d.permits(in) != tc.want[i] {
				t.Fatalf("unexpected grant %d: %+v", i, tc.d)
			}
		}
	}
	d := NoticeDirectory{Proactive: true, Delegated: true, Team: true}
	now := time.Now()
	proactive.SendAt = &now
	test.Body = "Otro contenido"
	team.RecipientID = id
	delegated.EventID = ""
	for _, in := range []NoticeInput{delegated, team, proactive, test} {
		if d.permits(in) {
			t.Fatalf("accepted invalid %s", in.Purpose)
		}
	}
}

func TestNoticeAttributionAndProjection(t *testing.T) {
	member := uuid.New()
	n := NoticeResult{requester: &member, Author: "Ana", body: "Reunión a las 5", Code: "12AB34CD",
		SendAt:     time.Date(2027, 3, 1, 20, 0, 0, 0, time.UTC),
		Recipients: []NoticeRecipient{{Name: "Ana", phone: "private-number"}, {Name: "Bruno"}}}
	if got := n.message("Bruno"); got != "De Ana para Bruno\n\nReunión a las 5" {
		t.Error(got)
	}
	preview := n.previewText()
	for _, item := range []string{"15:00:00 (Lima)", "Ana, Bruno", "CONFIRMAR 12AB34CD", "CANCELAR 12AB34CD"} {
		if !strings.Contains(preview, item) {
			t.Errorf("preview missing %q", item)
		}
	}
	encoded, err := json.Marshal(n)
	if err != nil || strings.Contains(string(encoded), "private-number") || strings.Contains(string(encoded), "Reunión") {
		t.Fatal("private fields leaked in status")
	}
	n.requester = nil
	if !strings.HasPrefix(n.message("Bruno"), "Dot · Asistente") {
		t.Fatal("suggestion was attributed to a person")
	}
	n.body, n.Purpose = "Test de prueba", "test"
	if n.message("Ana") != "Test de prueba" {
		t.Fatal("test must be sent verbatim")
	}
}
