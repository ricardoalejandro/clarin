package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

func TestIdentifyTerms(t *testing.T) {
	const origin = "https://clarin.test"
	const id = "45de67fa-1000-4000-8000-000000000002"
	const path = "/dashboard/contacts?contact_id=" + id
	for _, text := range []string{id, strings.ToUpper(id), strings.ReplaceAll(id, "-", ""), "id: " + id, origin + path, path + "&utm_source=other"} {
		terms, err := identifyTerms(text, origin)
		if err != nil || len(terms) != 1 || terms[0].mode != "id" || terms[0].idPrefix != strings.ReplaceAll(id, "-", "") {
			t.Fatalf("invalid ID interpretation: %q %+v %v", text, terms, err)
		}
	}
	for _, text := range []string{"id:1234567", "id:hhh", "id:" + id + "1", "id:12-34aacc", "https://other.test" + path, "https://foo@clarin.test" + path, path + "&contact_id=" + id, "/dashboard/contacts?contact_id=short", "@", "%", "\\", "___", "@per%", "dni:12", strings.Repeat("x", 257), strings.Repeat("uno ", 13)} {
		if _, err := identifyTerms(text, origin); err == nil {
			t.Fatalf("allowed %q", text)
		}
	}
	for text, want := range map[string]string{"2 Mayo 25": "2|mayo|25", "A12": "a12", "  JAIME   0003 ": "jaime|0003", "jose\u0301": "josé", "Ana +51 900 000 003": "ana|+51900000003", "persona+qa@EXAMPLE.invalid": "persona+qa@example.invalid"} {
		terms, err := identifyTerms(text, origin)
		var got []string
		for _, term := range terms {
			got = append(got, term.text)
		}
		if err != nil || strings.Join(got, "|") != want {
			t.Fatal(text, terms, err)
		}
	}
}

func TestIdentifySearch(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	other, _ := privatePeerFixture(t, p)
	r := NewRepositories(p).Contact
	a := ReviewAccess{Account: account, Chats: true, Leads: true}
	one := reviewSyntheticContact(t, p, account, "José Prueba", "51900000003")
	two := reviewSyntheticContact(t, p, account, "", "")
	third := reviewSyntheticContact(t, p, account, "Sin Nombre", "")
	foreign := reviewSyntheticContact(t, p, other, "José Prueba", "51900000003")
	integrityExec(t, p, `UPDATE contacts SET last_name='García',dni='00123456',whatsapp_username='perfil_qa_83',company='Acme',email='persona+curso@example.invalid',ocupacion='Médico',distrito='La Peña',address='2 Mayo 25' WHERE id=$1`, one)
	integrityExec(t, p, `UPDATE contacts SET name=' ',short_name=E'\t',whatsapp_username='perfilxqax83',jid='418772233001@lid' WHERE id=$1`, two)
	integrityExec(t, p, `INSERT INTO contact_review_names(account_id,contact_id,label) VALUES($1,$2,'Antiguo Apellido')`, account, one)
	integrityExec(t, p, `INSERT INTO contact_phones(contact_id,phone) VALUES($1,'+1 (415) 555-0123')`, two)
	lookup := func(search string, o IdentifyOptions) *IdentifyPage {
		t.Helper()
		page, err := r.IdentifyContacts(context.Background(), a, domain.ContactFilter{Search: search, Limit: 50}, o)
		if err != nil {
			t.Fatalf("%q: %v", search, err)
		}
		return page
	}
	for _, tc := range []struct {
		query string
		want  uuid.UUID
		kind  string
	}{
		{"jose garcia", one, "name"}, {"Prueba José", one, "name"}, {"AcmE MEDICO", one, "company"}, {"pena", one, "district"}, {"2 Mayo 25", one, "address"},
		{"antiguo", one, "historical_name"}, {"00123456", one, "dni"}, {"dni:00123456", one, "dni"}, {"@perfil_qa_83", one, "username"}, {"perfil_qa_83", one, "username"},
		{"@perfil_", one, "username"}, {"persona+curso@example.invalid", one, "email"}, {"example.invalid", one, "email"}, {"900-000-003", one, "phone"},
		{"Jose 0003", one, "name"}, {"+1 (415) 555-0123", two, "extra_phone"}, {"0123", two, "extra_phone"}, {"nombre:Sin Nombre", third, "name"},
	} {
		page := lookup(tc.query, IdentifyOptions{})
		if page.Total != 1 || len(page.Contacts) != 1 || page.Contacts[0].ID != tc.want || len(page.Contacts[0].MatchReasons) == 0 || page.Contacts[0].MatchReasons[0].Kind != tc.kind {
			t.Errorf("unexpected result %q total=%d", tc.query, page.Total)
			if len(page.Contacts) > 0 {
				t.Log(page.Contacts[0].MatchReasons)
			}
		}
	}
	for _, text := range []string{"A12", "418772233001", "@perfilxqa_", "persona.curso@example.invalid", "persona_curso@example.invalid", foreign.String(), "abc%"} {
		if got := lookup(text, IdentifyOptions{}); got.Total != 0 {
			t.Errorf("unexpected hit for %q", text)
		}
	}
	all := lookup("", IdentifyOptions{})
	if all.Total != 3 || all.Snapshot == "" {
		t.Fatal("missing all or snapshot")
	}
	extra := lookup("", IdentifyOptions{MissingName: true})
	if extra.Total != 1 || extra.Contacts[0].ID != two || extra.Contacts[0].HasExtraPhone == nil || !*extra.Contacts[0].HasExtraPhone {
		t.Fatal("wrong extra-phone state")
	}
	if got := lookup("", IdentifyOptions{MissingPhone: true}); got.Total != 1 || got.Contacts[0].ID != third {
		t.Fatal("registered extra number was ignored")
	}
	if got := lookup("", IdentifyOptions{MissingPhone: true, MissingName: true}); got.Total != 0 {
		t.Fatal("filters must use AND")
	}
	integrityExec(t, p, `UPDATE contacts SET phone=NULL,jid='51920000003@s.whatsapp.net',name=NULL,last_name=NULL WHERE id=$1`, one)
	if got := lookup("", IdentifyOptions{MissingPhone: true, MissingName: true}); got.Total != 1 || got.Contacts[0].ID != one {
		t.Fatal("PN address is not a registered number")
	}
}

