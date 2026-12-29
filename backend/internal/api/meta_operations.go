package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/metastudio"
	"github.com/naperu/clarin/internal/repository"
)

const metaLimit = 30

var metaFuture = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

type metaContent struct {
	Post        *metastudio.Post `json:"post,omitempty"`
	Arguments   json.RawMessage  `json:"arguments,omitempty"`
	Contract    string           `json:"contract,omitempty"`
	Destination string           `json:"destination,omitempty"`
}

type metaSave struct {
	ID          uuid.UUID        `json:"id"`
	Revision    int64            `json:"revision"`
	Generation  uuid.UUID        `json:"generation"`
	Title       string           `json:"title"`
	Action      string           `json:"action"`
	Provider    string           `json:"provider"`
	Review      bool             `json:"review"`
	ScheduledAt *time.Time       `json:"scheduled_at"`
	Post        *metastudio.Post `json:"post"`
	Arguments   json.RawMessage  `json:"arguments"`
}

func (m *metaStudio) agenda(c *fiber.Ctx) error {
	from, e := time.Parse(time.RFC3339Nano, c.Query("from"))
	until, u := time.Parse(time.RFC3339Nano, c.Query("until"))
	if e != nil || u != nil || !until.After(from) || until.Sub(from) > 8*24*time.Hour {
		return metaBad(c)
	}
	after, id := from.Add(-time.Microsecond), uuid.Nil
	if c.Query("after") != "" || c.Query("id") != "" {
		after, e = time.Parse(time.RFC3339Nano, c.Query("after"))
		id, u = uuid.Parse(c.Query("id"))
		if e != nil || u != nil || id == uuid.Nil || after.Before(from) || !after.Before(until) {
			return metaBad(c)
		}
	}
	rows, e := m.store.Agenda(c.Context(), metaCaller(c).MetaActor, from, until, after, id, metaLimit+1)
	if e != nil {
		return metaFailure(c, e)
	}
	return c.JSON(fiber.Map{"success": true, "operations": rows[:min(len(rows), metaLimit)], "has_more": len(rows) > metaLimit})
}

func (m *metaStudio) list(c *fiber.Ctx) error {
	before, id := metaFuture, uuid.Nil
	if c.Query("before") != "" || c.Query("id") != "" {
		var err error
		before, err = time.Parse(time.RFC3339Nano, c.Query("before"))
		if err != nil {
			return metaBad(c)
		}
		id, err = uuid.Parse(c.Query("id"))
		if err != nil {
			return metaBad(c)
		}
	}
	rows, err := m.store.Operations(c.Context(), metaCaller(c).MetaActor, metaLimit+1, before, id)
	if err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "operations": rows[:min(len(rows), metaLimit)], "has_more": len(rows) > metaLimit})
}

func (m *metaStudio) openContent(o repository.MetaOperation) (metaContent, error) {
	var content metaContent
	plain, err := m.store.Open(o.Actor, "content:"+o.Provider+":"+o.Action, o.ID, o.Content)
	if err != nil {
		return content, err
	}
	err = json.Unmarshal([]byte(plain), &content)
	if content.Post != nil && content.Post.Media == nil {
		content.Post.Media = []string{}
	}
	return content, err
}

func (m *metaStudio) detail(c *fiber.Ctx) error {
	id, err := messagingID(c)
	if err != nil {
		return metaBad(c)
	}
	a := metaCaller(c)
	o, err := m.store.Operation(c.Context(), a.MetaActor, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return mcpFail(c, 404, "No se encontró la operación.")
	}
	if err != nil {
		return metaFailure(c, err)
	}
	content, err := m.openContent(o)
	if err != nil {
		return metaFailure(c, err)
	}
	var result json.RawMessage
	if len(o.Result) > 0 {
		raw, err := m.store.Open(a.MetaActor, "result", o.ID, o.Result)
		if err != nil || !json.Valid([]byte(raw)) {
			return metaFailure(c, err)
		}
		result = json.RawMessage(raw)
	}
	return c.JSON(fiber.Map{"success": true, "operation": o, "content": content, "result": result, "generation": o.Generation})
}

