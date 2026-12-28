package repository

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// IdentifyRelatedContactIDs is a read-only hint, never an address resolver.
// The caller requires Chats and applies the same filters as for direct hits.
// Do not guess between multiple current destinations or multiple owners.
func (r *ContactRepository) IdentifyRelatedContactIDs(ctx context.Context, tx pgx.Tx, account uuid.UUID, phone string) ([]uuid.UUID, error) {
	n := reviewPhone(phone)
	if len(n) < 8 || n != phone {
		return nil, nil
	}
	pn := n + "@s.whatsapp.net"
	rows, err := tx.Query(ctx, `WITH strong AS MATERIALIZED (
  SELECT DISTINCT a.lid_jid
  FROM whatsapp_peer_identity_aliases a
  JOIN whatsapp_transport_pairs t ON t.account_id=a.account_id AND t.device_id=a.device_id
   AND t.session_generation=a.session_generation AND t.pn_jid=a.pn_jid AND t.lid_jid=a.lid_jid
  JOIN devices d ON d.id=a.device_id AND d.account_id=a.account_id AND d.delete_operation_id IS NULL
   AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
  JOIN whatsapp_identity_scopes s ON s.account_id=a.account_id AND s.device_id=a.device_id
   AND s.session_generation=a.session_generation AND s.session_generation>0 AND s.session_fingerprint<>''
  JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id
   AND e.session_fingerprint=s.session_fingerprint AND e.ended_at IS NULL
  WHERE a.account_id=$1 AND a.pn_jid=$2 AND a.source_priority>=80 AND a.observed_at IS NOT NULL
  LIMIT 2
 ), pair AS (SELECT lid_jid FROM strong WHERE (SELECT count(*) FROM strong)=1),
 matches AS (
  SELECT id, false AS private FROM contacts WHERE account_id=$1 AND clarin_peer_lookup_phone(phone)=$3
  UNION SELECT contact_id,false FROM contact_phones ph JOIN contacts c ON c.id=ph.contact_id AND c.account_id=$1
   WHERE clarin_peer_lookup_phone(ph.phone)=$3
  UNION SELECT c.id,lower(btrim(c.jid))<>$2 FROM contacts c JOIN pair p ON lower(btrim(c.jid)) IN ($2,p.lid_jid) WHERE c.account_id=$1
  UNION SELECT ch.contact_id,ch.jid<>$2 FROM chats ch JOIN pair p ON ch.jid IN ($2,p.lid_jid)
    WHERE ch.account_id=$1 AND ch.canonical_chat_id IS NULL
 )
 SELECT m.id,m.private,p.lid_jid FROM matches m JOIN contacts c ON c.id=m.id AND c.account_id=$1 CROSS JOIN pair p
 WHERE NOT c.is_group AND c.jid NOT LIKE '%@g.us' AND c.jid NOT LIKE '%@broadcast' AND c.jid NOT LIKE '%@newsletter'
 LIMIT 3`, account, pn, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var a, b uuid.UUID
	var lid string
	for rows.Next() {
		var id uuid.UUID
		var private bool
		if err = rows.Scan(&id, &private, &lid); err != nil {
			return nil, err
		}
		if private {
			if b != uuid.Nil {
				return nil, nil
			}
			b = id
		} else {
			if a != uuid.Nil {
				return nil, nil
			}
			a = id
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if a == uuid.Nil || b == uuid.Nil || a == b || !strings.HasSuffix(lid, "@lid") {
		return nil, nil
	}
	// Recheck both directions, including all conflicting counterparts outside
	// the selected pair. Reuse the same dismissal rules as the review.
	e, err := loadReviewEvidence(ctx, tx, account, []uuid.UUID{a, b})
	if err != nil {
		return nil, err
	}
	signal := e.Pairs[pairOf(a, b)]
	if signal == nil || signal.Blocked || signal.Dismissed || !signal.Verified || !slices.Contains(signal.Keys, "wa:"+pn+lid) {
		return nil, nil
	}
	return []uuid.UUID{b}, nil
}

type ReviewIdentityEvidence struct {
	ContactIDs    []uuid.UUID `json:"contact_ids"`
	Kind          string      `json:"kind"`
	Confidence    string      `json:"confidence"`
	Reason        string      `json:"reason"`
	VerifiedLines []string    `json:"verified_lines,omitempty"`
}

// Only materialize pairs for which there is evidence. Missing pairs are not
// transitive. A large manual selection must not create a quadratic response.
func (e *reviewEvidence) describe(chats bool) []ReviewIdentityEvidence {
	out := make([]ReviewIdentityEvidence, 0, len(e.Pairs))
	for pair, s := range e.Pairs {
		if !chats && !e.contactMatch(pair, s) || s.Rank == 0 && !s.Blocked && !s.Dismissed {
			continue
		}
		item := ReviewIdentityEvidence{ContactIDs: []uuid.UUID{pair.A}, Kind: "direct", Reason: s.Reason, Confidence: []string{"none", "low", "medium", "high"}[s.Rank]}
		if pair.A != pair.B {
			item.ContactIDs = append(item.ContactIDs, pair.B)
		}
		switch {
		case s.Blocked:
			item.Kind = "conflict"
			item.Confidence = "conflict"
			item.Reason = reviewConflict
		case s.Dismissed:
			item.Kind = "manual"
			item.Confidence = "none"
			item.Reason = "Estas fichas se marcaron como personas distintas."
		case s.Verified:
			item.Kind = "whatsapp_pair_current"
			item.Reason = "WhatsApp vinculó un número con un perfil privado."
			if chats {
				item.VerifiedLines = reviewLineNames(s.ProofLines)
			}
		case slices.ContainsFunc(s.Keys, func(k string) bool { return strings.HasPrefix(k, "history:") }):
			item.Kind = "historical"
			item.Reason = "Hubo un vínculo anterior en WhatsApp. Revisa si sigue vigente."
		}
		if !chats && s.hasChatEvidence() {
			item.Kind = "direct"
			item.Reason = "Coincidencia de identidad. Revisa los datos de las fichas."
			if s.Blocked {
				item.Reason = "Hay un conflicto de identidad que impide unificar."
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].ContactIDs, out[j].ContactIDs
		if a[0] != b[0] {
			return a[0].String() < b[0].String()
		}
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return len(a) > 1 && a[1].String() < b[1].String()
	})
	return out
}

// A private routing signal alone must not advertise a pair to an actor
// who can only see contact records. Phone keys may come from a chat JID.
func (e *reviewEvidence) contactMatch(pair reviewPair, s *reviewSignal) bool {
	if pair.A == pair.B {
		return false
	}
	for _, k := range s.Keys {
		typ, value, _ := strings.Cut(k, ":")
		switch typ {
		case "email", "name", "dni", "username":
			return true
		case "phone":
			same := func(raw string) bool { return reviewPhone(raw) == value }
			if slices.ContainsFunc(e.People[pair.A].Phones, same) && slices.ContainsFunc(e.People[pair.B].Phones, same) {
				return true
			}
		}
	}
	return false
}

func (s *reviewSignal) hasChatEvidence() bool {
	return s.Verified || s.Blocked || slices.ContainsFunc(s.Keys, func(k string) bool {
		return strings.HasPrefix(k, "history:") || k == "overlap" || strings.HasPrefix(k, "peer:")
	})
}

// Keep different devices with the same display name distinguishable, without
// returning device keys or owner identifiers to the browser.
func reviewLineNames(lines map[uuid.UUID]string) []string {
	ids := make([]uuid.UUID, 0, len(lines))
	counts := map[string]int{}
	for id, name := range lines {
		ids = append(ids, id)
		counts[name]++
	}
	sort.Slice(ids, func(i, j int) bool {
		if lines[ids[i]] == lines[ids[j]] {
			return ids[i].String() < ids[j].String()
		}
		return lines[ids[i]] < lines[ids[j]]
	})
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		name := lines[id]
		if counts[name] > 1 {
			name += " · " + id.String()[:8]
		}
		names = append(names, name)
	}
	return names
}
