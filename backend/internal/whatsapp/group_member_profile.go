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
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"golang.org/x/sync/singleflight"
)

type groupMemberPhotoEntry struct {
	data    []byte
	err     error
	expires time.Time
}
type groupMemberPhotoMemory struct {
	sync.Mutex
	entries map[string]groupMemberPhotoEntry
	bytes   int
	flight  singleflight.Group
}

var groupMemberPhotos = groupMemberPhotoMemory{entries: map[string]groupMemberPhotoEntry{}}
var groupMemberPhotoSlots = make(chan struct{}, 4)

// Leave one transport slot available for an explicit profile request.
var groupPreviewSlots = make(chan struct{}, cap(groupMemberPhotoSlots)-1)
var groupPreviewRequests = make(chan struct{}, 16)
var ErrGroupPhotoBusy = errors.New("group preview queue busy")

const groupMemberPhotoMaxBytes = 16 << 20
const groupMemberPhotoMaxEntries = 128

func groupMemberPhotoTTL(err error) time.Duration {
	if err == nil {
		return 10 * time.Minute
	}
	switch ProfilePictureErrorCode(err) {
	case ProfilePictureCodePrivate, ProfilePictureCodeNotSet:
		return time.Minute
	default:
		// A user retry must be able to recover immediately after a transient
		// provider/download failure or a cancelled request.
		return 0
	}
}

func groupMemberPhotoKey(accountID, deviceID uuid.UUID, group string, member domain.GroupParticipant, preview bool, session string) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%t|%s", accountID, deviceID, group, member.JID, member.LID, preview, session)
}
func (c *groupMemberPhotoMemory) get(key string, now time.Time) (groupMemberPhotoEntry, bool) {
	c.Lock()
	defer c.Unlock()
	e, ok := c.entries[key]
	if ok && !now.Before(e.expires) {
		delete(c.entries, key)
		c.bytes -= len(e.data)
		ok = false
	}
	return e, ok
}
func (c *groupMemberPhotoMemory) put(key string, e groupMemberPhotoEntry) {
	c.Lock()
	defer c.Unlock()
	if old, ok := c.entries[key]; ok {
		c.bytes -= len(old.data)
		delete(c.entries, key)
	}
	for len(c.entries) >= groupMemberPhotoMaxEntries || c.bytes+len(e.data) > groupMemberPhotoMaxBytes {
		oldestKey := ""
		var oldest time.Time
		for k, v := range c.entries {
			if oldestKey == "" || v.expires.Before(oldest) {
				oldestKey, oldest = k, v.expires
			}
		}
		if oldestKey == "" {
			return
		}
		c.bytes -= len(c.entries[oldestKey].data)
		delete(c.entries, oldestKey)
	}
	c.entries[key] = e
	c.bytes += len(e.data)
}

