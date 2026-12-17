package repository

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func (s MCPClientSettings) editsNotices() bool {
	return s.NoticeMembers != nil || s.NoticeProactive != nil || s.NoticeDelegated != nil || s.NoticeTeam != nil
}

func noticePurposes(c domain.MCPClient) []string {
	permissions := []string{}
	if c.NoticeProactive {
		permissions = append(permissions, "proactive")
	}
	if c.NoticeDelegated {
		permissions = append(permissions, "delegated")
	}
	if c.NoticeTeam {
		permissions = append(permissions, "team")
	}
	return permissions
}

func noticePurposesExpanded(before, after domain.MCPClient) bool {
	return after.NoticeProactive && !before.NoticeProactive || after.NoticeDelegated && !before.NoticeDelegated || after.NoticeTeam && !before.NoticeTeam
}

func noticeAudienceExpanded(before, after domain.MCPClient) bool {
	if !after.NoticesEnabled() {
		return false
	}
	if noticePurposesExpanded(before, after) {
		return true
	}
	for _, member := range after.NoticeMembers {
		if !slices.ContainsFunc(before.NoticeMembers, func(m domain.MCPNoticeMember) bool { return m.Phone == member.Phone }) {
			return true
		}
	}
	return false
}

func (s MCPClientSettings) applyNoticeSettings(current domain.MCPClient, on, sendOnly bool, phones []string) (domain.MCPClient, error) {
	previous := current
	if !on {
		// A legacy client may disable Dot without knowing about its notice
		// settings. Re-enabling it must not restore the previous grants.
		current.NoticeProactive, current.NoticeDelegated, current.NoticeTeam = false, false, false
		current.NoticeMembers = nil
	}
	if s.NoticeProactive != nil {
		current.NoticeProactive = *s.NoticeProactive
	}
	if s.NoticeDelegated != nil {
		current.NoticeDelegated = *s.NoticeDelegated
	}
	if s.NoticeTeam != nil {
		current.NoticeTeam = *s.NoticeTeam
	}
	if current.NoticesEnabled() && (!on || !sendOnly) {
		return current, domain.ErrMCPNoticeProfile
	}

	var members []domain.MCPNoticeMember
	if s.NoticeMembers != nil {
		members = *s.NoticeMembers
	} else {
		// A change to the legacy allowlist removes the same people from the
		// notice directory. A newly added number still needs an explicit name.
		for _, member := range current.NoticeMembers {
			if slices.Contains(phones, member.Phone) {
				members = append(members, member)
			}
		}
	}
	if !on && len(members) > 0 {
		return current, domain.ErrMCPNoticeProfile
	}
	var err error
	current.NoticeMembers, err = domain.NormalizeMCPNoticeMembers(members, phones, current.NoticesEnabled())
	if err != nil {
		return current, err
	}
	if noticeAudienceExpanded(previous, current) && (s.NoticeConsent == nil || !*s.NoticeConsent) {
		return current, domain.ErrMCPNoticeConsent
	}
	// Preserve email on edits by older clients. Only the same authorized
	// number in this connection can inherit an address, never a matching name.
	saved := make(map[string]*string, len(previous.NoticeMembers))
	for _, member := range previous.NoticeMembers {
		saved[member.Phone] = member.Email
	}
	for i, member := range current.NoticeMembers {
		if member.Email == nil {
			current.NoticeMembers[i].Email = saved[member.Phone]
		} else if *member.Email == "" {
			current.NoticeMembers[i].Email = nil
		}
	}
	return current, nil
}

func sameNoticeMember(a, b domain.MCPNoticeMember) bool {
	if a.Name != b.Name || a.Phone != b.Phone {
		return false
	}
	if a.Email == nil || b.Email == nil {
		return a.Email == b.Email
	}
	return *a.Email == *b.Email
}

// The caller holds the connection row lock. Preserve recipient IDs on edits
// to the display name, never on a change of number or a later re-enrollment.
func replaceMCPNoticeMembersTx(ctx context.Context, tx pgx.Tx, account, client, user uuid.UUID, previous, next domain.MCPClient) error {
	members := next.NoticeMembers
	phones, names := make([]string, len(members)), make([]string, len(members))
	emails := make([]string, len(members))
	for i, m := range members {
		phones[i], names[i] = m.Phone, m.Name
		if m.Email != nil {
			emails[i] = *m.Email
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mcp_notice_members
		WHERE account_id=$1 AND client_id=$2 AND phone<>ALL($3::text[])`, account, client, phones); err != nil {
		return err
	}
	// Preserve the original evidence when changing a label or reducing
	// permissions. New and expanded grants require the admin's attestation.
	_, err := tx.Exec(ctx, `INSERT INTO mcp_notice_members AS old
		(account_id,client_id,phone,name,email,consent_purposes,consented_by,consented_at)
		SELECT $1,$2,m.phone,m.name,NULLIF(m.email,''),$5::text[],
			CASE WHEN cardinality($5::text[])>0 THEN $6::uuid END,
			CASE WHEN cardinality($5::text[])>0 THEN NOW() END
		FROM unnest($3::text[],$4::text[],$8::text[]) AS m(phone,name,email)
		ON CONFLICT (account_id,client_id,phone) DO UPDATE SET
			name=EXCLUDED.name, email=EXCLUDED.email,
			consent_purposes=CASE WHEN $7::boolean THEN EXCLUDED.consent_purposes ELSE
				ARRAY(SELECT purpose FROM unnest(old.consent_purposes) AS x(purpose) WHERE purpose=ANY($5::text[])) END,
			consented_by=CASE WHEN $7::boolean OR cardinality($5::text[])=0 THEN EXCLUDED.consented_by ELSE old.consented_by END,
			consented_at=CASE WHEN $7::boolean OR cardinality($5::text[])=0 THEN EXCLUDED.consented_at ELSE old.consented_at END
		WHERE (old.name,old.email,old.consent_purposes) IS DISTINCT FROM (EXCLUDED.name,EXCLUDED.email,EXCLUDED.consent_purposes)`,
		account, client, phones, names, noticePurposes(next), user, noticePurposesExpanded(previous, next), emails)
	return err
}
