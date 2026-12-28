package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
	"golang.org/x/text/unicode/norm"
)

type ReviewAccess struct {
	Account, Actor                                   uuid.UUID
	Tasks, Programs, Events, Leads, Chats, Campaigns bool
}

// Apply the account switch to related data too. Contacts can remain
// accessible while the commercial module is disabled.
func (a *ReviewAccess) applyLeadPolicy(ctx context.Context, tx pgx.Tx) error {
	if !a.Leads {
		return nil
	}
	p, err := readLeadPolicy(ctx, tx, a.Account, false)
	if err != nil {
		return err
	}
	a.Leads = p.LeadsEnabled
	return nil
}

type reviewError string

func (e reviewError) Error() string { return string(e) }
func ReviewFailure(err error) string {
	if v, ok := err.(reviewError); ok {
		return string(v)
	}
	return ""
}

const reviewStale reviewError = "Cambió la información o caducó la revisión. Vuelve a comparar las fichas."
const reviewConflict = "La identidad de WhatsApp está vinculada a otro destino. Verifica la relación antes de continuar."

func reviewDigest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type reviewPair struct{ A, B uuid.UUID }

func pairOf(a, b uuid.UUID) reviewPair {
	if a.String() > b.String() {
		a, b = b, a
	}
	return reviewPair{a, b}
}

type reviewFact struct {
	ID                              uuid.UUID
	Name, Email, Document, Username string
	Phones, Peers, Lines            []string
}
type reviewSignal struct {
	Keys                         []string
	Reason                       string
	Rank                         int
	Verified, Blocked, Dismissed bool
	ProofLines                   map[uuid.UUID]string
}

