package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/whatsappcloud"
)

// This is an outbound client of Meta. Its grants, sessions, secrets and
// permissions are distinct from Clarín's inbound MCP and WhatsApp clients.
type metaStudio struct {
	assetsEnabled bool
	store         repository.MetaStore
	oauth         metastudio.OAuth
	ads           metastudio.Ads
	social        metastudio.Organic
	access        func(context.Context, uuid.UUID) (bool, error)
	wake          chan struct{}
}

func (s *Server) newMetaStudio() *metaStudio {
	m := &metaStudio{assetsEnabled: s.storage != nil, wake: make(chan struct{}, 1)}
	if s.repos != nil {
		m.store.DB = s.repos.DB()
	}
	if s.services != nil {
		m.access = s.services.ChatGrantAccessAllowed
	}
	if cfg := s.cfg; cfg != nil {
		m.store.Cipher, _ = whatsappcloud.NewTokenCipher(cfg.MetaStudioKey)
		m.oauth = metastudio.OAuth{Version: cfg.MetaGraphVersion, PublicURL: cfg.PublicURL, AdsAppID: cfg.MetaAdsAppID, SocialAppID: cfg.MetaSocialAppID, SocialSecret: cfg.MetaSocialAppSecret, SocialConfigID: cfg.MetaSocialConfigID}
		m.social = metastudio.Organic{Version: cfg.MetaGraphVersion, AppSecret: cfg.MetaSocialAppSecret}
	}
	return m
}

func (s *Server) registerMetaRoutes(protected fiber.Router) {
	m := s.metaStudio
	group := protected.Group("/meta", s.requirePermission(domain.PermMeta), s.requireMetaActor)
	group.Get("/", m.overview)
	group.Post("/oauth", m.start)
	group.Post("/oauth/finish", m.finish)
	group.Post("/connect", m.connect)
	group.Post("/disconnect", m.disconnect)
	group.Post("/refresh", m.refresh)
	group.Get("/catalog", m.catalog)
	group.Post("/assets", s.uploadMetaAsset)
	group.Post("/assets/list", s.listMetaAssets)
	group.Get("/assets/:id", s.previewMetaAsset)
	group.Post("/query", m.query)
	group.Post("/recent", m.recent)
	group.Post("/insights", m.insights)
	group.Get("/operations", m.list)
	group.Get("/agenda", m.agenda)
	group.Get("/plans", m.plans)
	group.Get("/plans/:id", m.plan)
	group.Post("/plans", m.changePlan)
	group.Get("/operations/:id", m.detail)
	group.Post("/operations", m.save)
	group.Post("/operations/:id/confirm", m.confirm)
	group.Post("/operations/:id/cancel", m.cancel)
}

type metaPrincipal struct {
	repository.MetaActor
	publish bool
}

func metaCaller(c *fiber.Ctx) metaPrincipal { return c.Locals("meta_principal").(metaPrincipal) }

func (s *Server) requireMetaActor(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	c.Set("Referrer-Policy", "no-referrer")
	session, ok := c.Locals("auth_session").(service.AuthSessionSnapshot)
	a := repository.MetaActor{Account: messagingAccount(c), User: messagingUser(c), Session: metastudio.Hash(session.Scope)}
	if !ok || session.Scope == "" || session.AccountID != a.Account || a.Account == uuid.Nil || a.User == uuid.Nil {
		return mcpFail(c, 401, "Abre el estudio desde tu sesión de Clarín.")
	}
	// Reject even reads from a previous tab after a user/account switch.
	if c.Get("X-Requested-With") != "Clarin-Meta-"+a.Account.String()+"-"+a.User.String() ||
		(c.Get("Origin") != "" && !s.isAllowedRequestOriginForRequest(c, c.Get("Origin"))) {
		return mcpFail(c, 403, "Actualiza la página para comprobar la cuenta activa.")
	}
	m := s.metaStudio
	if m.store.DB == nil {
		return metaFailure(c, nil)
	}
	membership, use, publish, err := m.store.Membership(c.Context(), a)
	a.Membership = membership
	if err != nil {
		return metaFailure(c, err)
	}
	if !use {
		return mcpFail(c, 403, "No tienes acceso a Meta en esta cuenta.")
	}
	if c.Method() == fiber.MethodPost {
		if !c.Is("json") && !(c.Path() == "/api/meta/assets" && strings.HasPrefix(c.Get("Content-Type"), "multipart/form-data;")) {
			return metaBad(c)
		}
		if s.abuseLimiter != nil {
			key := "abuse:meta:" + a.Account.String() + ":" + a.User.String()
			count, err := s.incrementAbuseCounter(c.Context(), key, time.Minute)
			if err != nil {
				count = s.abuseLimiter.incr(key, time.Minute)
			}
			if count > 90 {
				return mcpFail(c, 429, "Espera un momento antes de hacer otra solicitud.")
			}
		}
	}
	c.Locals("meta_principal", metaPrincipal{a, publish})
	return c.Next()
}

