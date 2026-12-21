package whatsapp

import "go.mau.fi/whatsmeow/types/events"

func audioMessagePreview(ptt *bool) string {
	if ptt != nil && *ptt {
		return "🎙️ Nota de voz"
	}
	return "🎵 Audio"
}

// Keep only a listen-once placeholder. Whatsmeow unwraps the outer envelope
// before dispatch but the audio can independently carry its own ViewOnce bit.
// Normalize on a local copy so persistence and WS projection see the same
// restriction, without mutating the event shared with other handlers.
func receivePrivateAudio(evt *events.Message, download func() (*storedMediaResult, error)) (*events.Message, *storedMediaResult) {
	evt = projectPrivateEvent(evt)
	if evt.IsViewOnce || evt.IsSpoiler {
		return evt, nil
	}
	stored, err := download()
	if err != nil {
		return evt, nil
	}
	return evt, stored
}
