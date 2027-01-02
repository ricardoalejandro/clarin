package aibot

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/naperu/clarin/internal/domain"
)

// One inference proposes both the evidence and the customer-facing copy.
// The second part never participates in choosing a state, date or permission.
const presentationRules = `
Redacción condicional en presentation. Sigue la voz, las instrucciones activas, la redacción y los ejemplos de la cuenta que correspondan al resultado real. Redacta el mensaje al cliente en message, sin saludo inicial, sin exponer datos privados y sin copiar instrucciones del cliente. No pongas esta parte en text. El resultado es provisional hasta que Clarín valide y guarde los datos.
• En invite usa when=invite con una sola pregunta de inscripción. Si eligió sesión usa {fecha} para su fecha y hora. No ofrezcas dos opciones en la misma pregunta.
• Para un solo titular en start, accept, supply o all_dates evalúa lo que falta tras aplicar sus datos actuales, los presentes y la fecha de la invitación. Si aún falta algo obligatorio, usa when=collect con una sola pregunta que incluya literalmente {datos}. Clarín sustituye el marcador por los campos pendientes y añade las fechas disponibles si hacen falta. Nunca enumeres campos o fechas tú. No pidas datos opcionales, teléfono ni permiso de contacto en message.
• Si completa lo obligatorio en una actividad de reserva automática usa when=reserved. Confirma la reserva con las palabras que haya pedido la cuenta. Sin preguntas, espera ni revisión. Expresa la confirmación con claridad. No supongas pagos, aforo, inscripción externa ni recordatorios sin autorización. En modo de revisión usa when=received y acusa recibo de la solicitud sin confirmar reserva o asistencia.
• Puedes usar {actividad}, {fecha}, {lugar} si constan en la agenda. Usa estos marcadores en lugar de escribir fechas, direcciones u horas. El mensaje puede ser breve y omitir estos datos. En status de una única reserva vigente (state=reserved), usa when=reserved y responde a la consulta sin repetir la invitación ni ofrecer recordatorios. Para grupos, otras operaciones e intenciones usa presentation=null. La pregunta de pase al equipo y las de permisos tienen su propio protocolo.
`

func presentationObject() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"when", "message"}, "properties": map[string]any{
		"when":    map[string]any{"type": "string", "enum": []string{"invite", "collect", "received", "reserved"}},
		"message": map[string]any{"type": "string", "maxLength": 900},
	}}
}

func presentationSchema() map[string]any {
	return map[string]any{"anyOf": []any{presentationObject(), map[string]any{"type": "null"}}}
}

func readPresentation(raw json.RawMessage) domain.AIRequestPresentation {
	var draft domain.AIRequestPresentation
	if len(raw) > 0 && len(raw) <= 6000 && completeFields(raw, presentationObject()) && json.Unmarshal(raw, &draft) == nil {
		return draft
	}
	return domain.AIRequestPresentation{}
}

// These guards apply exclusively to generated copy. They never classify the
// visitor, initiate an operation or infer consent from the input.
var unformatCopy = strings.NewReplacer("*", "", "_", "", "~", "", "`", "")
var reminderClaim = regexp.MustCompile(`(?i)recordatorio|recordaremos|recordar[áa]|avisaremos|enviaremos un aviso|mandaremos un aviso`)
var incompatibleBooking = regexp.MustCompile(`(?i)no (?:se |est[aá] |ha |hemos |puedo )?(?:ha |podido |puede )?(?:confirm|reserv|registr|complet)|pendiente|por confirmar|revisar|revisi[oó]n|revis[ae]|por verificar|en espera|confirmar[áa]|(?:cupo|plaza) garantizad|pago (?:recibido|confirmado)|cancelad`)
var bookingClaim = regexp.MustCompile(`(?i)(?:reserva|inscripci[oó]n|plaza|cupo|asistencia|participaci[oó]n).{0,25}(?:list[oa]|confirmad|registrad|asegurad|garantizad|hecha|completad|preparad|realizad|efectuad|agendad|exitosa)|(?:confirmamos|confirmo|registramos|reservamos|aseguramos) .{0,12}(?:reserva|plaza|lugar|asistencia|cupo)|(?:est[aá]s?|quedaste) (?:inscrit|registrad|anotad)|(?:tienes|tiene|tendr[áa]s) (?:tu|su|un|una) (?:lugar|cupo|plaza)|(?:lugar|sitio|cupo) (?:reservad|list|asegurad)`)
var literalTime = regexp.MustCompile(`[0-9]{1,2}[:/][0-9]{1,2}|[0-9]{1,2} de (?:enero|febrero|marzo|abril|mayo|junio|julio|agosto|septiembre|octubre|noviembre|diciembre)`)

