package api

import (
	"context"
	"encoding/json"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/naperu/clarin/internal/domain"
)

// Store only an authenticated, short-lived proposal. A profile change and
// an event registration are different operations, each with its own prompt.
type botAIProfileChange struct {
	Fields    []string  `json:"fields"`
	ExpiresAt time.Time `json:"expires_at"`
	Sealed    []byte    `json:"sealed"`
}

type botAIProposal struct {
	Data     BotAIContactData
	Revision string
}

func botAIProfileScope(in botAIInbound) []byte {
	return []byte("clarin:bot-ai:profile:v1:" + in.AccountID.String() + ":" + in.BotID.String() + ":" + in.DeviceID.String() + ":" + in.ChatID.String() + ":" + in.ContactID.String() + ":" + in.MessageID.String())
}

func botAISealChange(in botAIInbound, profile botAIProfile, data BotAIContactData) (*botAIProfileChange, error) {
	cipher, err := botAICipher()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(botAIProposal{Data: data, Revision: profile.Revision})
	if err != nil {
		return nil, err
	}
	sealed, err := cipher.Seal(string(raw), botAIProfileScope(in))
	if err != nil {
		return nil, err
	}
	return &botAIProfileChange{Fields: profile.Changes, Sealed: sealed, ExpiresAt: time.Now().Add(botAIConfirmTTL)}, nil
}

func botAIOpenChange(source botAIInbound, change *botAIProfileChange) (botAIProposal, bool) {
	var proposal botAIProposal
	if change == nil || !time.Now().Before(change.ExpiresAt) {
		return proposal, false
	}
	cipher, err := botAICipher()
	if err != nil {
		return proposal, false
	}
	value, err := cipher.Open(change.Sealed, botAIProfileScope(source))
	if err != nil || json.Unmarshal([]byte(value), &proposal) != nil || proposal.Revision == "" {
		return botAIProposal{}, false
	}
	return proposal, true
}

var (
	botAIThirdPartyRE = regexp.MustCompile(`\b(para|de|a) (mi|mis|su|sus) (hij[oa]s?|herman[oa]s?|amig[oa]s?|pareja|espos[oa]|mama|papa|padres?|madre|sobrin[oa]s?|prim[oa]s?|compañer[oa]s?)\b|\b(para|a|de) (otra persona|alguien mas|un tercero)\b|\b(inscribirl[oa]s?|registrarl[oa]s?)\b`)
	botAIDigitsRE     = regexp.MustCompile(`^[0-9]+$`)
)

func botAIThirdParty(text string) bool {
	return botAIThirdPartyRE.MatchString(botAIWords(text))
}

func botAINormalizeField(v string) string {
	return strings.ToLower(strings.Join(strings.Fields(v), " "))
}

// Match whole tokens in this customer's current burst, never a substring
// from an event, a previous turn, a phone number or the provider's context.
func botAIContainsField(body, value string) bool {
	target := []rune(botAINormalizeField(value))
	if len(target) == 0 {
		return false
	}
	chars := []rune(botAINormalizeField(body))
	boundary := func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune("@_+-", r)
	}
	for i := 0; i+len(target) <= len(chars); i++ {
		end := i + len(target)
		if chars[i] == target[0] && (i == 0 || boundary(chars[i-1])) && (end == len(chars) || boundary(chars[end])) &&
			string(chars[i:end]) == string(target) {
			return true
		}
	}
	return false
}

func botAIPhoneDigits(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "+")
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("()-.", r) {
			return -1
		}
		return r
	}, v)
}

func botAIVerifiedData(data BotAIContactData, bodies []string) BotAIContactData {
	if data.ThirdParty {
		return BotAIContactData{ThirdParty: true}
	}
	for _, body := range bodies {
		if botAIThirdParty(body) {
			return BotAIContactData{ThirdParty: true}
		}
	}
	contains := func(value string) bool {
		for _, body := range bodies {
			if botAIContainsField(body, value) {
				return true
			}
		}
		return false
	}
	for _, s := range []*string{&data.Name, &data.LastName, &data.Address, &data.Email, &data.DNI, &data.Phone} {
		*s = strings.TrimSpace(*s)
		if !contains(*s) || strings.ContainsAny(*s, "\x00\r\n") {
			*s = ""
		}
	}
	if addr, err := mail.ParseAddress(data.Email); err != nil || addr.Address != data.Email {
		data.Email = ""
	}
	if d := botAIPhoneDigits(data.Phone); len(d) < 7 || len(d) > 15 || !botAIDigitsRE.MatchString(d) {
		data.Phone = ""
	}
	if len(data.DNI) != 8 || !botAIDigitsRE.MatchString(data.DNI) {
		data.DNI = ""
	}
	if data.Age < 1 || data.Age > 120 || !contains(strconv.Itoa(data.Age)) {
		data.Age = 0
	}
	return data
}

func botAIMissingFields(profile botAIProfile) []string {
	var missing []string
	if !profile.HasName {
		missing = append(missing, "nombre completo")
	}
	if !profile.HasPhone {
		missing = append(missing, "número de celular")
	}
	if !profile.HasEmail {
		missing = append(missing, "correo electrónico")
	}
	if !profile.HasAge {
		missing = append(missing, "edad")
	}
	return missing
}

func botAIJoinFields(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	if len(labels) == 1 {
		return labels[0]
	}
	return strings.Join(labels[:len(labels)-1], ", ") + " y " + labels[len(labels)-1]
}

func botAIChangeQuestion(fields []string) string {
	return "Ya hay datos guardados en tu ficha. ¿Confirmas que quieres actualizar " + botAIJoinFields(fields) + " con lo que acabas de indicar? Responde «Sí, confirmo» para actualizar tu ficha."
}

