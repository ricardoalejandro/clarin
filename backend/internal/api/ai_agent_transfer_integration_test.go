package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/agentfile"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/pkg/config"
)

// Synthetic actors and disposable databases only. No provider keys, messages,
// real contacts, or configured account storage are used by these tests.
type agentTransferFixture struct {
	t                  *testing.T
	db                 *pgxpool.Pool
	server             *Server
	alpha, beta, actor repository.AIBotActor
	session            string
}
type agentTransferReply struct {
	ExternalAvailable bool                 `json:"external_available"`
	ExternalCopy      bool                 `json:"external_copy"`
	VoiceExcluded     bool                 `json:"voice_excluded"`
	Available         []string             `json:"available"`
	Templates         []agentfile.Template `json:"templates"`
	Token             string               `json:"token"`
	File              agentfile.File       `json:"file"`
	Bot               uuid.UUID            `json:"bot_id"`
	Draft             domain.AIBotProfile  `json:"draft"`
	SameDraft         bool                 `json:"same_draft"`
	Source            map[string]string    `json:"source_rows"`
	Error             string               `json:"error"`
}

func (f *agentTransferFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}
func (f *agentTransferFixture) check(sql string, args ...any) {
	f.t.Helper()
	var ok bool
	if err := f.db.QueryRow(f.t.Context(), sql, args...).Scan(&ok); err != nil || !ok {
		f.t.Fatalf("unexpected state: %v", err)
	}
}
func (f *agentTransferFixture) call(path string, body any, status int) agentTransferReply {
	f.t.Helper()
	method := "POST"
	if body == nil {
		method = "GET"
	} else if strings.HasPrefix(path, "/admin/") {
		method = "PUT"
	}
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Clarin-Bots-"+f.actor.Account.String()+"-"+f.actor.User.String())
	res, err := f.server.app.Test(req, 10000)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	var out agentTransferReply
	if json.NewDecoder(res.Body).Decode(&out) != nil || res.StatusCode != status {
		f.t.Fatalf("%s %s: got %d, want %d (%s)", method, path, res.StatusCode, status, out.Error)
	}
	return out
}
func newAgentTransferFixture(t *testing.T) *agentTransferFixture {
	t.Helper()
	db := providerTestDB(t, "CLARIN_BOTS_TEST_DATABASE_URL")
	f := &agentTransferFixture{t: t, db: db, session: "synthetic-session",
		alpha: repository.AIBotActor{Account: uuid.New(), User: uuid.New()},
		beta:  repository.AIBotActor{Account: uuid.New(), User: uuid.New()}}
	f.actor = f.alpha
	for _, a := range []repository.AIBotActor{f.alpha, f.beta} {
		f.exec(`INSERT INTO accounts(id,name,slug,storage_limit_bytes) VALUES ($1,'Fixture',$2,0)`, a.Account, a.Account.String())
		f.exec(`INSERT INTO users(id,account_id,username,email,password_hash,is_active,is_super_admin)
			VALUES($1,$2,$3,$4,'fixture',true,$5)`, a.User, a.Account, a.User.String(), a.User.String()+"@example.invalid", a == f.alpha)
		f.exec(`INSERT INTO user_accounts(account_id,user_id,role) VALUES($1,$2,'admin')`, a.Account, a.User)
	}
	app := fiber.New(fiber.Config{BodyLimit: 64 << 20})
	f.server = &Server{app: app, repos: repository.NewRepositories(db), cfg: &config.Config{JWTSecret: "agent transfer fixture signing key"}}
	f.server.services = service.NewServices(f.server.repos, nil, nil)
	group := app.Group("/api", func(c *fiber.Ctx) error {
		c.Locals("user_id", f.actor.User)
		c.Locals("account_id", f.actor.Account)
		c.Locals("claims", &service.JWTClaims{UserID: f.actor.User, AccountID: f.actor.Account, Role: "admin",
			IsSuperAdmin: f.actor == f.alpha, SessionID: f.session, Permissions: []string{domain.PermBots, domain.PermChats}})
		return c.Next()
	})
	group.Put("/admin/accounts/:id", f.server.superAdminMiddleware, f.server.handleAdminUpdateAccount)
	f.server.registerAIBotRoutes(group)
	return f
}