func metaContract(tool metastudio.Tool) string {
	return metastudio.Hash(tool.Name + "\n" + tool.Mode + "\n" + tool.Description + "\n" + string(tool.Schema))
}

// Rebuild the destination or schema from this actor's catalog. A change
// between review and execution must not silently alter an approved action.
func (m *metaStudio) verify(ctx context.Context, data *metaContent, o repository.MetaOperation, src metaSource) error {
	if o.Provider == metastudio.Social {
		if data.Post == nil || o.Action != "publish" || o.Mode != "publish" {
			return metastudio.ErrArguments
		}
		p := data.Post
		resolved, err := m.resolveMetaAssets(ctx, o, *p, false)
		if err != nil {
			return err
		}
		if err := resolved.Validate(); err != nil {
			return err
		}
		page, err := src.page(p.PageID, p.Platform, p.InstagramID)
		if err != nil {
			return err
		}
		if p.Platform == "instagram" {
			if err = page.ValidateInstagramFormat(p.Format); err != nil {
				return err
			}
		}
		data.Destination = page.Name
		if p.Platform == "instagram" && page.InstagramUsername != "" {
			data.Destination = "@" + page.InstagramUsername
		}
		return nil
	}
	if o.Provider != metastudio.Paid || o.ScheduledAt != nil {
		return metastudio.ErrArguments
	}
	t, err := src.tool(o.Action)
	if err != nil || o.Mode != t.Mode || t.Mode == "read" {
		return metastudio.ErrCatalog
	}
	current := metaContract(t)
	if data.Contract != "" && data.Contract != current {
		return metastudio.ErrCatalog
	}
	data.Contract = current
	return t.Validate(data.Arguments)
}

const metaShortGrant = "La conexión con Meta vence antes de que se pueda completar la publicación. Adelanta la hora o renueva la conexión."

// Every worker step requires over a minute of valid access, including the
// last status check. Use the same minimum at review and atomic confirmation.
func (data metaContent) minimumValidity() time.Duration {
	if data.Post == nil {
		return time.Minute
	}
	return time.Minute + data.Post.MinimumWait()
}

func metaGrantCovers(now time.Time, scheduled, expires *time.Time, minimum time.Duration) bool {
	if scheduled != nil {
		now = *scheduled
	}
	return expires == nil || expires.After(now.Add(minimum))
}

func (m *metaStudio) save(c *fiber.Ctx) error {
	a := metaCaller(c)
	var in metaSave
	if !metaJSON(c, &in, 265<<10) || m.store.Cipher == nil || in.ID == uuid.Nil || in.Revision < 0 || !metastudio.ValidProvider(in.Provider) {
		return metaBad(c)
	}
	in.Title = strings.TrimSpace(in.Title)
	if !metastudio.ValidTitle(in.Title) || strings.IndexFunc(in.Title, unicode.IsControl) >= 0 {
		return metaBad(c)
	}
	o := repository.MetaOperation{Actor: a.MetaActor, ID: in.ID, Revision: in.Revision, Title: in.Title, Provider: in.Provider,
		Action: in.Action, Mode: "publish", State: "draft", ScheduledAt: in.ScheduledAt}
	if in.Post != nil && in.Post.Media == nil {
		in.Post.Media = []string{}
	}
	data := metaContent{Post: in.Post}
	if in.Provider == metastudio.Social {
		if in.Action != "publish" || in.Post == nil || len(in.Arguments) != 0 || len(in.Post.Media) > 20 ||
			(in.Post.Platform != "instagram" && in.Post.Platform != "facebook") {
			return metaBad(c)
		}
	} else {
		o.Mode = metastudio.ToolMode(in.Action)
		if o.Mode == "read" || in.ScheduledAt != nil || in.Post != nil || !metastudio.ValidToolName(in.Action) || len(in.Arguments) > 256<<10 {
			return metaBad(c)
		}
		var values map[string]any
		decoder := json.NewDecoder(bytes.NewReader(in.Arguments))
		decoder.UseNumber()
		if decoder.Decode(&values) != nil || values == nil {
			return metaBad(c)
		}
		if !metastudio.SafeAdDraft(values) {
			return metaBad(c)
		}
		// Canonicalize once. Review, confirmation and provider see the same
		// object, even if the submitted JSON contained duplicate keys.
		data.Arguments, _ = json.Marshal(values)
	}
	if in.Review {
		if !a.publish {
			return metaDenied(c)
		}
		src, err := m.source(c.Context(), a.MetaActor, metaConnectionRef{in.Provider, in.Generation}, true)
		if err != nil {
			return metaProviderFailure(c, err)
		}
		now := time.Now()
		if at := o.ScheduledAt; at != nil && (at.Before(now.Add(30*time.Second)) || at.After(now.AddDate(1, 0, 0))) {
			return mcpFail(c, 422, "Elige una fecha dentro del próximo año y deja al menos 30 segundos antes del envío.")
		}
		if err = m.verify(c.Context(), &data, o, src); err != nil {
			return metaProviderFailure(c, err)
		}
		if !metaGrantCovers(now, o.ScheduledAt, src.conn.Expires, data.minimumValidity()) {
			return mcpFail(c, 422, metaShortGrant)
		}
		o.State = "review"
		o.Generation = &src.conn.Version
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return metaBad(c)
	}
	o.Content, err = m.store.Seal(a.MetaActor, "content:"+o.Provider+":"+o.Action, o.ID, string(raw))
	if err != nil {
		return metaFailure(c, err)
	}
	o, err = m.store.Save(c.Context(), o)
	if err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "operation": o, "content": data})
}

