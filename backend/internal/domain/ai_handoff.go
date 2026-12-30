package domain

import (
	"regexp"
	"strings"
	"unicode"
)

const (
	AIHandoffPrompt = "Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?"
	AIHandoffNotice = "Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos."
)

func handoffWords(s string) string {
	s = strings.Map(func(r rune) rune {
		switch unicode.ToLower(r) {
		case 'á':
			return 'a'
		case 'é':
			return 'e'
		case 'í':
			return 'i'
		case 'ó':
			return 'o'
		case 'ú':
			return 'u'
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

const (
	humanNoun   = `(?:(?:un|una|el|la|otra|otro|al|con) )?(?:(?:asesora?|agente|operadora?|representante)(?: real| human[oa])?|humano|humana|persona(?: real| humana| del equipo| de verdad)?|alguien(?: del equipo)?|atencion (?:personal|humana))`
	contactVerb = `(?:hablar|conversar|comunicarme|contactarme|comunicar|comunicas|comunica|comuniquen|comuniques|comunique|comunicame|conectar|conectame|pasame|pasar|pases|pasen|derivame|derivar|transferir|transfiere|transfiereme)`
	requestVerb = `(?:quiero|necesito|quisiera|prefiero|solicito)`
	serviceVerb = `(?:me|nos) (?:atienda|atiende|atendiera|contacte|llame|responda|puede atender|puede ayudar|podria atender)`
)

var (
	handoffShort  = regexp.MustCompile(`^(?:(?:hola|por favor|porfavor|porfa|necesito|quiero|quisiera|prefiero|pasame|comunicame|me pasas|me comunica|me comunicas) )*` + humanNoun + `(?: por favor| porfavor| porfa| gracias)?$`)
	handoffDirect = regexp.MustCompile(`(?:^| )` + contactVerb + ` (?:a |al |con )(?:` + humanNoun + `|(?:el )?equipo)(?:$| (?:por favor|porfavor|porfa|ahora|para|sobre|de|que|gracias)(?: |$))` +
		`|(?:^| )(?:` + serviceVerb + `|` + requestVerb + `) ` + humanNoun + `(?:$| (?:por favor|porfavor|para|que|ahora|gracias)(?: |$))` +
		`|(?:^| )(?:speak|talk) (?:to|with) (?:a )?(?:person|human|agent)(?: |$)`)
	handoffHypothetical = regexp.MustCompile(`^si (?:quiero|necesito|quisiera|deseo) .+ (?:que|como|cuando|donde|cuanto|quien|cual) `)
	handoffYesRequest   = regexp.MustCompile(`^si (?:quiero |deseo )?(?:hablar con |comunicarme con )?` + humanNoun + `(?: por favor| gracias)?$`)
	handoffNegative     = regexp.MustCompile(`(?:^| )(?:no|sin|nunca|tampoco|evitar|cancelar|nope|not|dont|don t)(?: |$)`)
	handoffYes          = regexp.MustCompile(`^(?:(?:si|claro|ok|dale|de acuerdo|por supuesto|acepto|confirmo|adelante|correcto|esta bien|vale|yes|perfecto|por favor|porfavor|porfa)(?: |$))+(?:gracias|pasame|quiero|deseo|estoy de acuerdo|que me atienda una persona|quedo atento|quedo atenta)?$`)
	handoffNo           = regexp.MustCompile(`^(?:no|no gracias|no por favor|mejor no|ya no|no por ahora|no ahora|no hace falta|ahora no|cancelar|cancela|cancelalo|sigue tu|sigamos aqui|continuemos aqui|prefiero seguir contigo|prefiero seguir aqui|dejalo asi|no quiero|no deseo|no quiero hablar con nadie|no quiero (?:hablar con )?` + humanNoun + `)(?: gracias)?$`)
)

// Local decisions never send a private text to a model. A single word inside
// an ordinary question ("¿eres un agente virtual?") does not request a transfer.
func AIHandoffReason(question string) string {
	if AIBotOptOut(question) {
		return "opt_out"
	}
	if !SafeAIBotText(question, AIBotMaxMessage) {
		return "unsafe"
	}
	words := handoffWords(question)
	if !handoffHypothetical.MatchString(words) && !handoffNegative.MatchString(words) && (handoffShort.MatchString(words) || handoffDirect.MatchString(words)) {
		return "requested"
	}
	return ""
}

// A prompt is a normal agent reply. Only the notice actually transfers control.
// A declined offer closes the pending state and leaves the agent available.
func (p AIBotProfile) HandoffReply(reason string) AIBotReply {
	r := AIBotReply{Handoff: true, HandoffReason: reason}
	// A previous publication never opts in implicitly.
	if p.HandoffMode == "" {
		return r
	}
	switch reason {
	case "requested":
		if p.HandoffMode == "confirm" {
			r.Handoff = false
			r.AwaitingConfirmation = true
			r.Text = p.HandoffPrompt
			if r.Text == "" {
				r.Text = AIHandoffPrompt
			}
			break
		}
		fallthrough
	case "accepted":
		r.Text = p.HandoffNotice
		if r.Text == "" {
			r.Text = AIHandoffNotice
		}
	case "declined":
		r.Handoff = false
		r.Text = "Entendido, seguimos por aquí. ¿En qué puedo ayudarte?"
	}
	return r
}

func (p AIBotProfile) LocalHandoff(question string, pending bool) (AIBotReply, bool) {
	reason := AIHandoffReason(question)
	if pending && p.HandoffMode != "" && (reason == "" || reason == "requested") {
		words := handoffWords(question)
		switch {
		case handoffYes.MatchString(words), handoffYesRequest.MatchString(words):
			reason = "accepted"
		case handoffNo.MatchString(words):
			reason = "declined"
		}
	}
	if reason == "" {
		return AIBotReply{}, false
	}
	return p.HandoffReply(reason), true
}

// A model may suggest a handoff, never author a notice. Only a short-lived
// verified offer can turn an acceptance into an immediate transfer.
func (p AIBotProfile) ModelHandoff(answer AIBotReply, pending bool) AIBotReply {
	if !answer.Handoff {
		if p.HandoffMode == "" {
			answer.AwaitingConfirmation = false
		}
		return answer
	}
	reason := answer.HandoffReason
	switch reason {
	case "accepted":
		if !pending {
			// Even in direct mode, a stale "yes" cannot authorize a transfer.
			if p.HandoffMode == "direct" {
				p.HandoffMode = "confirm"
			}
			reason = "requested"
		}
	case "requested":
	default:
		reason = "policy"
	}
	return p.HandoffReply(reason)
}