func TestAgentTransferCatalogPermissionsAndReplay(t *testing.T) {
	f := newAgentTransferFixture(t)
	const catalog = "/ai-bots/templates"
	const install = catalog + "/nueva_acropolis/draft"
	const preview = "/ai-bots/transfer/preview"
	const confirm = "/ai-bots/transfer/confirm"
	manage := "/admin/accounts/" + f.alpha.Account.String()
	if len(f.call(catalog, nil, 200).Templates) != 0 {
		t.Fatal("template is not opt-in")
	}
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": true}, 200)
	f.call(manage, fiber.Map{"name": "Alfa"}, 200)
	m := f.call(catalog, nil, 200)
	if len(m.Templates) != 1 || len(m.Templates[0].Rows) != 8 {
		t.Fatal("catalog metadata missing")
	}
	body := aiCatalogInput{Operation: uuid.New(), Version: m.Templates[0].Version, Token: m.Token}
	f.call(install, body, 400)
	body.Name = "Agente Alfa"
	f.session = "other"
	f.call(install, body, 409)
	f.session = "synthetic-session"
	id := f.call(install, body, 200).Bot
	if id == uuid.Nil || f.call(install, body, 200).Bot != id {
		t.Fatal("catalog retry created duplicate agents")
	}
	body.Name = "Cambio"
	f.call(install, body, 409)
	f.check(`SELECT count(*)=1 AND bool_and(source_rows ? 'actividad') FROM ai_agent_imports WHERE account_id=$1`, f.alpha.Account)
	f.check(`SELECT profile->>'voice'=$3 AND jsonb_array_length(profile->'instructions')=8 AND revision=1
		FROM ai_bots WHERE account_id=$1 AND id=$2`, f.alpha.Account, id, domain.AcroVoiceID)
	compare := catalog + "?bot_id=" + id.String() + "&revision="
	if detail := f.call(compare+"1", nil, 200); len(detail.Source) != 8 || detail.Source["opcionales"] == "" || detail.Token != "" {
		t.Fatal("no local origin map or comparison allowed creation")
	}
	f.call(compare+"2", nil, 409)
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": false}, 200)
	if detail := f.call(compare+"1", nil, 200); len(detail.Source) != 0 || len(detail.Templates) != 0 {
		t.Fatal("revocation left catalog comparison available")
	}
	f.call(install, body, 409)
	f.check(`SELECT count(*)=2 FROM security_events WHERE type='ai_agent_catalog_changed' AND account_id=$1 AND user_id=$2`, f.alpha.Account, f.alpha.User)
	exp := "/ai-bots/" + id.String() + "/transfer/export"
	file := f.call(exp, fiber.Map{"revision": 1, "sections": []string{"voice", "instructions", "requests"}}, 200).File
	f.actor = f.beta
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": true}, 403)
	f.call(install, body, 409)
	f.call(exp, fiber.Map{"revision": 1, "sections": []string{"voice"}}, 409)
	in := aiTransferInput{aiTransferPlan: aiTransferPlan{Operation: uuid.New(), Name: "Agente Beta"}, File: file}
	f.call(preview, in, 200)
	in.File.Signature = "broken"
	f.call(preview, in, 422)
	in.File = file
	in.Selection.Sections = []string{"requests"}
	f.call(preview, in, 422)
	in.Selection.Sections = []string{"voice"}
	in.Token = f.call(preview, in, 200).Token
	f.check("SELECT NOT EXISTS(SELECT FROM ai_bots WHERE account_id=$1)", f.beta.Account)
	in.Name = "Cambio"
	f.call(confirm, in, 409)
	in.Name = "Agente Beta"
	beta := f.call(confirm, in, 200).Bot
	if beta == uuid.Nil || f.call(confirm, in, 200).Bot != beta {
		t.Fatal("file retry created another draft")
	}
	f.check(`SELECT profile->>'voice'=$3 AND NOT(profile?'request_policy') AND NOT(profile?'instructions')
		FROM ai_bots WHERE account_id=$1 AND id=$2`, f.beta.Account, beta, domain.AcroVoiceID)
	if len(f.call(catalog, nil, 200).Templates) != 0 {
		t.Fatal("catalog entitlement transferred")
	}
	in.Operation = uuid.New()
	in.Target = repository.AIDraftTarget{BotID: beta, Revision: 1}
	in.Name = ""
	in.Selection = agentfile.Selection{Sections: []string{"instructions", "requests"}, AcceptPolicy: true}
	in.Token = f.call(preview, in, 200).Token
	f.exec(`UPDATE ai_bots SET revision=2,profile=profile || '{"knowledge":"Horario local"}'::jsonb WHERE account_id=$1 AND id=$2`, f.beta.Account, beta)
	f.call(confirm, in, 409)
	in.Target.Revision = 2
	in.Token = f.call(preview, in, 200).Token
	f.exec("UPDATE ai_bot_credentials SET revision=1 WHERE account_id=$1", f.beta.Account)
	f.call(confirm, in, 409)
	in.Target.KeyRevision = 1
	// Mimic an already tested and published destination. Imports cannot
	// rewrite the snapshot, reconnect a channel, or retain test approval.
	device, published := uuid.New(), uuid.New()
	f.exec("INSERT INTO devices(id,account_id,name) VALUES($1,$2,'Línea local')", device, f.beta.Account)
	f.exec(`UPDATE ai_bots SET tested_revision=revision,tested_key_revision=1,tested_model=$3
		WHERE account_id=$1 AND id=$2`, f.beta.Account, beta, domain.DefaultAIBotModel)
	f.exec(`INSERT INTO ai_bot_publications(account_id,bot_id,id,profile,revision,key_revision,device_id,provider,
		line_phone,line_binding,pilot_phones,daily_limit,activated_by,activated_membership,line_generation,model,active)
		SELECT $1,$2,$3,b.profile,2,1,$4,'whatsapp_web','51900000001','fixture',ARRAY['51900000002'],10,$5,u.id,'fixture',$6,true
		FROM user_accounts u JOIN ai_bots b ON b.account_id=u.account_id
		WHERE u.account_id=$1 AND b.id=$2 AND u.user_id=$5`, f.beta.Account, beta, published, device, f.beta.User, domain.DefaultAIBotModel)
	same := in
	same.Operation = uuid.New()
	same.Selection = agentfile.Selection{Sections: []string{"voice"}}
	summary := f.call(preview, same, 200)
	if !summary.SameDraft {
		t.Fatal("identical voice imported as an update")
	}
	same.Token = summary.Token
	f.call(confirm, same, 200)
	f.call(confirm, same, 200)
	f.check(`SELECT revision=2 AND tested_revision=2 FROM ai_bots WHERE account_id=$1 AND id=$2`, f.beta.Account, beta)
	in.Token = f.call(preview, in, 200).Token
	f.call(confirm, in, 200)
	f.call(confirm, in, 200)
	f.check(`SELECT profile->>'knowledge'='Horario local' AND revision=3 AND tested_revision IS NULL
		AND jsonb_array_length(profile->'instructions')=8 AND profile->'request_policy'->>'purpose'='event_interest'
		FROM ai_bots WHERE account_id=$1 AND id=$2`, f.beta.Account, beta)
	f.check(`SELECT active AND id=$2 AND device_id=$3 AND revision=2 AND profile->>'knowledge'='Horario local'
		AND NOT(profile?'request_policy') FROM ai_bot_publications WHERE account_id=$1`, f.beta.Account, published, device)
	f.exec(`INSERT INTO ai_bots(account_id,profile,updated_by) SELECT $1,'{}'::jsonb,$2 FROM generate_series(1,19)`, f.beta.Account, f.beta.User)
	in.Operation = uuid.New()
	in.Target = repository.AIDraftTarget{KeyRevision: 1}
	in.Name = "No cabe"
	f.call(preview, in, 409)
	f.exec("UPDATE user_accounts SET role='agent' WHERE account_id=$1", f.beta.Account)
	f.call(catalog, nil, 403)
	f.call(preview, in, 403)
}

