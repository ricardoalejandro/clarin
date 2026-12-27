package whatsapp

import (
	"net/url"
	"strings"

	"github.com/naperu/clarin/internal/domain"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

// Inspect the current message only. A quote can have a different origin.
func messageContexts(m *waE2E.Message) []*waE2E.ContextInfo {
	return []*waE2E.ContextInfo{
		m.GetExtendedTextMessage().GetContextInfo(), m.GetImageMessage().GetContextInfo(),
		m.GetVideoMessage().GetContextInfo(), m.GetAudioMessage().GetContextInfo(),
		m.GetDocumentMessage().GetContextInfo(), m.GetStickerMessage().GetContextInfo(),
		m.GetLocationMessage().GetContextInfo(), m.GetContactMessage().GetContextInfo(),
		m.GetButtonsResponseMessage().GetContextInfo(), m.GetTemplateButtonReplyMessage().GetContextInfo(),
		m.GetListResponseMessage().GetContextInfo(), m.GetInteractiveResponseMessage().GetContextInfo(),
	}
}

// Button IDs, raw form answers and native flow JSON are not display text.
func interactiveResponseText(m *waE2E.Message) string {
	env := inspectEnvelope(m)
	if env.protected() {
		return ""
	}
	m = env.content
	var text, fallback string
	switch {
	case m.GetButtonsResponseMessage() != nil:
		text, fallback = m.GetButtonsResponseMessage().GetSelectedDisplayText(), "[Respuesta a un botón]"
	case m.GetTemplateButtonReplyMessage() != nil:
		text, fallback = m.GetTemplateButtonReplyMessage().GetSelectedDisplayText(), "[Respuesta a un botón]"
	case m.GetListResponseMessage() != nil:
		text, fallback = m.GetListResponseMessage().GetTitle(), "[Respuesta a una lista]"
		if strings.TrimSpace(text) == "" {
			text = m.GetListResponseMessage().GetDescription()
		}
	case m.GetInteractiveResponseMessage() != nil:
		text, fallback = m.GetInteractiveResponseMessage().GetBody().GetText(), "[Respuesta interactiva]"
	default:
		return ""
	}
	if text = strings.TrimSpace(strings.ReplaceAll(text, "\x00", "")); text == "" {
		return fallback
	}
	return text
}

func referralPlatform(info *waE2E.ContextInfo, target string) string {
	for _, value := range []string{info.GetExternalAdReply().GetSourceApp(), info.GetEntryPointConversionApp(),
		info.GetEntryPointConversionExternalSource(), info.GetEntryPointConversionSource(), info.GetConversionSource()} {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "instagram", "ig":
			return "instagram"
		case "facebook", "fb":
			return "facebook"
		case "whatsapp", "wa":
			return "whatsapp"
		}
	}
	switch info.GetCrossAppSource() {
	case waE2E.ContextInfo_CROSS_APP_SOURCE_INSTAGRAM:
		return "instagram"
	case waE2E.ContextInfo_CROSS_APP_SOURCE_FACEBOOK:
		return "facebook"
	}
	// fb.me can also link to an Instagram ad. Its host alone is ambiguous.
	if u, err := url.Parse(target); err == nil {
		switch u.Host {
		case "instagram.com", "www.instagram.com", "instagr.am":
			return "instagram"
		case "facebook.com", "www.facebook.com", "m.facebook.com":
			return "facebook"
		}
	}
	return ""
}

// A click identifier, tracking payload, automatic greeting and remote media
// location never become customer text, an image request or a stored URL.
func referralPreview(info *waE2E.ContextInfo) (*domain.MessageLinkPreview, []byte) {
	ad, quoted := info.GetExternalAdReply(), info.GetQuotedAd()
	if info == nil || info.GetIsForwarded() || info.GetForwardingScore() > 0 || info.GetIsSpoiler() || ad.GetAdContextPreviewDismissed() {
		return nil, nil
	}
	target := domain.ReferralURL(ad.GetSourceURL())
	if target == "" {
		target = domain.ReferralURL(ad.GetAdPreviewURL())
	}
	p := domain.MessageLinkPreview{Platform: referralPlatform(info, target), URL: target}
	source := strings.ToLower(strings.TrimSpace(ad.GetSourceType()))
	switch {
	case quoted != nil || source == "ad" || ad.GetShowAdAttribution() || info.GetAlwaysShowAdAttribution() ||
		ad.GetCtwaClid() != "" || strings.EqualFold(info.GetEntryPointConversionSource(), "ctwa") ||
		strings.EqualFold(info.GetConversionSource(), "ctwa") || (ad != nil && ad.AdType != nil):
		p.Origin = "ad"
	case source == "post" || source == "reel" || source == "story":
		p.Origin = "post"
	case target != "":
		p.Origin = "referral"
	case p.Platform == "instagram" || p.Platform == "facebook":
		return &domain.MessageLinkPreview{Origin: "source", Platform: p.Platform}, nil
	default:
		return nil, nil
	}
	p.Title, p.Description = ad.GetTitle(), ad.GetBody()
	thumbnail := ad.GetThumbnail()
	if ad == nil {
		p.Title, p.Description = quoted.GetAdvertiserName(), quoted.GetCaption()
		thumbnail = quoted.GetJPEGThumbnail()
	}
	return domain.ValidatedMessagePreview("", p), thumbnail
}

// Use the same projection for live and replayed QR messages. Only attribute
// direct inbound messages, never our own, forwarded, group or private content.
func eventLinkPreview(evt *events.Message) (*domain.MessageLinkPreview, []byte) {
	if evt == nil || evt.IsViewOnce || evt.IsSpoiler {
		return nil, nil
	}
	preview, thumbnail := receivedLinkPreview(evt.Message, false)
	if !peerAuthoredMessage(evt) || evt.IsBotForwarded || evt.IsBotInvoke || evt.IsEdit {
		return preview, thumbnail
	}
	env := inspectEnvelope(evt.Message)
	if env.protected() || env.bot || env.invoke || env.edit {
		return preview, thumbnail
	}
	for _, info := range messageContexts(env.content) {
		if info == nil {
			continue
		}
		card, jpeg := referralPreview(info)
		if card != nil && (card.Origin != "source" || preview == nil) {
			return card, jpeg
		}
	}
	return preview, thumbnail
}
