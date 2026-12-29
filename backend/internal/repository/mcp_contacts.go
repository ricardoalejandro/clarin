package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

type MCPContactError string

func (e MCPContactError) Error() string { return string(e) }

const (
	invalidContactInput   MCPContactError = "Revisa los campos de la solicitud y las referencias de origen."
	missingMCPContact     MCPContactError = "Contacto no disponible en la cuenta."
	conflictingContactKey MCPContactError = "La clave de operación ya se usó con datos distintos."
)

type MCPContactIdentity struct {
	Phone      string `json:"phone,omitempty"`
	Email      string `json:"email,omitempty"`
	Username   string `json:"whatsapp_username,omitempty"`
	Source     string `json:"source,omitempty"`
	ExternalID string `json:"external_id,omitempty"`
}

type MCPContactInput struct {
	MCPContactIdentity
	ContactID     uuid.UUID            `json:"contact_id"`
	Identities    []MCPContactIdentity `json:"identities"`
	Query         string               `json:"query"`
	Limit         int                  `json:"limit"`
	Offset        int                  `json:"offset"`
	UpdatedSince  *time.Time           `json:"updated_since"`
	IfUpdatedAt   *time.Time           `json:"if_updated_at"`
	SourceVersion string               `json:"source_version"`
	Key           string               `json:"idempotency_key"`
	DryRun        bool                 `json:"dry_run"`
	Name          string               `json:"name"`
	LastName      string               `json:"last_name"`
	CustomName    string               `json:"custom_name"`
	ShortName     string               `json:"short_name"`
	Company       string               `json:"company"`
	Address       string               `json:"address"`
	District      string               `json:"distrito"`
	Occupation    string               `json:"ocupacion"`
	DNI           string               `json:"dni"`
	BirthDate     string               `json:"birth_date"`
	Age           *int                 `json:"age"`
	TagIDs        []uuid.UUID          `json:"tag_ids"`
	AddTags       []uuid.UUID          `json:"add_tag_ids"`
	RemoveTags    []uuid.UUID          `json:"remove_tag_ids"`
	Color         string               `json:"color"`
	Notes         string               `json:"notes"`
	Author        string               `json:"author"`
	OccurredAt    *time.Time           `json:"occurred_at"`
	ContactLimit  int                  `json:"-"`
}

func (v *MCPContactIdentity) normalize() error {
	if v.Phone != "" {
		v.Phone = reviewPhone(v.Phone)
		if v.Phone == "" {
			return MCPContactError("Teléfono inválido. Incluye el código de país.")
		}
	}
	if v.Email != "" {
		v.Email = strings.ToLower(strings.TrimSpace(v.Email))
		addr, err := mail.ParseAddress(v.Email)
		if err != nil || addr.Address != v.Email {
			return MCPContactError("Correo electrónico inválido.")
		}
	}
	if v.Username != "" {
		h, err := domain.NormalizeWhatsAppUsername(v.Username)
		if err != nil {
			return MCPContactError("Usuario de WhatsApp inválido.")
		}
		v.Username = h
	}
	if v.ExternalID != "" && (v.Source == "" || strings.TrimSpace(v.ExternalID) != v.ExternalID || strings.IndexFunc(v.ExternalID, unicode.IsControl) >= 0) {
		return invalidContactInput
	}
	return nil
}
func (v MCPContactIdentity) hasKey() bool {
	return v.Phone != "" || v.Email != "" || v.Username != "" || v.ExternalID != ""
}

type MCPContactChange struct {
	Contact                  *domain.Contact
	Tags                     bool
	ContactID, ObservationID uuid.UUID
}

type contactResult = map[string]any

// MCPContacts never accepts the tenant or the acting user from tool arguments.
// Revalidate against the current grant before even returning an old receipt.
func (r *ContactProfileRepository) MCPContacts(ctx context.Context, a MCPChatActor, tool string, in MCPContactInput, digest string) (contactResult, *MCPContactChange, error) {
	var read bool
	switch tool {
	case "search_contacts", "lookup_contacts", "get_contact", "list_contact_tags", "list_contact_observations":
		read = true
	case "create_contact", "update_contact", "set_contact_tags", "create_contact_tag", "add_contact_observation":
		if in.Key == "" || digest == "" {
			return nil, nil, invalidContactInput
		}
	default:
		return nil, nil, ErrMCPContactAccess
	}
	options := pgx.TxOptions{}
	if read {
		options.AccessMode = pgx.ReadOnly
		options.IsoLevel = pgx.RepeatableRead
	}
	tx, err := r.db.BeginTx(ctx, options)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	require := func(name string) error {
		return RequireMCPContactTool(ctx, tx, a.Account, a.User, a.Client, a.Session, name)
	}
	if err = require(tool); err != nil {
		return nil, nil, err
	}
	if len(in.TagIDs) > 0 {
		if len(in.TagIDs) != len(dedupeContactProfileUUIDs(in.TagIDs)) {
			return nil, nil, invalidContactInput
		}
		if err = require("set_contact_tags"); err != nil {
			return nil, nil, err
		}
	}
	if err = in.normalize(); err != nil {
		return nil, nil, err
	}
	if in.Source != "" && in.ExternalID == "" && tool != "list_contact_observations" || in.SourceVersion != "" && in.ExternalID == "" {
		return nil, nil, invalidContactInput
	}
	if read {
		if in.Limit == 0 {
			in.Limit = 25
		}
		if in.Limit < 1 || in.Limit > 50 || in.Offset < 0 {
			return nil, nil, invalidContactInput
		}
		result, e := r.readMCPContacts(ctx, tx, a.Account, tool, in)
		return result, nil, e
	}
	// Same lock order as the manual editor and the reviewed contact merge.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, a.Account); err != nil {
		return nil, nil, err
	}
	key := sha256.Sum256([]byte(in.Key))
	ids := []any{a.Account, a.User, a.Client, tool, hex.EncodeToString(key[:])}
	var previous string
	var saved contactResult
	err = tx.QueryRow(ctx, `SELECT request_hash,result FROM mcp_contact_operations
    WHERE account_id=$1 AND user_id=$2 AND client_id=$3 AND tool=$4 AND key_hash=$5`, ids...).Scan(&previous, &saved)
	if err == nil {
		if previous != digest {
			return nil, nil, conflictingContactKey
		}
		saved["replayed"] = true
		saved["dry_run"] = in.DryRun
		return saved, nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	var result contactResult
	var change MCPContactChange
	switch tool {
	case "create_contact_tag":
		result, err = createMCPTag(ctx, tx, a.Account, in, &change)
	case "add_contact_observation":
		result, err = addMCPObservation(ctx, tx, a, in, &change)
	default:
		result, err = r.writeMCPProfile(ctx, tx, a.Account, tool, in, &change)
	}
	if err != nil {
		return nil, nil, err
	}
	result["dry_run"] = in.DryRun
	if in.DryRun || result["status"] == "needs_review" {
		return result, nil, nil
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mcp_contact_operations(account_id,user_id,client_id,tool,key_hash,request_hash,result)
 VALUES ($1,$2,$3,$4,$5,$6,$7)`, append(ids, digest, result)...); err != nil {
		return nil, nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	if change == (MCPContactChange{}) {
		return result, nil, nil
	}
	return result, &change, nil
}