func TestAgentTransferIndependentCopiesAndLegacySave(t *testing.T) {
	f := newAgentTransferFixture(t)
	repo := f.server.repos.Bot
	const install = "/ai-bots/templates/nueva_acropolis/draft"
	manage := "/admin/accounts/" + f.alpha.Account.String()
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": true}, 200)
	m := f.call("/ai-bots/templates", nil, 200)
	body := aiCatalogInput{Name: "Primero", Operation: uuid.New(), Version: m.Templates[0].Version, Token: m.Token}
	first := f.call(install, body, 200).Bot
	body.Name, body.Operation = "Segundo", uuid.New()
	second := f.call(install, body, 200).Bot
	read := func(id uuid.UUID, revision int64) domain.AIBotProfile {
		t.Helper()
		state, err := repo.AIImportTarget(t.Context(), f.actor, repository.AIDraftImport{Target: repository.AIDraftTarget{BotID: id, Revision: revision}})
		if err != nil {
			t.Fatal(err)
		}
		return state.Profile
	}
	a, b := read(first, 1), read(second, 1)
	if a.RequestPolicy.OptionalInstructionID == b.RequestPolicy.OptionalInstructionID {
		t.Fatal("copies share an editable row")
	}
	a.Knowledge = "Información local"
	a.Instructions = slices.DeleteFunc(a.Instructions, func(r domain.AIBotInstruction) bool { return r.ID == a.RequestPolicy.OptionalInstructionID })
	a.RequestPolicy.Optional = nil
	a.RequestPolicy.OptionalInstructionID = ""
	a.Voice = "" // A legacy form must not lose its previously pinned voice.
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": false}, 200)
	if _, err := repo.SaveAIProfile(t.Context(), f.actor, repository.AIBotChange{ID: first, Revision: 1}, a); err != nil {
		t.Fatal(err)
	}
	after := read(first, 2)
	if len(after.Instructions) != 7 || after.Voice != domain.AcroVoiceID || after.EffectiveRequestPolicy() == nil || after.EffectiveRequestPolicy().Allows("age") ||
		after.EffectiveRequestPolicy().Allows("mobile") || !read(second, 1).Equal(b) {
		t.Fatal("a local edit changed the other draft, lost its voice or resurrected a permission")
	}
	if _, err := repo.SaveAIProfile(t.Context(), f.actor, repository.AIBotChange{}, after); !errors.Is(err, repository.ErrAIBotDenied) {
		t.Fatal("normal creation allowed a voice without a catalog or file", err)
	}
	f.call(manage, fiber.Map{"ai_nueva_acropolis_enabled": true}, 200)
	original := f.call("/ai-bots/templates?bot_id="+first.String()+"&revision=2", nil, 200)
	if len(original.Templates[0].Rows) != 8 || len(original.Source) != 8 || !read(first, 2).Equal(after) {
		t.Fatal("catalog comparison mutated the copy")
	}
	f.actor = f.beta
	blank := agentfile.Blank("En blanco")
	id, err := repo.SaveAIProfile(t.Context(), f.actor, repository.AIBotChange{}, blank)
	if err != nil || !read(id, 1).Equal(blank) {
		t.Fatal("ordinary creation changed", err)
	}
}

