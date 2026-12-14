package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/contactavatar"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/ws"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

const profilePictureTimeout = 12 * time.Second

const (
	ProfilePictureCodeNotSet      = "whatsapp_photo_not_set"
	ProfilePictureCodePrivate     = "whatsapp_photo_private"
	ProfilePictureCodeUnavailable = "whatsapp_photo_unavailable"
)

type ProfilePictureError struct {
	Code string
	Err  error
}

func (e *ProfilePictureError) Error() string {
	if e == nil || e.Err == nil {
		return "WhatsApp profile picture unavailable"
	}
	return e.Err.Error()
}

func profilePictureError(code, message string) error {
	return &ProfilePictureError{Code: code, Err: fmt.Errorf("%s", message)}
}

func ProfilePictureErrorCode(err error) string {
	var typed *ProfilePictureError
	if errors.As(err, &typed) && typed.Code != "" {
		return typed.Code
	}
	return ProfilePictureCodeUnavailable
}

func IsProfilePictureEmptyCode(code string) bool {
	return code == ProfilePictureCodeNotSet || code == ProfilePictureCodePrivate
}

func classifyProfilePictureLookup(picture *types.ProfilePictureInfo, err error) error {
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		return profilePictureError(ProfilePictureCodePrivate, "La privacidad de WhatsApp no permite ver la foto de este contacto")
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet):
		return profilePictureError(ProfilePictureCodeNotSet, "Este contacto no tiene una foto visible en WhatsApp")
	case err != nil:
		return profilePictureError(ProfilePictureCodeUnavailable, "No se pudo consultar la foto de WhatsApp")
	case picture == nil || strings.TrimSpace(picture.URL) == "":
		return profilePictureError(ProfilePictureCodeNotSet, "Este contacto no tiene una foto visible en WhatsApp")
	default:
		return nil
	}
}

func (p *DevicePool) ConnectedAvatarDeviceIDs(accountID uuid.UUID) []uuid.UUID {
	p.mu.RLock()
	defer p.mu.RUnlock()
	ids := make([]uuid.UUID, 0)
	for id, instance := range p.devices {
		if instance == nil || instance.AccountID != accountID || instance.Client == nil || !instance.Client.IsConnected() {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// FetchProfilePicture retrieves the current WhatsApp profile picture without
// persisting it. The API uses this to provide an explicit compare-and-confirm
// step before replacing the Contact photo.
func (p *DevicePool) FetchProfilePicture(ctx context.Context, accountID, deviceID uuid.UUID, contactJID string) ([]byte, error) {
	instance := p.GetDevice(deviceID)
	if instance == nil || instance.AccountID != accountID {
		return nil, profilePictureError("device_not_found", "El dispositivo no pertenece a esta cuenta")
	}
	work, finish, err := p.startSessionWork(ctx, instance)
	if err != nil {
		return nil, profilePictureError("device_unavailable", "El dispositivo no está disponible")
	}
	defer finish()
	_, release, err := p.retainSessionBatch(work, instance)
	if err != nil {
		return nil, profilePictureError("device_unavailable", "El dispositivo no está disponible")
	}
	release()
	return p.fetchSessionProfilePicture(work, instance, contactJID)
}

// Provider and HTTP requests use the exact originating client and never run
// under the device gate. A delayed response cannot replace a new session's photo.
func (p *DevicePool) fetchSessionProfilePicture(ctx context.Context, instance *DeviceInstance, contactJID string) ([]byte, error) {
	if instance.Client == nil || !instance.Client.IsConnected() {
		return nil, profilePictureError("device_disconnected", "El dispositivo de WhatsApp está desconectado")
	}
	jid, err := types.ParseJID(strings.TrimSpace(contactJID))
	if err != nil || jid.IsEmpty() {
		return nil, profilePictureError("contact_without_whatsapp", "El contacto no tiene una identidad de WhatsApp válida")
	}
	jid = jid.ToNonAD()
	if jid.Server == types.HiddenUserServer {
		if pnJID := p.scopedPeerPhoneJID(ctx, instance, jid); !pnJID.IsEmpty() {
			jid = pnJID
		}
	}
	if jid.Server != types.DefaultUserServer && jid.Server != types.GroupServer {
		return nil, profilePictureError("contact_without_whatsapp", "La foto solo está disponible para contactos individuales de WhatsApp")
	}

	fetchCtx, cancel := context.WithTimeout(ctx, profilePictureTimeout)
	defer cancel()
	picture, err := instance.Client.GetProfilePictureInfo(fetchCtx, jid, &whatsmeow.GetProfilePictureParams{})
	if lookupErr := classifyProfilePictureLookup(picture, err); lookupErr != nil {
		return nil, lookupErr
	}
	pictureURL, err := url.Parse(strings.TrimSpace(picture.URL))
	if err != nil || pictureURL.Scheme != "https" || pictureURL.Hostname() == "" {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "WhatsApp devolvió una ubicación de foto inválida")
	}

	request, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, pictureURL.String(), nil)
	if err != nil {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "No se pudo preparar la descarga de la foto")
	}
	client := &http.Client{
		Timeout: profilePictureTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || req.URL.Scheme != "https" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "No se pudo descargar la foto de WhatsApp")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "WhatsApp rechazó la descarga de la foto")
	}
	if response.ContentLength > contactavatar.MaxInputBytes {
		return nil, profilePictureError("whatsapp_photo_invalid", "La foto de WhatsApp supera el tamaño permitido")
	}
	limited := io.LimitReader(response.Body, contactavatar.MaxInputBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil || len(data) == 0 {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "La foto de WhatsApp no pudo leerse")
	}
	if len(data) > contactavatar.MaxInputBytes {
		return nil, profilePictureError("whatsapp_photo_invalid", "La foto de WhatsApp supera el tamaño permitido")
	}
	if p.validateSessionWork(ctx, instance) != nil {
		return nil, profilePictureError("device_unavailable", "El dispositivo no está disponible")
	}
	return data, nil
}