// This read verifies current remote membership without creating CRM records.
func (p *DevicePool) FreshGroupParticipant(ctx context.Context, accountID, deviceID uuid.UUID, groupJID string, expected domain.GroupParticipant) (domain.GroupParticipant, error) {
	instance, err := p.reportDevice(accountID, deviceID)
	if err != nil {
		return domain.GroupParticipant{}, err
	}
	group, err := types.ParseJID(groupJID)
	if err != nil || group.Server != types.GroupServer {
		return domain.GroupParticipant{}, ErrGroupReportInvalidGroup
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	info, err := instance.Client.GetGroupInfo(requestCtx, group)
	if err != nil {
		return domain.GroupParticipant{}, fmt.Errorf("%w: %v", ErrGroupReportUpstream, err)
	}
	if info == nil {
		return domain.GroupParticipant{}, ErrGroupReportGroupNotFound
	}
	var ownPN types.JID
	if instance.Client.Store.ID != nil {
		ownPN = instance.Client.Store.ID.ToNonAD()
	}
	_, members := groupProjection(info, ownPN, instance.Client.Store.LID, false)
	selfPresent := false
	for _, m := range members {
		selfPresent = selfPresent || m.IsSelf
	}
	if !selfPresent {
		return domain.GroupParticipant{}, ErrGroupReportGroupNotFound
	}
	for _, m := range members {
		if memberIdentityAliasesIntersect(m, expected) {
			// Record only the matched participant's current remote aliases;
			// cached legacy projections are not proof of a phone relationship.
			for _, part := range info.Participants {
				current := resolveGroupMemberIdentity(part, ownPN, instance.Client.Store.LID, types.EmptyJID, nil)
				if memberIdentityAliasesIntersect(current, m) {
					if err := p.observePeerGroupMetadata(ctx, instance, &types.GroupInfo{Participants: []types.GroupParticipant{part}}, nil); err != nil {
						return domain.GroupParticipant{}, err
					}
					break
				}
			}
			m, err = p.ResolveCachedGroupParticipant(ctx, accountID, deviceID, m)
			if err != nil {
				return domain.GroupParticipant{}, err
			}
			// An unverified legacy PN must not remain a usable address.
			if m.Phone != "" || !strings.HasSuffix(expected.JID, "@s.whatsapp.net") {
				m.JID = expected.JID
			}
			return m, nil
		}
	}
	return domain.GroupParticipant{}, ErrGroupReportGroupNotFound
}

func memberIdentityAliasesIntersect(a, b domain.GroupParticipant) bool {
	stableLID := func(m domain.GroupParticipant) string {
		if m.LID != "" {
			return m.LID
		}
		if strings.HasSuffix(m.JID, "@lid") {
			return m.JID
		}
		return ""
	}
	if left, right := stableLID(a), stableLID(b); left != "" && right != "" {
		return left == right
	}
	for _, x := range []string{a.JID, a.LID} {
		if x != "" && (x == b.JID || x == b.LID) {
			return true
		}
	}
	return false
}

func (p *DevicePool) GroupParticipantAbout(ctx context.Context, accountID, deviceID uuid.UUID, member domain.GroupParticipant) (string, string, error) {
	instance, err := p.reportDevice(accountID, deviceID)
	if err != nil {
		return "", "unavailable", err
	}
	if member.Phone == "" {
		return "", "unavailable", nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	jid := types.NewJID(member.Phone, types.DefaultUserServer)
	info, err := p.getUserInfoWithIdentity(requestCtx, instance, []types.JID{jid}, deviceSessionFingerprint(instance.Client.Store))
	if err != nil {
		return "", "unavailable", err
	}
	item, ok := info[jid]
	if ok && !groupParticipantProfileIdentityMatches(member, item) {
		return "", "unavailable", ErrGroupReportGroupNotFound
	}
	if !ok {
		return "", "unavailable", nil
	}
	text := strings.TrimSpace(item.Status)
	if text == "" {
		return "", "empty", nil
	}
	runes := []rune(text)
	if len(runes) > 2048 {
		text = string(runes[:2048])
	}
	return text, "available", nil
}

// A phone can be reassigned while a profile request is in flight. Do not show
// the new owner's profile in a panel opened for a different stable LID.
func groupParticipantProfileIdentityMatches(member domain.GroupParticipant, info types.UserInfo) bool {
	expected := member.LID
	if expected == "" && strings.HasSuffix(member.JID, "@lid") {
		expected = member.JID
	}
	return expected == "" || info.LID.IsEmpty() || expected == info.LID.ToNonAD().String()
}

func (p *DevicePool) GroupParticipantPhoto(ctx context.Context, accountID, deviceID uuid.UUID, group string, member domain.GroupParticipant, preview bool) ([]byte, error) {
	return p.groupParticipantPhoto(ctx, accountID, deviceID, group, member, preview, "")
}

// GroupSenderPreview is a low-priority read bound to the session that proved
// the roster alias. Keep it separate from an explicit profile-photo request.
func (p *DevicePool) GroupSenderPreview(ctx context.Context, accountID, deviceID uuid.UUID, group string, member domain.GroupParticipant, session string) ([]byte, error) {
	if session == "" {
		return nil, ErrGroupReportDeviceNotConnected
	}
	return p.groupParticipantPhoto(ctx, accountID, deviceID, group, member, true, session)
}

func (p *DevicePool) groupParticipantPhoto(ctx context.Context, accountID, deviceID uuid.UUID, group string, member domain.GroupParticipant, preview bool, expected string) ([]byte, error) {
	// Check provider and device ownership before consulting this shared cache.
	instance, err := p.reportDevice(accountID, deviceID)
	if err != nil {
		return nil, err
	}
	_, session := instance.companionIdentity()
	if session == "" || (expected != "" && session != expected) {
		return nil, ErrGroupReportDeviceNotConnected
	}
	key := groupMemberPhotoKey(accountID, deviceID, group, member, preview, session)
	data, err := groupMemberPhotos.load(ctx, key, expected != "", func() ([]byte, error) {
		if err := p.requirePeerIdentitySession(instance, session); err != nil {
			return nil, err
		}
		data, err := p.fetchGroupParticipantPhoto(ctx, accountID, deviceID, group, member, preview)
		if changed := p.requirePeerIdentitySession(instance, session); changed != nil {
			return nil, changed
		}
		return data, err
	})
	if changed := p.requirePeerIdentitySession(instance, session); changed != nil {
		return nil, changed
	}
	return data, err
}

func (c *groupMemberPhotoMemory) load(ctx context.Context, key string, background bool, fetch func() ([]byte, error)) ([]byte, error) {
	if entry, ok := c.get(key, time.Now()); ok {
		return entry.data, entry.err
	}
	result := c.flight.DoChan(key, func() (interface{}, error) {
		if entry, ok := c.get(key, time.Now()); ok {
			return entry.data, entry.err
		}
		// Coalesce duplicates and private-photo misses before admission. A
		// busy canvas must not accumulate unbounded work for WhatsApp.
		if background {
			select {
			case groupPreviewRequests <- struct{}{}:
				defer func() { <-groupPreviewRequests }()
			default:
				return nil, ErrGroupPhotoBusy
			}
			select {
			case groupPreviewSlots <- struct{}{}:
				defer func() { <-groupPreviewSlots }()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		select {
		case groupMemberPhotoSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		defer func() { <-groupMemberPhotoSlots }()
		data, err := fetch()
		ttl := groupMemberPhotoTTL(err)
		if ctx.Err() == nil && ttl > 0 {
			c.put(key, groupMemberPhotoEntry{data: data, err: err, expires: time.Now().Add(ttl)})
		}
		return data, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case value := <-result:
		if value.Err != nil {
			return nil, value.Err
		}
		return value.Val.([]byte), nil
	}
}

func (p *DevicePool) fetchGroupParticipantPhoto(ctx context.Context, accountID, deviceID uuid.UUID, group string, member domain.GroupParticipant, preview bool) ([]byte, error) {
	operationCtx, release, err := p.retainDeviceOperation(ctx, accountID, deviceID)
	if err != nil {
		return nil, err
	}
	defer release()
	instance, err := p.reportDevice(accountID, deviceID)
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(member.JID)
	if err != nil || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
		return nil, ErrGroupReportInvalidGroup
	}
	groupJID, err := types.ParseJID(group)
	if err != nil || groupJID.Server != types.GroupServer {
		return nil, ErrGroupReportInvalidGroup
	}
	return fetchProfilePhoto(operationCtx, instance, jid, whatsmeow.GetProfilePictureParams{Preview: preview, CommonGID: groupJID})
}

func fetchProfilePhoto(ctx context.Context, instance *DeviceInstance, jid types.JID, params whatsmeow.GetProfilePictureParams) ([]byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	picture, err := instance.Client.GetProfilePictureInfo(requestCtx, jid, &params)
	if err = classifyProfilePictureLookup(picture, err); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(picture.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "WhatsApp devolvió una foto no disponible")
	}
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	response, err := client.Do(request)
	if err != nil {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "No se pudo descargar la foto de WhatsApp")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 || response.ContentLength > contactavatar.MaxInputBytes {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "La foto de WhatsApp no está disponible")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, contactavatar.MaxInputBytes+1))
	if err != nil {
		return nil, err
	}
	data, err = contactavatar.Normalize(data)
	if err != nil {
		return nil, profilePictureError(ProfilePictureCodeUnavailable, "La foto de WhatsApp no es válida")
	}
	return data, nil
}
