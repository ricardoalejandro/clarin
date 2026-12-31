package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	AIHandoffPrompt = "Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?"
	AIHandoffNotice = "Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos."
)

// Never echo the request, quote the internal profile or ask for additional
// personal information. These replies end only this turn, not the conversation.
func AIBotPrivateReply() AIBotReply {
	return AIBotReply{HandoffReason: "unsafe", Text: "Puedo orientarte con información pública sobre nuestros servicios. ¿Qué te gustaría conocer?"}
}

func AIBotScopeReply() AIBotReply {
	return AIBotReply{HandoffReason: "policy", Text: "¿Qué te gustaría saber sobre nuestros servicios?"}
}

// Allow a short follow-up in the agent's voice, never an action or a
// contact destination. This turn stays outside conversational memory.
func AIBotScopeQuestion(text string) AIBotReply {
	reply := AIBotScopeReply()
	if SafeAIBotText(text, 240) && strings.IndexFunc(text, unicode.IsLetter) >= 0 && strings.HasSuffix(text, "?") &&
		strings.Count(text, "?") == 1 && !strings.ContainsAny(text, "\n\r@/:.\\<>[]{}=#") &&
		strings.IndexFunc(text, unicode.IsDigit) < 0 {
		reply.Text = text
	}
	return reply
}

// The trial compares what Clarín actually returned after applying its
// safeguards. This label has no authority in a live conversation.
func (r AIBotReply) TrialOutcome() string {
	switch {
	case r.AwaitingConfirmation:
		return "offer"
	case r.HandoffReason == "unsafe":
		return "privacy"
	case r.HandoffReason == "policy":
		return "off_topic"
	case r.HandoffReason == "accepted", r.HandoffReason == "declined", r.HandoffReason == "opt_out":
		return r.HandoffReason
	case r.ImageID != "":
		return "image"
	case r.Clarification:
		return "clarify"
	default:
		return "answer"
	}
}

func AIBotSensitiveReply(question string) AIBotReply {
	text := "Para proteger tus datos, vuelve a escribir tu consulta sin claves, códigos ni información privada."
	if utf8.RuneCountInString(question) > AIBotMaxMessage {
		text = "El mensaje es muy largo. ¿Puedes enviarme una consulta breve a la vez y sin datos privados?"
	}
	return AIBotReply{HandoffReason: "unsafe", Text: text}
}

// Only do-not-contact commands and data that cannot leave the server
// bypass contextual evaluation. A request or an answer never does.
func AIHandoffReason(question string) string {
	if AIBotOptOut(question) || splitStop(question) {
		return "opt_out"
	}
	if !SafeAIBotText(question, AIBotMaxMessage) {
		return "unsafe"
	}
	return ""
}

func splitStop(question string) bool {
	if !strings.ContainsAny(question, "\r\n") {
		return false
	}
	switch strings.ToLower(strings.Join(strings.Fields(question), "")) {
	case "stop", "baja", "unsubscribe":
		return true
	}
	return false
}

// The saved mode is compatibility data. Previously published direct agents
// must follow the same consent rule as new ones, without a republish.
func (p AIBotProfile) HandoffQuestion() string {
	prompt := strings.TrimSpace(p.HandoffPrompt)
	if prompt == "" {
		return AIHandoffPrompt
	}
	// Preserve the operator's wording verbatim. Append a consent question
	// only when the configured message is an announcement.
	if !strings.ContainsAny(prompt, "?？") {
		prompt += " ¿Quieres que te comuniquemos con una persona?"
	}
	return prompt
}

func (p AIBotProfile) HandoffReply(reason string) AIBotReply {
	r := AIBotReply{Handoff: true, HandoffReason: reason}
	switch reason {
	case "limit":
		return AIBotReply{Text: "Ahora mismo no puedo responder. Por favor, vuelve a escribirme más tarde."}
	case "requested", "policy", "loop":
		r.Handoff, r.AwaitingConfirmation = false, true
		r.Text = p.HandoffQuestion()
	case "accepted":
		r.Text = strings.TrimSpace(p.HandoffNotice)
		if r.Text == "" {
			r.Text = AIHandoffNotice
		}
	case "declined":
		r.Handoff = false
		r.Text = "Entendido, seguimos por aquí. ¿En qué puedo ayudarte?"
		if p.Voice == AcroVoiceID {
			r.Text = "De acuerdo, gracias por avisarnos. Seguimos por aquí cuando lo necesites."
		}
	}
	return r
}

func (p AIBotProfile) LocalHandoff(question string, _ bool) (AIBotReply, bool) {
	switch AIHandoffReason(question) {
	case "opt_out":
		return p.HandoffReply("opt_out"), true
	case "unsafe":
		return AIBotSensitiveReply(question), true
	default:
		return AIBotReply{}, false
	}
}

// Do not repeat a question whose answer the provider could not process.
// The next incoming message starts a fresh turn without a transfer.
func (p AIBotProfile) ModelFailure(pending bool) AIBotReply {
	reply := p.HandoffReply("policy")
	if pending {
		reply = AIBotReply{Text: "No pude procesar tu respuesta. Tu consulta sigue aquí y no se ha enviado al equipo. Por favor, vuelve a intentarlo más tarde."}
	}
	reply.ReplyFallback = "model"
	return reply
}

// Language belongs to the model. WhatsApp access, freshness, the complete
// turn and the exact operator-approved copy belong to Clarín. A partial
// quotation, a claim of authority or a contradictory result cannot consent.
func (p AIBotProfile) ModelHandoff(answer AIBotReply, pending bool, question string) AIBotReply {
	if answer.HandoffReason == "unsafe" {
		return AIBotPrivateReply()
	}
	if answer.Consent != "" || answer.Evidence != "" {
		if pending && strings.TrimSpace(question) != "" && SafeAIBotText(question, AIBotMaxMessage) &&
			answer == (AIBotReply{Consent: answer.Consent, Evidence: question}) {
			switch answer.Consent {
			case "accept":
				return p.HandoffReply("accepted")
			case "decline":
				return p.HandoffReply("declined")
			}
		}
		return p.HandoffReply("requested")
	}
	if answer.Handoff || answer.HandoffReason == "accepted" || answer.HandoffReason == "declined" {
		if answer.HandoffReason == "policy" {
			return p.HandoffReply("policy")
		}
		return p.HandoffReply("requested")
	}
	if !answer.AwaitingConfirmation {
		return answer
	}
	// A missing detail may precede the configured question. It never
	// replaces the invitation or supplies a second question.
	prompt := p.HandoffQuestion()
	context, _, _ := strings.Cut(answer.Text, "¿")
	context = strings.TrimSpace(context)
	if context != "" && !strings.ContainsAny(context, "?？") && SafeAIBotText(context+" "+prompt, AIBotMaxReply) {
		prompt = context + " " + prompt
	}
	return AIBotReply{Text: prompt, AwaitingConfirmation: true}
}