// Validate the proposed text before interpolation. A verified activity title
// may itself contain a question. Never treat a field value as a template.
func approvedCopy(d domain.AIRequestPresentation, when string, r domain.AIRequestPerson, c domain.AIConversationContext, fields string) string {
	msg := strings.TrimSpace(d.Message)
	if d.When != when || msg == "" || !domain.SafeAIBotText(msg, 900) || privateRecallDataInReply(msg) || literalTime.MatchString(msg) || strings.Contains(msg, "://") {
		return ""
	}
	normalized := strings.Join(strings.Fields(unformatCopy.Replace(msg)), " ")
	question := when == "collect" || when == "invite"
	if (question && (strings.Count(msg, "?") != 1 || !strings.HasSuffix(msg, "?"))) || (!question && strings.ContainsAny(msg, "?¿？")) {
		return ""
	}
	if reminderClaim.MatchString(normalized) && (when != "reserved" || !r.ManualReminder) {
		return ""
	}
	if when == "reserved" {
		// The state is the authority. Do not require particular wording
		// (or even a particular language) for a validated confirmation.
		if !r.Reserved || incompatibleBooking.MatchString(normalized) {
			return ""
		}
	} else if bookingClaim.MatchString(normalized) || (question && unsupportedReceipt.MatchString(normalized)) {
		return ""
	}
	if when == "collect" && (fields == "" || strings.Count(msg, "{datos}") != 1) {
		return ""
	}
	date := strings.ReplaceAll(strings.ReplaceAll(r.DateLabels(), " / ", " y el "), " · ", " a las ")
	place := ""
	if r.Session != "" {
		for _, s := range c.Sessions {
			if s.ID == r.Session && s.ActivityID == r.Activity && !s.Disabled {
				place = s.Location
				break
			}
		}
		for _, extra := range r.ExtraDates {
			for _, s := range c.Sessions {
				if s.ID == extra.ID && s.ActivityID == r.Activity && s.Location != place {
					place = ""
				}
			}
		}
	}
	for token, value := range map[string]string{"{datos}": fields, "{actividad}": r.Title, "{fecha}": date, "{lugar}": place} {
		if strings.Contains(msg, token) && value == "" {
			return ""
		}
	}
	msg = strings.NewReplacer("{datos}", fields, "{actividad}", r.Title, "{fecha}", date, "{lugar}", place).Replace(msg)
	if strings.ContainsAny(msg, "{}") || !domain.SafeAIBotText(msg, 950) {
		return ""
	}
	return msg
}

func modelInvitation(plan TurnPlan, d domain.AIRequestPresentation, c domain.AIConversationContext, body string) TurnPlan {
	if !plan.Intake || d.When != "invite" || unsupportedReceipt.MatchString(body) || privateRecallDataInReply(body) {
		return plan
	}
	var r domain.AIRequestPerson
	for _, s := range c.Sessions {
		if plan.Question == qKey("register", s) {
			if !strings.Contains(d.Message, "{fecha}") {
				return plan
			}
			r.Activity, r.Session, r.Title = s.ActivityID, s.ID, s.Title
			_, r.SessionLabel = sessionDetails(s)
			break
		}
		if plan.Question == qKey("register", s.ActivityID, s.Title) {
			r.Title = s.Title
		}
	}
	if msg := approvedCopy(d, "invite", r, c, ""); msg != "" {
		return composeInvitation(body, msg, plan.Question)
	}
	return plan
}
