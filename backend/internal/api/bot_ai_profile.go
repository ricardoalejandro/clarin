package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/repository"
)

// The planner needs completeness and labels, never a copy of the CRM record.
type botAIProfile struct {
	HasName, HasPhone, HasEmail, HasAge bool
	Changes                             []string
	Revision                            string
	Conflict                            bool
}

func botAIEmailOK(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && len(email) <= 254 && strings.Contains(strings.SplitN(email, "@", 2)[1], ".")
}

func botAINameOK(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return false
	}
	for _, c := range name {
		if !unicode.IsLetter(c) && !unicode.IsMark(c) && !strings.ContainsRune(" -'’.", c) {
			return false
		}
	}
	return strings.IndexFunc(name, unicode.IsLetter) >= 0
}

func botAICompleteness(d BotAIContactData) botAIProfile {
	return botAIProfile{
		HasName:  botAINameOK(d.Name) && (botAINameOK(d.LastName) || len(strings.Fields(d.Name)) >= 2),
		HasPhone: validWhatsAppPhone(d.Phone), HasEmail: botAIEmailOK(d.Email), HasAge: d.Age > 0 && d.Age <= 120,
	}
}

func botAIProfilePatch(old, d BotAIContactData, confirmed string) (repository.ContactProfilePatch, botAIProfile, []string) {
	var p repository.ContactProfilePatch
	state := botAICompleteness(old)
	var changed []string
	if d.ThirdParty {
		state.Conflict = true
		return p, state, nil
	}
	d.Name = strings.Join(strings.Fields(d.Name), " ")
	d.LastName = strings.Join(strings.Fields(d.LastName), " ")
	d.Address = strings.TrimSpace(d.Address)
	d.Phone = normalizeWhatsAppPhone(d.Phone)
	d.Email = strings.ToLower(strings.TrimSpace(d.Email))
	d.DNI = strings.TrimSpace(d.DNI)
	payload, _ := json.Marshal([]BotAIContactData{old, d})
	state.Revision = fmt.Sprintf("%x", sha256.Sum256(payload))
	if confirmed != "" && state.Revision != confirmed {
		state.Conflict = true
		return p, state, nil
	}
	apply := func(label string, exists bool) bool {
		if exists && confirmed == "" {
			state.Changes = append(state.Changes, label)
		}
		changed = append(changed, label)
		return true
	}
	if botAINameOK(d.Name) && !strings.EqualFold(d.Name, old.Name) {
		p.NameSet = apply("nombre", old.Name != "")
		p.Name = &d.Name
		old.Name = d.Name
	}
	if botAINameOK(d.LastName) && !strings.EqualFold(d.LastName, old.LastName) {
		p.LastNameSet = apply("apellidos", old.LastName != "")
		p.LastName = &d.LastName
		old.LastName = d.LastName
	}
	if d.Phone != "" && validWhatsAppPhone(d.Phone) && d.Phone != normalizeWhatsAppPhone(old.Phone) {
		p.PhoneSet = apply("celular", old.Phone != "")
		p.Phone = &d.Phone
		old.Phone = d.Phone
	}
	if botAIEmailOK(d.Email) && !strings.EqualFold(d.Email, old.Email) {
		p.EmailSet = apply("correo electrónico", old.Email != "")
		p.Email = &d.Email
		old.Email = d.Email
	}
	if d.Age > 0 && d.Age <= 120 && old.Age != d.Age {
		p.AgeSet = apply("edad", old.Age != 0)
		p.Age = &d.Age
		old.Age = d.Age
	}
	if len(d.DNI) == 8 && strings.Trim(d.DNI, "0123456789") == "" && d.DNI != old.DNI {
		p.DNISet = apply("DNI", old.DNI != "")
		p.DNI = &d.DNI
	}
	if d.Address != "" && utf8.RuneCountInString(d.Address) <= 300 && strings.IndexFunc(d.Address, unicode.IsControl) < 0 && !strings.EqualFold(d.Address, old.Address) {
		p.AddressSet = apply("dirección", old.Address != "")
		p.Address = &d.Address
	}
	if len(state.Changes) > 0 {
		return repository.ContactProfilePatch{}, state, nil
	}
	return p, botAICompleteness(old), changed
}