func TestAgentTransferExternalReviewIsNewScopedAndContentBound(t *testing.T) {
	f := newAgentTransferFixture(t)
	const preview, confirm = "/ai-bots/transfer/preview", "/ai-bots/transfer/confirm"
	source, _ := agentfile.CatalogDraft("Prueba de otra instalación")
	source.Sessions = []domain.AIAgentSession{{ID: uuid.NewString(), ActivityID: uuid.NewString(), Title: "Sesión de prueba",
		StartsAt: "2030-01-02T14:00:00-05:00", AutoReserve: true, ManualReminder: true}}
	file, _, err := agentfile.Export(source, agentfile.ExportOptions{Sections: []string{"voice", "instructions", "requests", "agenda"}}, nil)
	if err != nil || file.Sign("separate synthetic installation") != nil {
		t.Fatal("could not generate external fixture")
	}
	in := aiTransferInput{aiTransferPlan: aiTransferPlan{Operation: uuid.New(), Name: "Copia"}, File: file}
	r := f.call(preview, in, 422)
	if !r.ExternalAvailable || r.Token != "" || len(r.Available) != 0 {
		t.Fatal("external file was trusted, disclosed or not eligible for manual review")
	}
	in.ExternalCopy = true
	r = f.call(preview, in, 200)
	if !r.ExternalCopy || !r.VoiceExcluded || slices.Contains(r.Available, "voice") {
		t.Fatal("foreign file granted access to the voice")
	}
	in.Selection = agentfile.Selection{Sections: file.Available(), AcceptPolicy: true}
	f.call(preview, in, 409)
	in.Selection.Sections = r.Available
	in.Selection.AcceptPolicy = false
	f.call(preview, in, 422)
	in.Selection.AcceptPolicy = true
	compared := f.call(preview, in, 200)
	if compared.Draft.Voice != "" || len(compared.Draft.Sessions) != 1 || compared.Draft.Sessions[0].AutoReserve ||
		compared.Draft.Sessions[0].ManualReminder || compared.Draft.EffectiveRequestPolicy() == nil {
		t.Fatal("external copy lost policy or granted unauthorized effects")
	}
	in.Token = compared.Token
	f.call(confirm, in, 422)
	in.ReviewedExternal = true
	in.File.Sections.Agenda.Sessions[0].Title = "Cambio después de comparar"
	f.call(confirm, in, 409)
	in.File.Sections.Agenda.Sessions[0].Title = source.Sessions[0].Title
	f.actor = f.beta
	f.call(confirm, in, 409)
	f.actor = f.alpha
	f.check("SELECT NOT EXISTS (SELECT FROM ai_bots)")
	id := f.call(confirm, in, 200).Bot
	if id == uuid.Nil || f.call(confirm, in, 200).Bot != id {
		t.Fatal("a retry created another draft")
	}
	f.check(`SELECT b.revision=1 AND b.tested_revision IS NULL AND coalesce(b.profile->>'voice','')=''
		AND NOT (b.profile->'sessions'->0 ? 'auto_reserve') AND i.template='' AND i.source_rows='{}'
		FROM ai_bots b JOIN ai_agent_imports i ON i.bot_id=b.id AND i.account_id=b.account_id
		WHERE b.account_id=$1 AND b.id=$2`, f.alpha.Account, id)
	f.check("SELECT NOT EXISTS (SELECT FROM ai_bot_publications)")
	in.ReviewedExternal = false
	in.Target = repository.AIDraftTarget{BotID: id, Revision: 1}
	in.Name, in.Token = "", ""
	f.call(preview, in, 422)
	in.Target = repository.AIDraftTarget{}
	in.Name, in.Operation = "Segunda copia", uuid.New()
	f.exec("UPDATE accounts SET ai_nueva_acropolis_enabled=true WHERE id=$1", f.alpha.Account)
	in.Selection.Sections = file.Available()
	in.Token = f.call(preview, in, 200).Token
	in.ReviewedExternal = true
	f.exec("UPDATE accounts SET ai_nueva_acropolis_enabled=false WHERE id=$1", f.alpha.Account)
	f.call(confirm, in, 409)

	// A valid local signature must keep its semantics, including agenda modes.
	in.ExternalCopy, in.ReviewedExternal, in.Token = false, false, ""
	if err := in.File.Sign(f.server.cfg.JWTSecret); err != nil {
		t.Fatal(err)
	}
	local := f.call(preview, in, 200)
	if !local.Draft.Sessions[0].AutoReserve || !local.Draft.Sessions[0].ManualReminder {
		t.Fatal("signed schedule authorization was dropped")
	}
	in.Token = local.Token
	f.call(confirm, in, 200)
	in.ExternalCopy = true
	f.call(preview, in, 422)
}