func metaBad(c *fiber.Ctx) error { return mcpFail(c, 400, "Revisa los datos de la solicitud.") }
func metaDenied(c *fiber.Ctx) error {
	return c.Status(403).JSON(fiber.Map{"success": false, "code": "meta_publish_required", "error": "Necesitas permiso para publicar y gestionar publicidad en esta cuenta."})
}
func metaFailure(c *fiber.Ctx, err error) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, repository.ErrMetaConflict) {
		return mcpFail(c, 409, repository.ErrMetaConflict.Error())
	}
	log.Printf("[Meta] operation unavailable (%T)", err)
	return mcpFail(c, 503, "No se pudo completar la operación. Comprueba la configuración del estudio.")
}

// All provider adapters return bounded, local error messages. Never surface
// raw HTTP bodies, secrets, database diagnostics or transport error text.
func metaProviderFailure(c *fiber.Ctx, err error) error {
	switch err {
	case metastudio.ErrCredentials:
		return c.Status(403).JSON(fiber.Map{"success": false, "code": "meta_provider_denied", "error": err.Error()})
	case metastudio.ErrCatalog:
		return mcpFail(c, 409, err.Error())
	case metastudio.ErrArguments:
		return mcpFail(c, 422, err.Error())
	case metastudio.ErrUnavailable:
		return mcpFail(c, 502, err.Error())
	default:
		return mcpFail(c, 422, metastudio.Feedback(err))
	}
}

func metaJSON(c *fiber.Ctx, dst any, maximum int) bool {
	body := c.Body()
	if len(body) > maximum || !utf8.Valid(body) || !json.Valid(body) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(&struct{}{}) == io.EOF
}

func (m *metaStudio) overview(c *fiber.Ctx) error {
	a := metaCaller(c)
	conns, err := m.store.Connections(c.Context(), a.MetaActor)
	if err != nil {
		return metaFailure(c, err)
	}
	ops, err := m.store.Operations(c.Context(), a.MetaActor, metaLimit+1, metaFuture, uuid.Nil)
	if err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "account_id": a.Account, "user_id": a.User, "can_publish": a.publish,
		"ready": m.store.Cipher != nil, "social_ready": m.social.AppSecret != "", "media_ready": m.assetsEnabled && m.social.AppSecret != "" && m.oauth.Callback() != "" && m.store.Cipher != nil, "callback": m.oauth.Callback(),
		"social_configured_scope": m.oauth.SocialConfigID != "",
		"oauth":                   fiber.Map{"ads": m.oauth.Ready(metastudio.Paid), "social": m.oauth.Ready(metastudio.Social)},
		"connections":             conns, "operations": ops[:min(len(ops), metaLimit)], "has_more": len(ops) > metaLimit})
}

type metaGrantRequest struct {
	Provider   string                        `json:"provider"`
	Write      bool                          `json:"write"`
	Advanced   bool                          `json:"advanced"`
	Insights   metastudio.InsightPermissions `json:"insights"`
	Generation uuid.UUID                     `json:"generation"`
}

type metaPendingLogin struct {
	Login   metastudio.Login `json:"login"`
	Request metaGrantRequest `json:"request"`
}

func (m *metaStudio) start(c *fiber.Ctx) error {
	a := metaCaller(c)
	var req metaGrantRequest
	if !metaJSON(c, &req, 1024) || !metastudio.ValidProvider(req.Provider) || m.store.Cipher == nil {
		return metaBad(c)
	}
	if req.Write && !a.publish {
		return metaDenied(c)
	}
	login, target, err := m.oauth.BeginWithInsights(req.Provider, req.Write, req.Advanced, req.Insights)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	blob, err := json.Marshal(metaPendingLogin{login, req})
	if err != nil {
		return metaFailure(c, err)
	}
	if err = m.store.StartLogin(c.Context(), a.MetaActor, req.Provider, metastudio.Hash(login.State), string(blob)); err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "url": target})
}

