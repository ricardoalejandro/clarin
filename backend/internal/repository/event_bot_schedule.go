package repository

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

var (
	ErrEventBotUnavailable = errors.New("El evento no está disponible para este bot.")
	ErrEventBotFull        = errors.New("Ya no hay cupo para esa fecha.")
	ErrEventBotSession     = errors.New("Selecciona una fecha válida antes de confirmar.")
	ErrEventBotRules       = errors.New("Esta inscripción necesita revisión del equipo.")
	ErrEventBotConflict    = errors.New("La información cambió. Recarga la ficha y revisa tus cambios.")
)

// EventBotInputError contains safe, fixed copy for the configuration editor.
type EventBotInputError string

func (e EventBotInputError) Error() string { return string(e) }

func validEventBotState(state string) bool {
	switch state {
	case "interested", "evaluating", "registering", "confirmed", "declined":
		return true
	}
	return false
}

// Only distribute a public link. Clarin never downloads or proxies this URL.
func eventBotImageURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(raw, "?#\\ \r\n\t") ||
		(u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if !strings.Contains(host, ".") || net.ParseIP(host) != nil || len(host) > 253 {
		return false
	}
	parts := strings.Split(host, ".")
	switch parts[len(parts)-1] {
	case "internal", "localhost", "local", "lan", "home", "invalid", "onion":
		return false
	}
	for i, part := range parts {
		if len(part) < 1 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		hasLetter := false
		for _, char := range part {
			if char >= 'a' && char <= 'z' {
				hasLetter = true
				continue
			}
			if char != '-' && (char < '0' || char > '9') {
				return false
			}
		}
		if i == len(parts)-1 && (!hasLetter || strings.HasPrefix(part, "0x")) {
			return false
		}
	}
	return true
}