func (s *Server) updateBotAIProfile(ctx context.Context, in botAIInbound, data BotAIContactData, confirmedRevision string) (botAIProfile, error) {
	conflict := botAIProfile{Conflict: true}
	if data.ThirdParty || in.Human {
		return conflict, nil
	}
	tx, err := s.repos.DB().Begin(ctx)
	if err != nil {
		return conflict, err
	}
	defer tx.Rollback(ctx)
	if data != (BotAIContactData{}) {
		// Acquire the same identity lock as the manual contact editor, before row locks.
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1::text))", in.AccountID.String()); err != nil {
			return conflict, err
		}
	}
	var old BotAIContactData
	var hasBirthday bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(TRIM(ct.custom_name),''),TRIM(ct.name),''),
		COALESCE(ct.last_name,''),COALESCE(ct.phone,''),COALESCE(ct.email,''),
		COALESCE(EXTRACT(YEAR FROM age(ct.birth_date))::int,ct.age,0),COALESCE(ct.address,''),COALESCE(ct.dni,''),ct.birth_date IS NOT NULL
	FROM contacts ct
	JOIN chats c ON c.account_id=ct.account_id AND c.contact_id=ct.id
	JOIN bot_ai_sessions s ON s.account_id=c.account_id AND s.contact_id=ct.id AND s.chat_id=c.id AND s.device_id=c.device_id
	JOIN bot_ai_configs b ON b.account_id=s.account_id AND b.id=s.bot_id AND b.updated_at=s.config_at
	JOIN bot_ai_lines l ON l.account_id=b.account_id AND l.bot_id=b.id AND l.device_id=c.device_id
	JOIN messages m ON m.account_id=s.account_id AND m.id=s.last_message_id AND m.chat_id=c.id AND m.device_id=c.device_id
	WHERE ct.account_id=$1 AND ct.id=$2 AND c.id=$3 AND c.device_id=$4 AND b.id=$5 AND m.id=$6
	 AND NOT ct.is_group AND NOT ct.do_not_contact AND NOT s.paused AND b.enabled AND NOT m.is_from_me
	 AND NOT COALESCE(m.is_edited,false)
	 AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
	FOR UPDATE OF ct,s FOR SHARE OF c,m,b`, in.AccountID, in.ContactID, in.ChatID, in.DeviceID, in.BotID, in.MessageID).Scan(
		&old.Name, &old.LastName, &old.Phone, &old.Email, &old.Age, &old.Address, &old.DNI, &hasBirthday)
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict, nil
	}
	if err != nil {
		return conflict, err
	}
	if hasBirthday && data.Age > 0 && data.Age != old.Age {
		return conflict, nil
	}
	patch, state, fields := botAIProfilePatch(old, data, confirmedRevision)
	if len(fields) == 0 {
		return state, nil
	}
	if patch.EmailSet || patch.DNISet {
		var used bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM contacts WHERE account_id=$1 AND id<>$2
		 AND (lower(TRIM(email))=$3 OR TRIM(dni)=$4))`, in.AccountID, in.ContactID, patch.Email, patch.DNI).Scan(&used)
		if err != nil || used {
			return conflict, err
		}
	}
	// Never change the WhatsApp JID or merge identities based on a message.
	if patch.NameSet {
		patch.CustomNameSet = true
		patch.CustomName = patch.Name
	}
	contact, err := s.repos.ContactProfile.UpdateTx(ctx, tx, in.AccountID, in.ContactID, patch)
	if errors.Is(err, repository.ErrContactIdentityConflict) {
		return conflict, nil
	}
	if err != nil {
		return conflict, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO bot_ai_profile_updates(account_id,contact_id,bot_id,message_id,fields,confirmed)
	 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, in.AccountID, in.ContactID, in.BotID, in.MessageID, fields, confirmedRevision != "")
	if err != nil || tag.RowsAffected() != 1 {
		return conflict, err
	}
	if err = tx.Commit(ctx); err != nil {
		return conflict, err
	}
	s.afterCanonicalContactProfileChange(in.AccountID, contact)
	return state, nil
}