func TestAgentTransferImageStorageAndQuota(t *testing.T) {
	store := metaAssetTestStorage(t)
	f := newAgentTransferFixture(t)
	f.server.storage = store
	f.actor = f.beta
	const preview = "/ai-bots/transfer/preview"
	const confirm = "/ai-bots/transfer/confirm"
	source := agentfile.Blank("Alfa")
	imageID := uuid.NewString()
	source.Articles = []domain.AIAgentArticle{{ID: uuid.NewString(), Title: "Ficha", Text: "Sede", ImageID: imageID, SendWhen: "Al solicitarla"}}
	var buf bytes.Buffer
	fixture := image.NewRGBA(image.Rect(0, 0, 6, 6))
	fixture.Set(2, 3, color.RGBA{R: 100, G: 60, A: 255})
	if err := png.Encode(&buf, fixture); err != nil {
		t.Fatal(err)
	}
	file, _, err := agentfile.Export(source, agentfile.ExportOptions{Sections: []string{"agenda", "images"}}, func(string) (string, []byte, error) { return ".png", buf.Bytes(), nil })
	if err != nil || file.Sign(f.server.cfg.JWTSecret) != nil {
		t.Fatal("fixture file failed")
	}
	in := aiTransferInput{aiTransferPlan: aiTransferPlan{Operation: uuid.New(), Name: "Beta", Selection: agentfile.Selection{Sections: []string{"agenda", "images"}}}, File: file}
	f.exec("UPDATE accounts SET storage_limit_bytes=1 WHERE id=$1", f.beta.Account)
	f.call(preview, in, 507)
	f.exec("UPDATE accounts SET storage_limit_bytes=0 WHERE id=$1", f.beta.Account)
	in.Token = f.call(preview, in, 200).Token
	f.check("SELECT NOT EXISTS(SELECT FROM ai_agent_images WHERE account_id=$1)", f.beta.Account)
	f.exec("UPDATE accounts SET storage_limit_bytes=1 WHERE id=$1", f.beta.Account)
	f.call(confirm, in, 507)
	f.check("SELECT NOT EXISTS(SELECT FROM ai_agent_images WHERE account_id=$1)", f.beta.Account)
	f.exec("UPDATE accounts SET storage_limit_bytes=0 WHERE id=$1", f.beta.Account)
	// Simulate a destination changing after bytes were uploaded but before
	// the draft commits. No pending row, leaked file or receipt may survive.
	result, err := file.Merge(agentfile.Blank(in.Name), in.Selection)
	if err != nil {
		t.Fatal(err)
	}
	images, err := inspectTransferImages(f.actor, file.Assets)
	if err != nil {
		t.Fatal(err)
	}
	stale := repository.AIDraftImport{Target: repository.AIDraftTarget{BotID: uuid.New(), Revision: 1}, Operation: uuid.New(), Fingerprint: in.fingerprint()}
	if _, err := f.server.importWithImages(t.Context(), f.actor, stale, result.Draft, file.Assets, images); !errors.Is(err, repository.ErrAIBotConflict) {
		t.Fatal("stale upload did not roll back", err)
	}
	f.check("SELECT NOT EXISTS(SELECT FROM ai_agent_images WHERE account_id=$1) AND NOT EXISTS(SELECT FROM ai_agent_imports WHERE account_id=$1)", f.beta.Account)
	if _, err := store.GetFileInfo(t.Context(), images[0].ObjectKey()); err == nil {
		t.Fatal("bytes from an abandoned operation remained in storage")
	}
	bot := f.call(confirm, in, 200).Bot
	f.check(`SELECT a.status='ready' AND a.id::text=b.profile->'articles'->0->>'image_id'
		AND a.id::text<>$3 AND a.id::text<>$4 FROM ai_agent_images a JOIN ai_bots b ON b.account_id=a.account_id
		WHERE b.account_id=$1 AND b.id=$2`, f.beta.Account, bot, imageID, file.Assets[0].ID)
	out := f.call("/ai-bots/"+bot.String()+"/transfer/export", fiber.Map{"revision": 1, "sections": []string{"agenda", "images"}}, 200)
	if len(out.File.Assets) != 1 || !bytes.Equal(out.File.Assets[0].Data, buf.Bytes()) {
		t.Fatal("image bytes did not survive storage")
	}
	in.Operation = uuid.New()
	in.Name = "Beta 2"
	in.Token = f.call(preview, in, 200).Token
	f.call(confirm, in, 200)
	f.check("SELECT count(*)=1 FROM ai_agent_images WHERE account_id=$1", f.beta.Account)
}
