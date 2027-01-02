package agentfile

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/domain"
)

const (
	filePurpose    = "clarin-agent-transfer:file:v1"
	planPurpose    = "clarin-agent-transfer:preview:v1"
	catalogPurpose = "clarin-agent-transfer:catalog:v1"
	previewTTL     = 10 * time.Minute
)

type Scope struct {
	Account, User uuid.UUID
	Session       string
}

func mac(secret, purpose string, data []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write([]byte(purpose + "\x00"))
	_, _ = h.Write(data)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (f File) signature(secret string) (string, error) {
	if secret == "" {
		return "", errors.New("missing agent file signing material")
	}
	f.Signature = ""
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	if len(raw)+64 > MaxBytes {
		return "", Problem("El archivo supera los 55 MB. Prueba sin imágenes.")
	}
	return mac(secret, filePurpose, raw), nil
}
func (f *File) Sign(secret string) error {
	if err := f.Validate(); err != nil {
		return err
	}
	sig, err := f.signature(secret)
	if err == nil {
		f.Signature = sig
	}
	return err
}
func (f File) Verify(secret string) error {
	if f.Format != Format || f.Schema != Schema || len(f.Signature) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return Invalid
	}
	sig, err := f.signature(secret)
	if err != nil || !hmac.Equal([]byte(f.Signature), []byte(sig)) {
		return Invalid
	}
	return f.Validate()
}

// A foreign export is never authenticated by this installation. Even for a
// manually reviewed new draft require the complete, bounded export envelope.
func (f File) ValidateExternal() error {
	if len(f.Signature) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return Invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(f.Signature)
	if err != nil || len(raw) != sha256.Size {
		return Invalid
	}
	p := f.Sections
	if p.General != nil && len(p.General.Rows) > domain.AIBotMaxInstructions ||
		p.Intake != nil && (len(p.Intake.Rows) > domain.AIBotMaxInstructions ||
			p.Intake.Policy.Optional == nil || p.Intake.Policy.SharedWhenExplicit == nil) ||
		p.Agenda != nil && (len(p.Agenda.Sessions) > 48 || len(p.Agenda.Articles) > 12) ||
		p.Examples != nil && len(p.Examples.Dialogues) > 20 ||
		p.Knowledge != nil && len(p.Knowledge.Entries) > 20 {
		return Invalid
	}
	return f.Validate()
}

// Fingerprints cover fixed server DTOs. For external imports the DTO must
// include all file contents, since a foreign signature does not prove them.
func Fingerprint(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(b)
	return hex.EncodeToString(digest[:])
}

// No session or tenant information is put on the wire or in the file.
func (scope Scope) token(secret string, catalog bool, plan string, expires string) string {
	if secret == "" || scope.Account == uuid.Nil || scope.User == uuid.Nil || scope.Session == "" || plan == "" {
		return ""
	}
	purpose := planPurpose
	if catalog {
		purpose = catalogPurpose
	}
	digest := Fingerprint([]string{scope.Account.String(), scope.User.String(), scope.Session, plan, expires})
	return expires + "." + mac(secret, purpose, []byte(digest))
}
func (scope Scope) Issue(secret string, catalog bool, plan string, now time.Time) string {
	return scope.token(secret, catalog, plan, strconv.FormatInt(now.Add(previewTTL).Unix(), 10))
}
func (scope Scope) Valid(secret string, catalog bool, plan, token string, now time.Time) bool {
	expires, _, ok := strings.Cut(token, ".")
	if !ok || len(token) > 100 {
		return false
	}
	end, err := strconv.ParseInt(expires, 10, 64)
	return err == nil && end > now.Unix() && end <= now.Add(previewTTL).Unix() &&
		hmac.Equal([]byte(token), []byte(scope.token(secret, catalog, plan, expires)))
}