func (m *metaStudio) confirm(c *fiber.Ctx) error {
	a := metaCaller(c)
	if !a.publish {
		return metaDenied(c)
	}
	var in struct {
		Revision int64  `json:"revision"`
		Confirm  bool   `json:"confirm"`
		Phrase   string `json:"phrase"`
	}
	id, err := messagingID(c)
	if err != nil || !metaJSON(c, &in, 256) || !in.Confirm || in.Revision <= 0 || m.store.Cipher == nil {
		return metaBad(c)
	}
	o, err := m.store.Operation(c.Context(), a.MetaActor, id)
	if err != nil {
		return metaFailure(c, err)
	}
	if o.State != "review" || o.Revision != in.Revision || o.Generation == nil {
		return metaFailure(c, repository.ErrMetaConflict)
	}
	required := map[string]string{"spend": "AUTORIZAR GASTO", "delete": "ELIMINAR", "audience": "AUTORIZAR DATOS"}
	if in.Phrase != required[o.Mode] {
		return mcpFail(c, 422, "Escribe la confirmación que aparece en la revisión.")
	}
	data, err := m.openContent(o)
	if err != nil {
		return metaFailure(c, err)
	}
	minimum := data.minimumValidity()
	confirmed, err := m.store.Confirm(c.Context(), a.MetaActor, id, in.Revision, minimum)
	// An immediate post may have lost its processing window while the
	// operator was reading the review. Only diagnose the original grant.
	if errors.Is(err, repository.ErrMetaConflict) && o.Provider == metastudio.Social {
		connections, _ := m.store.Connections(c.Context(), a.MetaActor)
		for _, conn := range connections {
			if conn.Provider == o.Provider && conn.Version == *o.Generation && !metaGrantCovers(time.Now(), o.ScheduledAt, conn.Expires, minimum) {
				return mcpFail(c, 422, metaShortGrant)
			}
		}
	}
	if err != nil {
		return metaFailure(c, err)
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return c.JSON(fiber.Map{"success": true, "operation": confirmed})
}

func (m *metaStudio) cancel(c *fiber.Ctx) error {
	var in struct {
		Revision int64 `json:"revision"`
	}
	id, err := messagingID(c)
	if err != nil || !metaJSON(c, &in, 128) || in.Revision <= 0 {
		return metaBad(c)
	}
	if err = m.store.Cancel(c.Context(), metaCaller(c).MetaActor, id, in.Revision); err != nil {
		return metaFailure(c, err)
	}
	return c.JSON(fiber.Map{"success": true})
}
