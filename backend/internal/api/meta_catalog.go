package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

type metaCatalog struct {
	Tools []metastudio.Tool `json:"tools,omitempty"`
	Pages []metastudio.Page `json:"pages,omitempty"`
}

func (m *metaStudio) discover(ctx context.Context, a repository.MetaActor, c *repository.MetaConnection, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	var data metaCatalog
	var err error
	switch c.Provider {
	case metastudio.Paid:
		data.Tools, err = m.ads.Discover(ctx, token)
		if err == nil {
			data.Tools = append(data.Tools, metastudio.RuleTools()...)
		}
	case metastudio.Social:
		data.Pages, err = m.social.Pages(ctx, token)
	default:
		return metastudio.ErrArguments
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return metastudio.ErrCatalog
	}
	c.Catalog, err = m.store.Seal(a, "catalog:"+c.Provider, c.Version, string(raw))
	if err != nil {
		return metastudio.ErrUnavailable
	}
	return nil
}

type metaSource struct {
	metaCatalog
	conn  repository.MetaConnection
	token string
}

func (s metaSource) page(id, platform, instagram string) (metastudio.Page, error) {
	for _, p := range s.Pages {
		if p.ID == id && ((platform == "facebook" && instagram == "") || (platform == "instagram" && instagram != "" && instagram == p.InstagramID)) {
			return p, nil
		}
	}
	return metastudio.Page{}, metastudio.ErrCatalog
}

func (s metaSource) tool(name string) (metastudio.Tool, error) {
	for _, t := range s.Tools {
		if t.Name == name && t.Mode == metastudio.ToolMode(name) {
			return t, nil
		}
	}
	return metastudio.Tool{}, metastudio.ErrCatalog
}

func (m *metaStudio) source(ctx context.Context, a repository.MetaActor, ref metaConnectionRef, write bool) (metaSource, error) {
	var s metaSource
	if !metastudio.ValidProvider(ref.Provider) || ref.Generation == uuid.Nil {
		return s, metastudio.ErrCredentials
	}
	conn, err := m.store.Connection(ctx, a, ref.Provider)
	if err != nil || conn.Version != ref.Generation || (write && !conn.CanWrite) {
		return s, metastudio.ErrCredentials
	}
	s.conn = conn
	s.token, err = m.store.Open(a, "token:"+ref.Provider, conn.Version, conn.Secret)
	if err != nil {
		return s, metastudio.ErrCredentials
	}
	raw, err := m.store.Open(a, "catalog:"+ref.Provider, conn.Version, conn.Catalog)
	if err != nil || json.Unmarshal([]byte(raw), &s.metaCatalog) != nil {
		return s, metastudio.ErrCatalog
	}
	return s, nil
}

func (m *metaStudio) catalog(c *fiber.Ctx) error {
	id, err := uuid.Parse(c.Query("generation"))
	if err != nil {
		return metaBad(c)
	}
	s, err := m.source(c.Context(), metaCaller(c).MetaActor, metaConnectionRef{c.Query("provider"), id}, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "catalog": s.metaCatalog, "connection": s.conn})
}

func (m *metaStudio) refresh(c *fiber.Ctx) error {
	var ref metaConnectionRef
	if !metaJSON(c, &ref, 512) {
		return metaBad(c)
	}
	a := metaCaller(c).MetaActor
	s, err := m.source(c.Context(), a, ref, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	if err = m.discover(c.Context(), a, &s.conn, s.token); err != nil {
		return metaProviderFailure(c, err)
	}
	if err = m.store.Refresh(c.Context(), a, s.conn); err != nil {
		return metaFailure(c, err)
	}
	s, err = m.source(c.Context(), a, ref, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "catalog": s.metaCatalog, "connection": s.conn})
}

func (m *metaStudio) query(c *fiber.Ctx) error {
	var in struct {
		Generation uuid.UUID       `json:"generation"`
		Action     string          `json:"action"`
		Args       json.RawMessage `json:"arguments"`
	}
	if !metaJSON(c, &in, 264<<10) || metastudio.ToolMode(in.Action) != "read" {
		return metaBad(c)
	}
	s, err := m.source(c.Context(), metaCaller(c).MetaActor, metaConnectionRef{metastudio.Paid, in.Generation}, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	tool, err := s.tool(in.Action)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 50*time.Second)
	defer cancel()
	out, err := m.ads.Call(ctx, s.token, tool, in.Args)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "output": out})
}

type metaSocialTarget struct {
	Generation uuid.UUID `json:"generation"`
	Page       string    `json:"page_id"`
	Instagram  string    `json:"instagram_id"`
	Platform   string    `json:"platform"`
}

func (m *metaStudio) recent(c *fiber.Ctx) error {
	var in metaSocialTarget
	if !metaJSON(c, &in, 1024) {
		return metaBad(c)
	}
	s, err := m.source(c.Context(), metaCaller(c).MetaActor, metaConnectionRef{metastudio.Social, in.Generation}, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	p, err := s.page(in.Page, in.Platform, in.Instagram)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 50*time.Second)
	defer cancel()
	rows, err := m.social.Recent(ctx, s.token, p, in.Platform)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "posts": rows})
}

// A separate, user-initiated read. No metric names, credentials, URLs or
// arbitrary Graph edges come from the client. Never persist these counts.
func (m *metaStudio) insights(c *fiber.Ctx) error {
	var in struct {
		metaSocialTarget
		PostID string `json:"post_id"`
	}
	if !metaJSON(c, &in, 1024) || in.Generation == uuid.Nil || in.PostID == "" {
		return metaBad(c)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 25*time.Second)
	defer cancel()
	actor := metaCaller(c).MetaActor
	ref := metaConnectionRef{metastudio.Social, in.Generation}
	source, err := m.source(ctx, actor, ref, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	page, err := source.page(in.Page, in.Platform, in.Instagram)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	stats, err := m.social.Insights(ctx, source.token, page, in.Platform, in.PostID)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	// The user may have been removed or the connection revoked or refreshed
	// while Meta verified the Page, its feed and the post.
	allowed, _, err := m.store.Rights(ctx, actor)
	if err != nil {
		return metaFailure(c, err)
	}
	if !allowed {
		return mcpFail(c, 403, "Ya no tienes acceso a Meta en esta cuenta.")
	}
	current, err := m.source(ctx, actor, ref, false)
	if err != nil {
		return metaProviderFailure(c, err)
	}
	if _, err = current.page(in.Page, in.Platform, in.Instagram); err != nil {
		return metaProviderFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "generation": in.Generation, "insights": stats})
}