func (s *reviewSignal) add(rank int, key, reason string) {
	if !slices.Contains(s.Keys, key) {
		s.Keys = append(s.Keys, key)
	}
	if rank > s.Rank || rank == s.Rank && reason < s.Reason {
		s.Rank = rank
		s.Reason = reason
	}
}
func (s *reviewSignal) fingerprint() string {
	keys := []string{}
	for _, k := range s.Keys {
		if !strings.HasPrefix(k, "name:") {
			keys = append(keys, reviewDigest(k))
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, ",")
}

// Losing a signal is not new evidence. Keep separate digests so a dismissal
// survives removals without keeping any raw phone, document or email here.
func (s *reviewSignal) hasNewEvidence(previous string) bool {
	known := strings.Split(previous, ",")
	for _, key := range s.Keys {
		if strings.HasPrefix(key, "name:") || slices.Contains(known, reviewDigest(key)) {
			continue
		}
		if pair, historical := strings.CutPrefix(key, "history:"); historical && slices.Contains(known, reviewDigest("wa:"+pair)) {
			continue
		}
		return true
	}
	return false
}
func reviewFold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var reviewPhoneSyntax = regexp.MustCompile(`^\+?[0-9 ()-]+$`)
var reviewDNISyntax = regexp.MustCompile(`^[0-9]{8}$`)

func reviewPhone(s string) string {
	s = strings.TrimSpace(s)
	if !reviewPhoneSyntax.MatchString(s) {
		return ""
	}
	d := normalizeAliasValue("phone", s)
	if len(d) == 9 && strings.HasPrefix(d, "9") {
		d = "51" + d
	}
	if len(d) < 7 || len(d) > 15 || strings.Trim(d, "0") == "" {
		return ""
	}
	return d
}
func validReviewDNI(s string) bool {
	return reviewDNISyntax.MatchString(s) && strings.Trim(s, s[:1]) != "" && s != "12345678" && s != "87654321"
}

type reviewEvidence struct {
	People map[uuid.UUID]*reviewFact
	Pairs  map[reviewPair]*reviewSignal
}

func (e *reviewEvidence) signal(p reviewPair) *reviewSignal {
	if e.Pairs[p] == nil {
		e.Pairs[p] = &reviewSignal{}
	}
	return e.Pairs[p]
}
func loadReviewEvidence(ctx context.Context, tx pgx.Tx, account uuid.UUID, ids []uuid.UUID) (*reviewEvidence, error) {
	// Read narrow identity projections, never messages. A bounded contact subset
	// is used on confirmation even if a different account-wide scan is running.
	rows, err := tx.Query(ctx, `WITH people AS MATERIALIZED(
 SELECT id,jid,phone,whatsapp_username,COALESCE(NULLIF(custom_name,''),NULLIF(name,''),push_name,'') AS label,last_name,email,dni FROM contacts
 WHERE account_id=$1 AND NOT is_group AND ($2::uuid[] IS NULL OR id=ANY($2))
 AND jid NOT LIKE '%@g.us' AND jid NOT LIKE '%@broadcast' AND jid NOT LIKE '%@newsletter'
 ), other AS (
 SELECT x.contact_id,array_agg(x.phone) phones FROM contact_phones x JOIN people c ON c.id=x.contact_id GROUP BY 1
 ), lines AS (
 SELECT x.contact_id,array_agg(x.jid) jids,array_agg(COALESCE(x.channel_key,'')) lines
 FROM chats x JOIN people c ON c.id=x.contact_id WHERE x.account_id=$1 AND x.canonical_chat_id IS NULL GROUP BY 1
 )
 SELECT c.id,concat_ws(' ',c.label,c.last_name),COALESCE(c.email,''),COALESCE(c.dni,''),COALESCE(c.whatsapp_username,''),
 array_prepend(COALESCE(c.phone,''),o.phones),array_prepend(c.jid,l.jids),l.lines
 FROM people c LEFT JOIN other o ON o.contact_id=c.id LEFT JOIN lines l ON l.contact_id=c.id ORDER BY c.id`, account, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	e := &reviewEvidence{map[uuid.UUID]*reviewFact{}, map[reviewPair]*reviewSignal{}}
	keys := map[string][]uuid.UUID{}
	var addresses []string
	for rows.Next() {
		f := &reviewFact{}
		if err := rows.Scan(&f.ID, &f.Name, &f.Email, &f.Document, &f.Username, &f.Phones, &f.Peers, &f.Lines); err != nil {
			return nil, err
		}
		e.People[f.ID] = f
		seen := map[string]bool{}
		add := func(k string) {
			if !seen[k] {
				seen[k] = true
				keys[k] = append(keys[k], f.ID)
			}
		}
		for _, raw := range f.Phones {
			if p := reviewPhone(raw); p != "" {
				add("phone:" + p)
				add("peer:" + p + "@s.whatsapp.net")
			}
		}
		for _, raw := range f.Peers {
			if p := canonicalPeerAddress(raw); p != "" {
				add("peer:" + p)
				if n, ok := strings.CutSuffix(p, "@s.whatsapp.net"); ok {
					add("phone:" + n)
				}
			}
		}
		if v := strings.ToLower(strings.TrimSpace(f.Email)); strings.Contains(v, "@") {
			add("email:" + v)
		}
		if v := reviewFold(f.Name); len([]rune(v)) >= 5 {
			add("name:" + v)
		}
		if validReviewDNI(f.Document) {
			add("dni:" + f.Document)
		}
		if f.Username != "" {
			add("username:" + strings.ToLower(f.Username))
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Shared mailboxes and common names must not generate Cartesian products.
	for key, owners := range keys {
		k, val, _ := strings.Cut(key, ":")
		if k == "peer" {
			addresses = append(addresses, val)
		}
		rank, why := 1, "Coincide el nombre. Verifica que sea la misma persona."
		switch k {
		case "dni":
			rank, why = 3, "Coincide el DNI registrado."
		case "phone":
			rank, why = 2, "Comparten un teléfono registrado."
		case "peer":
			rank, why = 2, "Comparten una dirección de WhatsApp."
		case "username":
			rank, why = 2, "Coincide el usuario de WhatsApp declarado."
		case "email":
			rank, why = 2, "Comparten correo electrónico."
			if local, _, _ := strings.Cut(val, "@"); slices.Contains([]string{"admin", "info", "ventas", "contacto", "contact", "soporte"}, local) {
				rank = 1
				why = "Comparten un correo de uso general."
			}
		}
		if len(owners) > 8 {
			rank = 1
			why = "Dato compartido por muchas fichas. Verifica su titularidad."
		}
		for i, id := range owners {
			start := 0
			if len(owners) > 8 {
				start = max(0, i-1)
			}
			for _, other := range owners[start:i] {
				e.signal(pairOf(id, other)).add(rank, key, why)
			}
		}
	}
	if len(addresses) > 0 {
		if err = e.linkPeers(ctx, tx, account, keys, addresses, ids == nil); err != nil {
			return nil, err
		}
	}
	rows, err = tx.Query(ctx, `SELECT first_id,second_id,decision,evidence FROM contact_review_decisions WHERE account_id=$1 AND ($2::uuid[] IS NULL OR first_id=ANY($2) AND second_id=ANY($2))`, account, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p reviewPair
		var state, fp string
		if err = rows.Scan(&p.A, &p.B, &state, &fp); err != nil {
			return nil, err
		}
		if e.People[p.A] == nil || e.People[p.B] == nil {
			continue
		}
		s := e.signal(p)
		if state == "conflict" && !s.Verified {
			s.Blocked = true
			s.Reason = reviewConflict
		}
		if state == "dismiss" && !s.Blocked && !s.hasNewEvidence(fp) {
			s.Dismissed = true
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *reviewEvidence) linkPeers(ctx context.Context, tx pgx.Tx, account uuid.UUID, keys map[string][]uuid.UUID, addresses []string, full bool) error {
	rows, err := tx.Query(ctx, `WITH links AS (
 SELECT account_id,device_id,session_generation,pn_jid,lid_jid,source_priority>=80 AND observed_at IS NOT NULL dated,false transport
 FROM whatsapp_peer_identity_aliases WHERE account_id=$1 AND ($3::boolean OR pn_jid=ANY($2) OR lid_jid=ANY($2))
 UNION ALL SELECT account_id,device_id,session_generation,pn_jid,lid_jid,false,true FROM whatsapp_transport_pairs
 WHERE account_id=$1 AND ($3::boolean OR pn_jid=ANY($2) OR lid_jid=ANY($2))
 )
 SELECT l.device_id,COALESCE(NULLIF(btrim(d.name),''),'Línea'),l.pn_jid,l.lid_jid,bool_or(l.dated AND e.owner_id IS NOT NULL) AND bool_or(l.transport AND e.owner_id IS NOT NULL),
 bool_or((l.dated OR l.transport) AND e.owner_id IS NOT NULL)
 FROM links l JOIN devices d ON d.id=l.device_id AND d.account_id=l.account_id AND d.delete_operation_id IS NULL AND COALESCE(NULLIF(d.provider,''),'whatsapp_web')='whatsapp_web'
 LEFT JOIN whatsapp_identity_scopes s ON s.account_id=l.account_id AND s.device_id=l.device_id AND s.session_generation=l.session_generation AND s.session_fingerprint<>'' AND s.session_generation>0
 LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=s.account_id AND e.device_id=s.device_id AND e.session_fingerprint=s.session_fingerprint AND e.ended_at IS NULL
 GROUP BY l.device_id,d.name,l.pn_jid,l.lid_jid ORDER BY 1,3,4`, account, addresses, full)
	if err != nil {
		return err
	}
	defer rows.Close()
	type link struct {
		Device         uuid.UUID
		Name           string
		PN, LID        string
		Proof, Current bool
	}
	var links []link
	live := map[string]map[string]bool{}
	for rows.Next() {
		var l link
		if err = rows.Scan(&l.Device, &l.Name, &l.PN, &l.LID, &l.Proof, &l.Current); err != nil {
			return err
		}
		if l.PN == "" || l.LID == "" {
			continue
		}
		links = append(links, l)
		if l.Current {
			for a, b := range map[string]string{l.PN: l.LID, l.LID: l.PN} {
				if live[a] == nil {
					live[a] = map[string]bool{}
				}
				live[a][b] = true
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, l := range links {
		for _, a := range keys["peer:"+l.PN] {
			for _, b := range keys["peer:"+l.LID] {
				if a == b {
					f := e.People[a]
					ok := false
					for i, x := range f.Lines {
						if x == "" || canonicalPeerAddress(f.Peers[i+1]) != l.PN {
							continue
						}
						for j, y := range f.Lines {
							if x == y && canonicalPeerAddress(f.Peers[j+1]) == l.LID {
								ok = true
							}
						}
					}
					if !ok {
						continue
					}
				}
				s := e.signal(pairOf(a, b))
				if l.Proof {
					s.Verified = true
					if !full {
						if s.ProofLines == nil {
							s.ProofLines = map[uuid.UUID]string{}
						}
						s.ProofLines[l.Device] = l.Name
					}
					s.add(3, "wa:"+l.PN+l.LID, "WhatsApp vinculó un número con un perfil privado.")
				} else {
					s.add(2, "history:"+l.PN+l.LID, "Existe un vínculo histórico de WhatsApp. Revisa los destinos.")
				}
				if contradictsPeer(live, l.PN, l.LID) {
					s.Blocked = true
				}
			}
		}
	}
	if len(e.People) > 0 {
		var selected []uuid.UUID
		if !full {
			for id, person := range e.People {
				if len(person.Lines) > 0 {
					selected = append(selected, id)
				}
			}
		}
		if full || len(selected) > 0 {
			if err = e.overlappingHistories(ctx, tx, account, live, selected); err != nil {
				return err
			}
		}
	}
	// A manual selection may have no positive match at all. A current
	// reassignment still takes precedence over editing or clearing fields.
	if !full {
		for key, aa := range keys {
			pn, ok := strings.CutPrefix(key, "peer:")
			if !ok || !strings.HasSuffix(pn, "@s.whatsapp.net") {
				continue
			}
			for k, bb := range keys {
				lid, ok := strings.CutPrefix(k, "peer:")
				if !ok || !strings.HasSuffix(lid, "@lid") || !contradictsPeer(live, pn, lid) {
					continue
				}
				for _, a := range aa {
					for _, b := range bb {
						if a == b || slices.Contains(aa, b) || slices.Contains(bb, a) {
							continue
						}
						// Two independently resolved destinations can belong to one person.
						if len(live[pn]) == 1 && len(live[lid]) == 1 && hasPeerOwner(keys, live[pn], a) && hasPeerOwner(keys, live[lid], b) {
							continue
						}
						e.signal(pairOf(a, b)).Blocked = true
					}
				}
			}
		}
	}
	return nil
}
func hasPeerOwner(keys map[string][]uuid.UUID, peers map[string]bool, id uuid.UUID) bool {
	for p := range peers {
		if slices.Contains(keys["peer:"+p], id) {
			return true
		}
	}
	return false
}
func contradictsPeer(live map[string]map[string]bool, pn, lid string) bool {
	return len(live[pn]) > 1 || len(live[lid]) > 1 || len(live[pn]) > 0 && !live[pn][lid] || len(live[lid]) > 0 && !live[lid][pn]
}

type ReviewHistory struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Actor     string    `json:"actor"`
	Name      string    `json:"name"`
	Sources   int       `json:"sources"`
	Kind      string    `json:"kind"`
}
type ReviewPage struct {
	Groups  []*domain.ContactDuplicateGroup `json:"groups"`
	History []ReviewHistory                 `json:"history"`
	Count   int                             `json:"count"`
	Total   int                             `json:"total"`
}

func (e *reviewEvidence) groups(view string, page *ReviewPage, chats bool) []*domain.ContactDuplicateGroup {
	groups := []*domain.ContactDuplicateGroup{}
	for p, s := range e.Pairs {
		if !chats && !e.contactMatch(p, s) {
			continue
		}
		if s.Rank == 0 && !s.Blocked && !s.Dismissed {
			continue
		}
		confidence := []string{"low", "low", "medium", "high"}[s.Rank]
		kind := "contacts"
		if p.A == p.B {
			kind = "chats"
		}
		tab := "pending"
		reason := s.Reason
		if s.Rank == 1 {
			tab = "low"
		}
		if s.Dismissed {
			tab = "dismissed"
		}
		if s.Blocked {
			tab = "conflict"
			confidence = "conflict"
			reason = reviewConflict
		}
		if !chats && s.hasChatEvidence() {
			reason = "Coincidencia de identidad. Revisa los datos de las fichas."
			if s.Blocked {
				reason = "Hay un conflicto de identidad que impide unificar."
			}
		}
		if tab == "pending" {
			page.Count++
		}
		if view == "count" || view != "" && view != "all" && view != tab {
			continue
		}
		groups = append(groups, &domain.ContactDuplicateGroup{Kind: kind, Dismissed: s.Dismissed, Confidence: confidence, Reason: reason, GroupKey: p.A.String() + ":" + p.B.String()})
	}
	order := map[string]int{"conflict": 0, "high": 1, "medium": 2, "low": 3}
	sort.Slice(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		if a.Confidence == b.Confidence {
			return a.GroupKey < b.GroupKey
		}
		return order[a.Confidence] < order[b.Confidence]
	})
	return groups
}
func reviewPairKey(key string) (reviewPair, error) {
	a, b, _ := strings.Cut(key, ":")
	x, e1 := uuid.Parse(a)
	y, e2 := uuid.Parse(b)
	if e1 != nil || e2 != nil || x == uuid.Nil || y == uuid.Nil {
		return reviewPair{}, reviewStale
	}
	return pairOf(x, y), nil
}
func (r *ContactRepository) ContactReviews(ctx context.Context, a ReviewAccess, view string, offset, limit int) (*ReviewPage, error) {
	page := &ReviewPage{Groups: []*domain.ContactDuplicateGroup{}, History: []ReviewHistory{}}
	limit = min(max(1, limit), 100)
	offset = max(0, offset)
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if view == "history" {
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM contact_merge_audit WHERE account_id=$1 AND ($2 OR COALESCE(summary->>'kind','contacts')<>'chats')", a.Account, a.Chats).Scan(&page.Total); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT a.id,a.created_at,COALESCE(NULLIF(u.display_name,''),u.username,'Usuario anterior'),
  COALESCE(NULLIF(c.custom_name,''),NULLIF(c.name,''),c.push_name,'Contacto'),cardinality(a.merged_contact_ids)+1,COALESCE(a.summary->>'kind','contacts')
  FROM contact_merge_audit a JOIN contacts c ON c.id=a.keep_contact_id AND c.account_id=a.account_id
  LEFT JOIN users u ON u.id=a.merged_by AND (u.account_id=a.account_id OR EXISTS (SELECT 1 FROM user_accounts ua WHERE ua.account_id=a.account_id AND ua.user_id=u.id))
  WHERE a.account_id=$1 AND ($4 OR COALESCE(a.summary->>'kind','contacts')<>'chats') ORDER BY a.created_at DESC,a.id LIMIT $2 OFFSET $3`, a.Account, limit, offset, a.Chats)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var h ReviewHistory
			if err = rows.Scan(&h.ID, &h.CreatedAt, &h.Actor, &h.Name, &h.Sources, &h.Kind); err != nil {
				return nil, err
			}
			page.History = append(page.History, h)
		}
		return page, rows.Err()
	}
	e, err := loadReviewEvidence(ctx, tx, a.Account, nil)
	if err != nil {
		return nil, err
	}
	for pair, signal := range e.Pairs {
		if view != "count" && signal.Blocked {
			if err = saveReviewDecision(ctx, tx, a, pair, "conflict", ""); err != nil {
				return nil, err
			}
		}
	}
	groups := e.groups(view, page, a.Chats)
	page.Total = len(groups)
	if view == "count" || offset >= len(groups) {
		return page, tx.Commit(ctx)
	}
	page.Groups = groups[offset:min(offset+limit, len(groups))]
	if err = a.applyLeadPolicy(ctx, tx); err != nil {
		return nil, err
	}
	selected := []uuid.UUID{}
	for _, g := range page.Groups {
		p, _ := reviewPairKey(g.GroupKey)
		selected = append(selected, p.A, p.B)
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.name,c.custom_name,c.last_name,c.push_name,CASE WHEN `+identifyOwnPhone+` THEN c.phone END,c.email,c.short_name,`+identifyExtraPhone+`,COALESCE(c.whatsapp_username,''),
 (SELECT count(*) FROM leads l WHERE l.account_id=c.account_id AND l.contact_id=c.id AND $3::boolean),
 (SELECT count(*) FROM chats ch WHERE ch.account_id=c.account_id AND ch.contact_id=c.id AND ch.canonical_chat_id IS NULL AND $4::boolean)
 FROM contacts c WHERE c.account_id=$1 AND c.id=ANY($2)`, a.Account, selected, a.Leads, a.Chats)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := map[uuid.UUID]*domain.ContactDuplicateCandidate{}
	for rows.Next() {
		c := &domain.Contact{AccountID: a.Account}
		cc := &domain.ContactDuplicateCandidate{Contact: c}
		if err = rows.Scan(&c.ID, &c.Name, &c.CustomName, &c.LastName, &c.PushName, &c.Phone, &c.Email, &c.ShortName, &c.HasExtraPhone, &c.WhatsAppUsername, &cc.Counts.Leads, &cc.Counts.Chats); err != nil {
			return nil, err
		}
		candidates[c.ID] = cc
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, g := range page.Groups {
		p, _ := reviewPairKey(g.GroupKey)
		g.Contacts = []*domain.ContactDuplicateCandidate{candidates[p.A]}
		if p.A != p.B {
			g.Contacts = append(g.Contacts, candidates[p.B])
		}
		g.RecommendedKeepID = recommendedContactToKeep(g.Contacts)
	}
	return page, tx.Commit(ctx)
}
func saveReviewDecision(ctx context.Context, tx pgx.Tx, a ReviewAccess, p reviewPair, action, fp string) error {
	_, err := tx.Exec(ctx, `INSERT INTO contact_review_decisions(account_id,first_id,second_id,actor_id,decision,evidence)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(account_id,first_id,second_id) DO UPDATE SET decision=EXCLUDED.decision,
 actor_id=EXCLUDED.actor_id,evidence=EXCLUDED.evidence,updated_at=now() WHERE contact_review_decisions.decision<>'conflict' OR EXCLUDED.decision='dismiss'`, a.Account, p.A, p.B, a.Actor, action, fp)
	return err
}
func (r *ContactRepository) ReviewDecision(ctx context.Context, a ReviewAccess, key, action string) error {
	p, err := reviewPairKey(key)
	if err != nil {
		return err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if p.A == p.B && !a.Chats {
		return reviewStale
	}
	ids := slices.Compact([]uuid.UUID{p.A, p.B})
	if _, err = tx.Exec(ctx, `SELECT id FROM contacts WHERE account_id=$1 AND id=ANY($2) ORDER BY id FOR UPDATE`, a.Account, ids); err != nil {
		return err
	}
	e, err := loadReviewEvidence(ctx, tx, a.Account, ids)
	if err != nil {
		return err
	}
	s := e.Pairs[p]
	if s == nil || s.Blocked || !a.Chats && !e.contactMatch(p, s) {
		return reviewStale
	}
	switch action {
	case "dismiss":
		if s.Rank == 0 {
			return reviewStale
		}
		err = saveReviewDecision(ctx, tx, a, p, "dismiss", s.fingerprint())
	case "restore":
		_, err = tx.Exec(ctx, `DELETE FROM contact_review_decisions WHERE account_id=$1 AND first_id=$2 AND second_id=$3 AND decision='dismiss'`, a.Account, p.A, p.B)
	default:
		return reviewStale
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// A shared stanza is a reason to investigate, never authority to join.
// Sample a fixed number of recent incoming IDs per private root on the same
// owner/channel, discarding common IDs before generating any pairs.
func (e *reviewEvidence) overlappingHistories(ctx context.Context, tx pgx.Tx, account uuid.UUID, live map[string]map[string]bool, selected []uuid.UUID) error {
	rows, err := tx.Query(ctx, `WITH samples AS MATERIALIZED (
 SELECT ch.channel_key,ch.whatsapp_owner_id,ch.contact_id,ch.jid,m.message_id,m.timestamp
 FROM chats ch CROSS JOIN LATERAL (
  SELECT message_id,timestamp FROM messages m WHERE m.account_id=ch.account_id AND m.chat_id=ch.id
    AND NOT m.is_from_me AND m.provider='whatsapp_web' AND m.message_id<>'' ORDER BY timestamp DESC,id DESC LIMIT 12
 ) m
 WHERE ch.account_id=$1 AND ($2::uuid[] IS NULL OR ch.contact_id=ANY($2)) AND ch.contact_id IS NOT NULL AND ch.canonical_chat_id IS NULL AND ch.whatsapp_owner_id IS NOT NULL
 AND ch.channel_key<>'' AND (ch.jid LIKE '%@s.whatsapp.net' OR ch.jid LIKE '%@lid')
 ), candidates AS (
 SELECT channel_key,whatsapp_owner_id,message_id,
 (array_agg(contact_id ORDER BY jid))[1] a, (array_agg(contact_id ORDER BY jid))[2] b,
 min(jid) FILTER(WHERE jid LIKE '%@s.whatsapp.net') pn,min(jid) FILTER(WHERE jid LIKE '%@lid') lid
 FROM samples GROUP BY channel_key,whatsapp_owner_id,message_id
 HAVING count(*)=2 AND min(timestamp)=max(timestamp)
 )
 SELECT a,b,pn,lid FROM candidates WHERE pn IS NOT NULL AND lid IS NOT NULL GROUP BY 1,2,3,4 HAVING count(*)>=2`, account, selected)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b uuid.UUID
		var pn, lid string
		if err = rows.Scan(&a, &b, &pn, &lid); err != nil {
			return err
		}
		if e.People[a] == nil || e.People[b] == nil {
			continue
		}
		s := e.signal(pairOf(a, b))
		if s.Rank == 0 {
			s.add(1, "overlap", "Coinciden varios mensajes entrantes en la misma línea. Comprueba la identidad.")
		}
		if contradictsPeer(live, pn, lid) {
			s.Blocked = true
		}
	}
	return rows.Err()
}