func botAIChangeReply(memory botAIMemory, cards []domain.EventBotCard, now time.Time) botAIPlan {
	last := len(memory.Messages) - 1
	change := memory.Change
	if change == nil || last < 0 || !now.Before(change.ExpiresAt) || memory.Messages[last].Role != "assistant" ||
		memory.Messages[last].Content != botAIChangeQuestion(change.Fields) {
		return botAIPlan{Action: "answer", Reply: "La solicitud de cambio ya no está vigente. ¿Qué dato quieres actualizar?"}
	}
	p := botAIPlan{Action: "answer", Reply: "Gracias, actualicé tu ficha.", Detail: "Se actualizarían los datos confirmados.", change: change}
	if reg := memory.Registration; reg != nil && now.Before(reg.ExpiresAt) {
		p.card, p.sessionID = botAICard(cards, reg.EventID), reg.SessionID
		if _, ok := botAISelection(p.card, p.sessionID); !ok {
			return botAIUnavailable()
		}
		p.Action = "confirm"
	}
	return p
}

func botAIDataQuestion(desc string, missing []string) string {
	question := "Para inscribirte en " + desc + ", ¿me compartes tu " + botAIJoinFields(missing) + "?"
	if len(missing) > 1 {
		question += " Puedes enviar los datos en un solo mensaje."
	}
	return question
}

func botAIRequireData(p botAIPlan, profile botAIProfile) botAIPlan {
	if profile.Conflict {
		return botAIIntent(BotAIDecision{Action: "handoff"}, nil)
	}
	if len(profile.Changes) > 0 {
		p.registering = p.Action == "confirm"
		p.Action = "confirm_profile"
		p.Reply = botAIChangeQuestion(profile.Changes)
		p.Detail = "Se pediría autorización antes de cambiar datos existentes."
		p.Summary = "Pendiente de autorización para actualizar la ficha."
		return p
	}
	if p.Action != "confirm" && p.Action != "confirmed" {
		return p
	}
	desc, ok := botAISelection(p.card, p.sessionID)
	if !ok {
		return botAIUnavailable()
	}
	missing := botAIMissingFields(profile)
	if len(missing) > 0 {
		p.Action = "registering"
		p.Reply = botAIDataQuestion(desc, missing)
		if p.contact != (BotAIContactData{}) {
			p.Reply = "¡Gracias! " + p.Reply
		}
		p.Detail = "Inscripción en curso. Faltan " + botAIJoinFields(missing) + "."
		p.Summary = "Inició su inscripción y debe completar datos de su ficha."
	} else if p.Action == "confirm" {
		p.Reply = botAIQuestion(desc)
		p.Detail = "Se pediría confirmación para " + p.card.Name + ". Aún no hay inscripción."
		p.Summary = "Pendiente de confirmación final para inscribirse."
	}
	return p
}

// Run only after the provider's result, catalog and active conversation were
// checked. A proposal must still be backed by the original visible messages.
func (s *Server) applyBotAIProfile(ctx context.Context, in botAIInbound, memory botAIMemory, p botAIPlan) botAIPlan {
	if p.Action == "ignore" || p.Action == "handoff" || p.Action == "review" || p.Action == "declined" {
		return p
	}
	proposal := botAIProposal{Data: p.contact}
	source := in
	if p.change != nil {
		if len(memory.Sources) == 0 {
			return botAIReview("El equipo debe revisar el cambio de datos.")
		}
		source.MessageID = memory.Sources[len(memory.Sources)-1]
		var ok bool
		proposal, ok = botAIOpenChange(source, p.change)
		if !ok {
			return botAIReview("El equipo debe revisar el cambio de datos.")
		}
		p.change = nil
	}
	if proposal.Data != (BotAIContactData{}) {
		p.Summary = ""
		bodies, err := s.repos.Bot.AIRecentBodies(ctx, source)
		if err != nil {
			return botAIReview("El equipo debe revisar los datos.")
		}
		data := botAIVerifiedData(proposal.Data, bodies)
		if data.ThirdParty || (proposal.Revision != "" && data != proposal.Data) {
			return botAIIntent(BotAIDecision{Action: "handoff"}, nil)
		}
		proposal.Data = data
	}
	if proposal.Data == (BotAIContactData{}) && p.Action != "confirm" && p.Action != "confirmed" {
		return p
	}
	profile, err := s.updateBotAIProfile(ctx, in, proposal.Data, proposal.Revision)
	if err != nil || profile.Conflict || (proposal.Revision != "" && len(profile.Changes) > 0) {
		return botAIIntent(BotAIDecision{Action: "handoff"}, nil)
	}
	if len(profile.Changes) > 0 {
		p.change, err = botAISealChange(in, profile, proposal.Data)
		if err != nil || profile.Revision == "" {
			return botAIReview("El equipo debe revisar los datos.")
		}
	}
	return botAIRequireData(p, profile)
}

// The simulator has no CRM identity. It infers which fields were missing
// only from the exact prompt produced on its previous turn.
func botAIPreviewData(p botAIPlan, m botAIMemory, body string) botAIPlan {
	if p.Action == "confirmed" {
		return p
	}
	data := botAIVerifiedData(p.contact, []string{body})
	if data.ThirdParty {
		return botAIIntent(BotAIDecision{Action: "handoff"}, nil)
	}
	pr := m.PreviewProfile
	provided := botAICompleteness(data)
	pr.HasName = pr.HasName || provided.HasName
	pr.HasPhone = pr.HasPhone || provided.HasPhone
	pr.HasEmail = pr.HasEmail || provided.HasEmail
	pr.HasAge = pr.HasAge || provided.HasAge
	return botAIRequireData(p, pr)
}