// No account may be selected by the callback. A one-time opaque receipt
// crosses the browser fragment. OAuth codes and verifiers stay server-side.
func (m *metaStudio) callback(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	c.Set("Referrer-Policy", "no-referrer")
	c.Set("X-Robots-Tag", "noindex")
	const location = "/dashboard/meta#autorizacion="
	state, code := c.Query("state"), c.Query("code")
	if m.store.Cipher != nil && m.store.DB != nil && metastudio.ValidState(state) && c.Query("error") == "" && len(code) > 0 && len(code) <= 8192 && !strings.ContainsAny(code, "\r\n\x00") {
		receipt, err := metastudio.Nonce()
		if err == nil && m.store.ReceiveCode(c.Context(), metastudio.Hash(state), metastudio.Hash(receipt), code) == nil {
			return c.Redirect(location+receipt, 303)
		}
	}
	return c.Redirect(location+"cancelada", 303)
}

func (m *metaStudio) finish(c *fiber.Ctx) error {
	a := metaCaller(c)
	var in struct {
		Receipt string `json:"receipt"`
	}
	if m.store.Cipher == nil || !metaJSON(c, &in, 256) || !metastudio.ValidState(in.Receipt) {
		return metaBad(c)
	}
	grant, err := m.store.TakeLogin(c.Context(), a.MetaActor, metastudio.Hash(in.Receipt))
	if err != nil {
		return metaFailure(c, err)
	}
	blob, err := m.store.Open(a.MetaActor, "login:"+grant.Provider, grant.ID, grant.Login)
	if err != nil {
		return metaFailure(c, err)
	}
	var data metaPendingLogin
	if err = json.Unmarshal([]byte(blob), &data); err != nil || data.Login.Provider != grant.Provider || data.Request.Provider != grant.Provider {
		return metaFailure(c, err)
	}
	if data.Request.Write && !a.publish {
		return metaDenied(c)
	}
	data.Login.Code, err = m.store.Open(a.MetaActor, "code:"+grant.Provider, grant.ID, grant.Code)
	if err != nil {
		return metaFailure(c, err)
	}
	result, err := m.oauth.Exchange(c.Context(), data.Login)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	return m.bind(c, data.Request, result, "oauth")
}

func (m *metaStudio) connect(c *fiber.Ctx) error {
	var req struct {
		metaGrantRequest
		Token string `json:"token"`
	}
	if !metaJSON(c, &req, 10240) || req.Insights.Facebook || req.Insights.Instagram ||
		!metastudio.ValidProvider(req.Provider) || !metastudio.ValidToken(req.Token) || m.store.Cipher == nil {
		return metaBad(c)
	}
	if req.Write && !metaCaller(c).publish {
		return metaDenied(c)
	}
	return m.bind(c, req.metaGrantRequest, metastudio.Grant{Token: req.Token}, "token")
}

func (m *metaStudio) bind(c *fiber.Ctx, req metaGrantRequest, grant metastudio.Grant, kind string) error {
	a := metaCaller(c)
	conn := repository.MetaConnection{Provider: req.Provider, Version: uuid.New(), Type: kind, CanWrite: req.Write, Expires: grant.Deadline()}
	var err error
	conn.Secret, err = m.store.Seal(a.MetaActor, "token:"+conn.Provider, conn.Version, grant.Token)
	if err != nil {
		return metaFailure(c, err)
	}
	if err = m.discover(c.Context(), a.MetaActor, &conn, grant.Token); err != nil {
		return metaProviderFailure(c, err)
	}
	// Recheck the role after potentially slow remote discovery.
	read, write, err := m.store.Rights(c.Context(), a.MetaActor)
	if err != nil {
		return metaFailure(c, err)
	}
	if !read || (conn.CanWrite && !write) {
		return metaDenied(c)
	}
	if err = m.store.Replace(c.Context(), a.MetaActor, req.Provider, req.Generation, &conn); err != nil {
		return metaFailure(c, err)
	}
	return m.overview(c)
}

type metaConnectionRef struct {
	Provider   string    `json:"provider"`
	Generation uuid.UUID `json:"generation"`
}

func (m *metaStudio) disconnect(c *fiber.Ctx) error {
	var in metaConnectionRef
	if !metaJSON(c, &in, 512) || !metastudio.ValidProvider(in.Provider) || in.Generation == uuid.Nil {
		return metaBad(c)
	}
	if err := m.store.Replace(c.Context(), metaCaller(c).MetaActor, in.Provider, in.Generation, nil); err != nil {
		return metaFailure(c, err)
	}
	return m.overview(c)
}