// One queue per connection generation. Thousands of imported groups only
// allocate small jobs. At most four workers wait on WhatsApp or storage.
type automaticAvatarJob struct {
	contactID uuid.UUID
	jid       string
}

type automaticAvatarQueue struct {
	mu      sync.Mutex
	running int
	pending []automaticAvatarJob
}

const automaticAvatarWorkers = 4

func (q *automaticAvatarQueue) enqueue(job automaticAvatarJob) (launch bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = append(q.pending, job)
	if q.running >= automaticAvatarWorkers {
		return false
	}
	q.running++
	return true
}

func (q *automaticAvatarQueue) next(ctx context.Context) (automaticAvatarJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if ctx.Err() != nil || len(q.pending) == 0 {
		q.pending = nil
		q.running--
		return automaticAvatarJob{}, false
	}
	job := q.pending[0]
	q.pending[0] = automaticAvatarJob{}
	q.pending = q.pending[1:]
	return job, true
}

func (p *DevicePool) queueInitialContactAvatar(instance *DeviceInstance, contactID uuid.UUID, contactJID string) {
	if p == nil || instance == nil || p.repos == nil || p.repos.ContactAvatar == nil || p.storage == nil {
		return
	}
	work, finish, err := p.startSessionWork(context.Background(), instance)
	if err != nil {
		return
	}
	generation := work.Value(workGenerationKey{}).(*workGeneration)
	if !generation.avatars.enqueue(automaticAvatarJob{contactID, contactJID}) {
		finish()
		return
	}
	go func() {
		defer finish()
		for {
			job, ok := generation.avatars.next(generation.ctx)
			if !ok {
				return
			}
			p.fetchInitialContactAvatar(work, instance, job.contactID, job.jid)
		}
	}()
}

// ClaimAutomaticFetch is one-shot and OnlyIfEmpty protects manual uploads.
// The repository rechecks the session after storage I/O in its transaction.
func (p *DevicePool) fetchInitialContactAvatar(work context.Context, instance *DeviceInstance, contactID uuid.UUID, contactJID string) {
	ctx, cancel := context.WithTimeout(work, profilePictureTimeout+5*time.Second)
	defer cancel()
	batch, release, err := p.retainSessionBatch(ctx, instance)
	if err != nil {
		return
	}
	claimed, err := p.repos.ContactAvatar.ClaimAutomaticFetch(batch, instance.AccountID, contactID)
	release()
	if err != nil || !claimed {
		return
	}
	markFailure := func(code string) {
		batch, release, err := p.retainSessionBatch(ctx, instance)
		if err == nil {
			defer release()
			_ = p.repos.ContactAvatar.MarkWhatsAppCheck(batch, instance.AccountID, contactID, code)
		}
	}
	raw, err := p.fetchSessionProfilePicture(ctx, instance, contactJID)
	if err != nil {
		markFailure(ProfilePictureErrorCode(err))
		return
	}
	normalized, err := contactavatar.Normalize(raw)
	if err != nil {
		markFailure("whatsapp_photo_invalid")
		return
	}
	if p.validateSessionWork(ctx, instance) != nil {
		return
	}
	options := repository.SaveContactAvatarOptions{OnlyIfEmpty: true, AutomaticDeviceID: instance.ID}
	record, err := p.repos.ContactAvatar.Save(ctx, p.storage, instance.AccountID, contactID, "whatsapp", normalized, options)
	if err != nil || record == nil || record.AvatarURL == nil || p.validateSessionWork(ctx, instance) != nil {
		return
	}
	if p.cache != nil {
		_ = p.cache.DelPattern(ctx, "chats:"+instance.AccountID.String()+":*")
		_ = p.cache.DelPattern(ctx, "contacts:"+instance.AccountID.String()+":*")
	}
	if p.hub != nil {
		payload := map[string]interface{}{
			"action":        "avatar_updated",
			"contact_id":    contactID,
			"jid":           contactJID,
			"avatar_url":    record.AvatarURL,
			"revision":      record.Revision,
			"avatar_source": "whatsapp",
		}
		if domain.IsGroupJID(contactJID) {
			p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventChatUpdate, payload)
			return
		}
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermContacts, ws.EventContactUpdate, payload)
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermChats, ws.EventChatUpdate, payload)
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermLeads, ws.EventContactUpdate, payload)
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermEvents, ws.EventContactUpdate, payload)
		p.hub.BroadcastToAccountWithPermission(instance.AccountID, domain.PermPrograms, ws.EventContactUpdate, payload)
	}
}
