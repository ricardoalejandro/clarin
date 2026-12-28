package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/ws"
)

func reviewAccess(c *fiber.Ctx) repository.ReviewAccess {
	claims, _ := c.Locals("claims").(*service.JWTClaims)
	permissions := claimsPermissions(claims)
	can := func(p string) bool { return hasModulePermission(permissions, p) }
	return repository.ReviewAccess{Account: c.Locals("account_id").(uuid.UUID), Actor: c.Locals("user_id").(uuid.UUID), Leads: can(domain.PermLeads), Chats: can(domain.PermChats), Events: can(domain.PermEvents), Programs: can(domain.PermPrograms), Tasks: can(domain.PermTasks), Campaigns: can(domain.PermBroadcasts)}
}
func readReviewBody(c *fiber.Ctx, out any) bool {
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	return d.Decode(out) == nil && d.Decode(new(any)) == io.EOF
}
func invalidReview(c *fiber.Ctx) error {
	return c.Status(400).JSON(fiber.Map{"success": false, "error": "Revisa los datos seleccionados."})
}
func reviewFailed(c *fiber.Ctx, err error) error {
	msg := repository.ReviewFailure(err)
	if msg != "" {
		return c.Status(409).JSON(fiber.Map{"success": false, "error": msg})
	}
	log.Printf("[contacts] review %s failed (%T)", c.Path(), err)
	return c.Status(500).JSON(fiber.Map{"success": false, "error": "No se pudo completar la revisión. Vuelve a intentarlo."})
}
func (s *Server) handleGetContactDuplicates(c *fiber.Ctx) error {
	a := reviewAccess(c)
	view := c.Query("view")
	key := "contacts:" + a.Account.String() + ":review-count"
	if a.Chats {
		key += ":chats"
	}
	if c.Query("count") == "1" {
		view = "count"
		if s.cache != nil {
			if data, err := s.cache.Get(c.Context(), key); err == nil && data != nil {
				c.Type("json")
				return c.Send(data)
			}
		}
	}
	page, err := s.repos.Contact.ContactReviews(c.Context(), a, view, c.QueryInt("offset", 0), c.QueryInt("limit", 100))
	if err != nil {
		return reviewFailed(c, err)
	}
	if view == "count" {
		data, _ := json.Marshal(fiber.Map{"success": true, "count": page.Count})
		if s.cache != nil {
			_ = s.cache.Set(c.Context(), key, data, 60*time.Second)
		}
		c.Type("json")
		return c.Send(data)
	}
	return c.JSON(fiber.Map{"success": true, "count": page.Count, "groups": page.Groups, "total": page.Total, "history": page.History})
}
func (s *Server) handleContactReviewDecision(c *fiber.Ctx) error {
	var req struct {
		GroupKey string `json:"group_key"`
		Action   string `json:"action"`
	}
	if !readReviewBody(c, &req) {
		return invalidReview(c)
	}
	a := reviewAccess(c)
	if err := s.repos.Contact.ReviewDecision(c.Context(), a, req.GroupKey, req.Action); err != nil {
		return reviewFailed(c, err)
	}
	s.invalidateContactsCache(a.Account)
	if s.hub != nil {
		s.hub.BroadcastToAccountWithPermission(a.Account, domain.PermContacts, ws.EventContactUpdate, fiber.Map{"action": "review_changed"})
	}
	return c.JSON(fiber.Map{"success": true})
}
func (s *Server) handlePreviewMergeContacts(c *fiber.Ctx) error {
	var req repository.ReviewRequest
	if !readReviewBody(c, &req) {
		return invalidReview(c)
	}
	plan, err := s.repos.Contact.PreviewMergeContactsForActor(c.Context(), reviewAccess(c), req)
	if err != nil {
		return reviewFailed(c, err)
	}
	return c.JSON(fiber.Map{"success": true, "preview": plan})
}
func (s *Server) handleMergeContacts(c *fiber.Ctx) error {
	var req repository.ReviewRequest
	if !readReviewBody(c, &req) {
		return invalidReview(c)
	}
	a := reviewAccess(c)
	result, err := s.repos.Contact.MergeContactsForActor(c.Context(), a, req)
	if err != nil {
		return reviewFailed(c, err)
	}
	s.invalidateContactTreeCaches(a.Account)
	s.invalidateTasksCache(a.Account)
	s.invalidateProgramsCache(a.Account)
	if s.hub != nil && !result.Replayed {
		s.hub.BroadcastToAccountWithAnyPermission(a.Account, []string{domain.PermContacts, domain.PermChats, domain.PermEvents, domain.PermLeads, domain.PermPrograms}, ws.EventContactUpdate, fiber.Map{"action": "merged", "contact_id": req.KeepID, "merge_ids": req.MergeIDs})
		for _, impact := range result.Events {
			s.hub.BroadcastToAccountWithPermission(a.Account, domain.PermEvents, ws.EventEventParticipantUpdate, fiber.Map{"event_id": impact.EventID, "action": "tag_sync_reconcile"})
		}
		for _, group := range result.Conversations {
			if !group.Verified || group.Sources < 2 || group.RootID == uuid.Nil {
				continue
			}
			chat, err := s.repos.Chat.GetByID(c.Context(), group.RootID)
			if err != nil || !chatBelongsToAccount(chat, a.Account) {
				continue
			}
			s.hub.BroadcastToAccountWithPermission(a.Account, domain.PermChats, "chat_continuity_reconciled", fiber.Map{
				"device_id": chat.DeviceID, "canonical_chat_id": chat.ID, "alias_chat_ids": chat.AliasChatIDs,
				"binding_revision": chat.BindingRevision, "binding_state": chat.BindingState,
			})
		}
	}
	return c.JSON(fiber.Map{"success": true, "contact": result.Contact, "replayed": result.Replayed})
}