func TestIdentifyRelatedContactsJ01(t *testing.T) {
	f := reviewTwoLines(t)
	r := NewRepositories(f.db).Contact
	a := ReviewAccess{Account: f.account, Chats: true}
	o := IdentifyOptions{IncludeRelated: true}
	get := func(q string) *IdentifyPage {
		t.Helper()
		result, err := r.IdentifyContacts(f.ctx, a, domain.ContactFilter{Search: q, Limit: 1}, o)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	const phone = "+51 900 000 003"
	p := get(phone)
	if p.Total != 1 || p.RelatedTotal != 1 || p.Contacts[0].ID != f.a || p.Related[0].ID != f.b || p.Related[0].Phone != nil || p.Related[0].MatchReasons[0].Kind != "related" {
		t.Fatalf("wrong groups %d/%d", p.Total, p.RelatedTotal)
	}
	if got := get("0003"); got.RelatedTotal != 0 {
		t.Error("partial phone disclosed relation")
	}
	if got := get(f.b.String()); got.Total != 1 || got.RelatedTotal != 0 || got.Contacts[0].ID != f.b {
		t.Error("exact ID must stay direct")
	}
	if got := get("linea:Sur"); got.Total != 1 || got.Contacts[0].ID != f.b || got.Contacts[0].MatchReasons[0].Kind != "line" {
		t.Error("wrong chat line")
	}
	o.ChatLineID = &f.south
	if got := get(phone); got.Total != 0 || got.RelatedTotal != 1 {
		t.Error("line filter must apply to both sets")
	}
	o.ChatLineID = nil
	o.MissingPhone = true
	if got := get(phone); got.Total != 0 || got.RelatedTotal != 1 {
		t.Error("missing-phone filter must apply to both sets")
	}
	o.MissingPhone = false
	// The current generation can disclose an observed username only to
	// operators who can see Chats. A later explicit removal must win.
	chats := NewRepositories(f.db).Chat
	at := time.Now().UTC()
	observe := func(value string) {
		t.Helper()
		at = at.Add(time.Second)
		fact := domain.WhatsAppPeerObservation{JID: f.lid, LID: f.lid, Source: "usync_check", ObservedAt: &at, Fields: map[string]string{"username": value}}
		if _, err := chats.ObserveWhatsAppPeersForSession(f.ctx, f.account, f.south, "synthetic-private-session", []domain.WhatsAppPeerObservation{fact}); err != nil {
			t.Fatal(err)
		}
	}
	observe("QA_Observed")
	if got := get("@qa_observed"); got.Total != 1 || got.Contacts[0].ID != f.b {
		t.Fatal("missing current username")
	}
	a.Chats = false
	if got := get("@qa_observed"); got.Total != 0 {
		t.Fatal("observed username leaked")
	}
	a.Chats = true
	observe("")
	if got := get("@qa_observed"); got.Total != 0 {
		t.Fatal("deleted username matched")
	}
	a.Chats = false
	if got := get(phone); got.Total != 1 || got.RelatedTotal != 0 || got.CanSearchChats {
		t.Error("permission leak")
	}
	if got := get("Sur"); got.Total != 0 {
		t.Error("line name leaked")
	}
	raw, _ := json.Marshal(get(f.b.String()))
	if strings.Contains(string(raw), "@lid") || strings.Contains(string(raw), f.south.String()) || strings.Contains(string(raw), `"related_total"`) || strings.Contains(string(raw), `"lead_count"`) {
		t.Error("private coordinates leaked")
	}
	for _, filter := range []domain.ContactFilter{{Limit: 1, Search: "linea:Sur"}, {Limit: 1, SortBy: "lead_count"}, {Limit: 1, DeviceID: &f.north}, {Limit: 1, WithoutActiveLead: true}} {
		if _, err := r.IdentifyContacts(f.ctx, a, filter, o); !errors.Is(err, ErrIdentifyPermission) {
			t.Fatal("unauthorized filter", err)
		}
	}
	privatePeerCounts(t, f.db, f.account, 2, 2, 0)
}

func TestIdentifyTypedFieldsAndFilters(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	other, _ := privatePeerFixture(t, p)
	r := NewRepositories(p).Contact
	a := ReviewAccess{Account: account}
	first := reviewSyntheticContact(t, p, account, "Ana", "")
	second := reviewSyntheticContact(t, p, account, "Ana", "")
	tag := uuid.New()
	integrityExec(t, p, `INSERT INTO tags(id,account_id,name,color) VALUES($1,$2,'VIP','#001133')`, tag, account)
	integrityExec(t, p, `INSERT INTO contact_tags(contact_id,tag_id) VALUES($1,$2)`, first, tag)
	field := func(owner uuid.UUID, typ, name string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		integrityExec(t, p, `INSERT INTO custom_field_definitions(id,account_id,name,slug,field_type,config) VALUES($1,$2,$3,$4,$5,'{"options":[{"label":"Magenta","value":"m1"}]}')`, id, owner, name, id.String(), typ)
		return id
	}
	cohort, amount, day, flag, multi, foreign := field(account, "select", "Cohorte"), field(account, "number", "Cantidad"), field(account, "date", "Inscripción"), field(account, "checkbox", "Vigente"), field(account, "multi_select", "Colores"), field(other, "text", "Invisible")
	integrityExec(t, p, `INSERT INTO custom_field_values(contact_id,field_id,value_text) VALUES($1,$2,'Azul'),($1,$3,'Reservado')`, first, cohort, foreign)
	integrityExec(t, p, `INSERT INTO custom_field_values(contact_id,field_id,value_number) VALUES($1,$2,123.4)`, first, amount)
	integrityExec(t, p, `INSERT INTO custom_field_values(contact_id,field_id,value_date) VALUES($1,$2,'2026-01-01T00:00:00Z')`, first, day)
	integrityExec(t, p, `INSERT INTO custom_field_values(contact_id,field_id,value_bool) VALUES($1,$2,false)`, first, flag)
	integrityExec(t, p, `INSERT INTO custom_field_values(contact_id,field_id,value_json) VALUES($1,$2,'["m1",{"private":"never shown"}]')`, first, multi)
	integrityExec(t, p, `UPDATE contacts SET created_at='2026-01-01T05:00:00Z' WHERE id=$1`, first)
	find := func(f domain.ContactFilter, o IdentifyOptions, want uuid.UUID) {
		t.Helper()
		f.Limit = 10
		o.IncludeFields = true
		page, err := r.IdentifyContacts(context.Background(), a, f, o)
		if err != nil {
			t.Fatalf("query %+v %+v: %v", f, o, err)
		}
		if want == uuid.Nil {
			if page.Total != 0 {
				t.Errorf("unexpected results: %+v", f)
			}
			return
		}
		if page.Total != 1 || len(page.Contacts) != 1 || page.Contacts[0].ID != want {
			t.Fatalf("unexpected results: %+v, %+v, total=%d", f, o, page.Total)
		}
		if want == first {
			raw, _ := json.Marshal(page)
			if strings.Contains(string(raw), "Reservado") || strings.Contains(string(raw), "never shown") || len(page.Contacts[0].StructuredTags) != 1 || len(page.Contacts[0].CustomFieldValues) != 5 {
				t.Fatal("invalid projected fields")
			}
		}
	}
	for _, term := range []string{"VIP", "Cohorte", "Azul", "123.4", "2026-01-01", "false", "Magenta", "Azul Ana VIP"} {
		find(domain.ContactFilter{Search: term}, IdentifyOptions{}, first)
	}
	for _, term := range []string{"Reservado", "Invisible", "never shown"} {
		find(domain.ContactFilter{Search: term}, IdentifyOptions{}, uuid.Nil)
	}
	find(domain.ContactFilter{Search: "Ana", TagNames: []string{"VIP"}, TagMode: "AND"}, IdentifyOptions{}, first)
	find(domain.ContactFilter{ExcludeTagNames: []string{"VIP"}}, IdentifyOptions{}, second)
	find(domain.ContactFilter{Search: "Ana"}, IdentifyOptions{TagFormula: `"vip" and not "baja"`}, first)
	find(domain.ContactFilter{DateField: "created_at", DateFrom: "2026-01-01T05:00:00.000Z", DateTo: "2026-01-02T05:00:00.000Z"}, IdentifyOptions{}, first)
	find(domain.ContactFilter{DateField: "created_at", DateFrom: "2026-01-01", DateTo: "2026-01-02"}, IdentifyOptions{}, first)
	for _, f := range []CustomFieldFilterParam{
		{cohort, "eq", "Azul"}, {amount, "gt", "10"}, {amount, "between", []any{100., 200.}}, {day, "lte", "2026-01-01"}, {flag, "eq", false}, {multi, "contains_all", []any{"m1"}},
	} {
		find(domain.ContactFilter{}, IdentifyOptions{Fields: []CustomFieldFilterParam{f}}, first)
	}
	find(domain.ContactFilter{}, IdentifyOptions{Fields: []CustomFieldFilterParam{{cohort, "is_empty", nil}}}, second)
	for _, bad := range []CustomFieldFilterParam{{cohort, "unknown", "Azul"}, {foreign, "is_empty", nil}, {amount, "eq", "Azul"}, {cohort, "lte", "1"}} {
		if _, err := r.IdentifyContacts(context.Background(), a, domain.ContactFilter{Limit: 1}, IdentifyOptions{Fields: []CustomFieldFilterParam{bad}}); !errors.Is(err, ErrIdentifyQuery) {
			t.Fatalf("unsafe field filter accepted: %+v %v", bad, err)
		}
	}
}

func TestIdentifyStablePagesAndCollidingPrefix(t *testing.T) {
	p := programSurveyIntegrityPool(t)
	account, _ := privatePeerFixture(t, p)
	a := ReviewAccess{Account: account}
	r := NewRepositories(p).Contact
	ids := []uuid.UUID{uuid.MustParse("45de67fa-1000-4000-8000-000000000002"), uuid.MustParse("45de67fa-2000-4000-8000-000000000003")}
	integrityExec(t, p, `INSERT INTO contacts(id,account_id,jid,name) VALUES($1,$3,'a@manual','AA'),($2,$3,'b@manual','AA')`, ids[0], ids[1], account)
	get := func(offset int, query string) *IdentifyPage {
		t.Helper()
		page, err := r.IdentifyContacts(context.Background(), a, domain.ContactFilter{Search: query, Limit: 1, Offset: offset, SortBy: "name"}, IdentifyOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	start := get(0, "45de67fa")
	for n, id := range ids {
		page := get(n, "id:45DE67FA")
		if page.Total != 2 || page.Snapshot != start.Snapshot || page.Contacts[0].ID != id {
			t.Fatal("unstable page or dropped prefix collision")
		}
	}
	if page := get(2, "id:45de67fa"); page.Total != 2 || len(page.Contacts) != 0 {
		t.Fatal("wrong total after last page")
	}
	if page := get(0, "id:45de67fa-10"); page.Total != 1 || page.Contacts[0].ID != ids[0] {
		t.Fatal("failed longer prefix")
	}
	integrityExec(t, p, `UPDATE contacts SET id='45de67fa-3000-4000-8000-000000000004' WHERE id=$1 AND account_id=$2`, ids[1], account)
	if page := get(0, "45de67fa"); page.Total != 2 || page.Snapshot == start.Snapshot {
		t.Fatal("unchanged total hid a replacement")
	}
}