func normalizeEventBotProfile(p *domain.EventBotProfile) error {
	for _, field := range []struct {
		v   *string
		max int
	}{
		{&p.Description, 8000}, {&p.Location, 500}, {&p.Price, 250}, {&p.Requirements, 2000},
		{&p.FAQ, 4000}, {&p.ImageURL, 2000}, {&p.Timezone, 100},
	} {
		*field.v = strings.TrimSpace(*field.v)
		if strings.ContainsRune(*field.v, 0) || utf8.RuneCountInString(*field.v) > field.max {
			return EventBotInputError(fmt.Sprintf("Revisa el texto de la ficha. Un campo contiene caracteres inválidos o supera el límite de %d caracteres.", field.max))
		}
	}
	if p.Enabled && p.Description == "" {
		return EventBotInputError("Incluye una descripción pública antes de habilitar la ficha.")
	}
	if p.ImageURL != "" && !eventBotImageURL(p.ImageURL) {
		return EventBotInputError("Usa una URL HTTPS pública de imagen, sin credenciales, parámetros ni fragmentos.")
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil || p.Timezone == "" || p.Timezone == "Local" {
		return EventBotInputError("Selecciona una zona horaria válida.")
	}
	if p.StageMap == nil {
		p.StageMap = map[string]uuid.UUID{}
	}
	for state, id := range p.StageMap {
		if !validEventBotState(state) || id == uuid.Nil {
			return EventBotInputError("Revisa las etapas vinculadas al bot.")
		}
	}
	if p.Sessions == nil {
		p.Sessions = []domain.EventBotSession{}
	}
	n := len(p.Sessions)
	switch p.ScheduleMode {
	case "legacy":
		if n != 0 {
			return EventBotInputError("La agenda de Datos no admite fechas adicionales.")
		}
	case "single", "range":
		if n != 1 {
			return EventBotInputError("Indica una sola fecha o intervalo.")
		}
	case "choice", "series":
		if n < 2 || n > 100 {
			return EventBotInputError("La agenda múltiple admite de 2 a 100 fechas.")
		}
	default:
		return EventBotInputError("Selecciona un tipo de agenda válido.")
	}
	slices.SortFunc(p.Sessions, func(a, b domain.EventBotSession) int { return a.StartsAt.Compare(b.StartsAt) })
	seen := make(map[uuid.UUID]bool, n)
	for i := range p.Sessions {
		s := &p.Sessions[i]
		s.Label = strings.TrimSpace(s.Label)
		s.Available = false
		if s.ID == uuid.Nil {
			s.ID = uuid.New()
		}
		if seen[s.ID] || (i > 0 && s.StartsAt.Equal(p.Sessions[i-1].StartsAt)) {
			return EventBotInputError("La agenda contiene fechas duplicadas.")
		}
		seen[s.ID] = true
		if s.StartsAt.IsZero() || s.StartsAt.Year() < 1 || s.StartsAt.Year() > 9999 || (s.EndsAt != nil && (!s.EndsAt.After(s.StartsAt) || s.EndsAt.Year() > 9999)) ||
			(p.ScheduleMode == "range" && s.EndsAt == nil) {
			return EventBotInputError("Cada fecha necesita inicio. El fin debe ser posterior y es obligatorio en un intervalo.")
		}
		if p.ScheduleMode == "single" && s.EndsAt != nil && s.StartsAt.In(loc).Format(time.DateOnly) != s.EndsAt.In(loc).Format(time.DateOnly) {
			return EventBotInputError("Para incluir más de un día usa un intervalo.")
		}
		if p.ScheduleMode == "series" && i > 0 && p.Sessions[i-1].EndsAt != nil && p.Sessions[i-1].EndsAt.After(s.StartsAt) {
			return EventBotInputError("Las sesiones de una serie no pueden superponerse.")
		}
		if strings.ContainsRune(s.Label, 0) || utf8.RuneCountInString(s.Label) > 100 || s.Capacity < 0 || s.Capacity > 1000000 {
			return EventBotInputError("Usa etiquetas de hasta 100 caracteres y cupos entre 0 y 1 000 000.")
		}
		s.StartsAt = s.StartsAt.UTC()
		if s.EndsAt != nil {
			end := s.EndsAt.UTC()
			s.EndsAt = &end
		}
	}
	return nil
}

// Occupancy is keyed by session. An existing manual confirmation without a
// selected date counts conservatively against every candidate time slot.
type eventBotSeats map[string]int

func (seats eventBotSeats) used(id uuid.UUID) int { return seats[id.String()] + seats["all"] }

func checkEventBotReservations(before, after domain.EventBotProfile, seats eventBotSeats) error {
	if len(seats) == 0 {
		return nil
	}
	const locked = EventBotInputError("Hay inscripciones confirmadas. Conserva las fechas reservadas y sus cupos, o cierra las inscripciones.")
	if before.Revision != 0 && (before.ScheduleMode != after.ScheduleMode || before.Timezone != after.Timezone ||
		before.ScheduleMode == "series" && len(before.Sessions) != len(after.Sessions)) {
		return locked
	}
	sessions := map[uuid.UUID]domain.EventBotSession{}
	for _, s := range after.Sessions {
		if after.Enabled && after.RegistrationOpen && s.Capacity > 0 && seats.used(s.ID) > s.Capacity {
			return locked
		}
		sessions[s.ID] = s
	}
	for _, old := range before.Sessions {
		if seats.used(old.ID) == 0 {
			continue
		}
		s, ok := sessions[old.ID]
		if !ok || !s.StartsAt.Equal(old.StartsAt) || (s.EndsAt == nil) != (old.EndsAt == nil) ||
			(old.EndsAt != nil && !s.EndsAt.Equal(*old.EndsAt)) {
			return locked
		}
	}
	return nil
}

func publicEventBotCard(eventID uuid.UUID, name string, p domain.EventBotProfile, start, end *time.Time, grant bool, seats eventBotSeats, now time.Time) (domain.EventBotCard, bool) {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil || !p.Enabled || strings.TrimSpace(p.Description) == "" {
		return domain.EventBotCard{}, false
	}
	sessions := p.Sessions
	if p.ScheduleMode == "legacy" {
		sessions = nil
		if start != nil {
			if end != nil && !end.After(*start) {
				end = nil
			}
			identity := start.UTC().Format(time.RFC3339Nano)
			if end != nil {
				identity += "/" + end.UTC().Format(time.RFC3339Nano)
			}
			sessions = []domain.EventBotSession{{ID: uuid.NewSHA1(eventID, []byte(identity)), StartsAt: *start, EndsAt: end}}
		} else if end != nil && !end.After(now) {
			return domain.EventBotCard{}, false
		}
	}
	card := domain.EventBotCard{EventID: eventID, Revision: p.Revision, Name: name, Description: p.Description, ImageURL: p.ImageURL,
		Location: p.Location, Price: p.Price, Requirements: p.Requirements, FAQ: p.FAQ, Timezone: p.Timezone, ScheduleMode: p.ScheduleMode,
		Sessions: make([]domain.EventBotSession, 0, len(sessions))}
	// A series is a single commitment. It cannot become a partial course after
	// one date fills or begins. Ongoing events remain visible for information.
	hasLiveDate, allAvailable := false, true
	for _, s := range sessions {
		s.StartsAt = s.StartsAt.In(loc)
		live := s.StartsAt.After(now)
		if s.EndsAt != nil {
			t := s.EndsAt.In(loc)
			s.EndsAt = &t
			live = t.After(now)
		}
		hasLiveDate = hasLiveDate || live
		if !live && p.ScheduleMode == "choice" {
			continue
		}
		s.Available = grant && p.RegistrationOpen && s.StartsAt.After(now) && (s.Capacity == 0 || seats.used(s.ID) < s.Capacity)
		allAvailable = allAvailable && s.Available
		card.CanRegister = card.CanRegister || s.Available
		card.Sessions = append(card.Sessions, s)
	}
	if len(sessions) > 0 && !hasLiveDate {
		return domain.EventBotCard{}, false
	}
	if p.ScheduleMode == "series" && !allAvailable {
		card.CanRegister = false
		for i := range card.Sessions {
			card.Sessions[i].Available = false
		}
	}
	return card, true
}

func eventBotSelection(card domain.EventBotCard, selected *uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	if len(card.Sessions) == 0 || (card.ScheduleMode == "choice" && selected == nil) {
		return nil, ErrEventBotSession
	}
	found := selected == nil
	for _, s := range card.Sessions {
		if selected != nil && *selected == s.ID {
			found = true
		}
		if card.ScheduleMode == "choice" && *selected != s.ID {
			continue
		}
		if card.ScheduleMode != "legacy" {
			ids = append(ids, s.ID)
		}
		if !s.Available {
			return nil, ErrEventBotFull
		}
	}
	if !found {
		return nil, ErrEventBotSession
	}
	return ids, nil
}
