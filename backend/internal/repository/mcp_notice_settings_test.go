package repository

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/naperu/clarin/internal/domain"
)

func TestMCPNoticeSettingsPatch(t *testing.T) {
	members := []domain.MCPNoticeMember{{Name: "Eva", Phone: "+12025550100"}, {Name: "Luz", Phone: "+12025550101"}}
	phones := []string{members[0].Phone, members[1].Phone}
	current := domain.MCPClient{NoticeProactive: true, NoticeTeam: true, NoticeMembers: members}
	on, off := true, false
	patch := MCPClientSettings{NoticeTeam: &off, NoticeDelegated: &on}
	if _, err := patch.applyNoticeSettings(current, true, true, phones); !errors.Is(err, domain.ErrMCPNoticeConsent) {
		t.Fatal("allowed an additional purpose without attestation", err)
	}
	patch.NoticeConsent = &on
	got, err := patch.applyNoticeSettings(current, true, true, phones[:1])
	if err != nil || got.NoticeTeam || !got.NoticeDelegated || !got.NoticeProactive || !slices.Equal(got.NoticeMembers, members[:1]) {
		t.Fatal("independent flags or membership removal lost", err)
	}
	if _, err := patch.applyNoticeSettings(current, false, true, phones); !errors.Is(err, domain.ErrMCPNoticeProfile) {
		t.Fatal("allowed notices without Dot", err)
	}
	if _, err := patch.applyNoticeSettings(current, true, false, phones); !errors.Is(err, domain.ErrMCPNoticeProfile) {
		t.Fatal("allowed notices with unrestricted access", err)
	}
	if _, err := patch.applyNoticeSettings(current, true, true, append(phones, "+12025550102")); !errors.Is(err, domain.ErrMCPNoticeMembers) {
		t.Fatal("allowed new recipient without a name", err)
	}
	disabled, err := (MCPClientSettings{}).applyNoticeSettings(current, false, true, phones)
	if err != nil || disabled.NoticesEnabled() || len(disabled.NoticeMembers) != 0 {
		t.Fatal("disabling Dot retained notice grants or members", err)
	}
}

func TestMCPNoticeSettingsIntegration(t *testing.T) {
	f := newTimeQueryFixture(t)
	line := eventTestLine(t, f)
	a := line.actor
	repo := f.repos.MCP
	get := func() *domain.MCPClient {
		t.Helper()
		c, err := repo.GetMessagingClient(f.ctx, a.Account, a.Client)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	patch := func(s MCPClientSettings) error {
		return repo.ChangeMessagingClient(f.ctx, a.Account, a.User, a.Client, "", "", nil, s)
	}
	getID := func(phone string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := f.db.QueryRow(f.ctx, `SELECT id FROM mcp_notice_members WHERE account_id=$1 AND client_id=$2 AND phone=$3`, a.Account, a.Client, phone).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := get()
	if old.NoticesEnabled() || old.NoticeMembers == nil || len(old.NoticeMembers) != 0 || old.EventsRepliesOnly {
		t.Fatal("legacy connection changed profile")
	}
	on, off := true, false
	members := []domain.MCPNoticeMember{{Name: "Eva", Phone: old.EventsAuthorizedPhone}, {Name: "Luz", Phone: "+51900000002"}}
	phones := []string{members[0].Phone, members[1].Phone}
	if err := patch(MCPClientSettings{NoticeTeam: &on}); !errors.Is(err, domain.ErrMCPNoticeMembers) {
		t.Fatal("allowed enabling with an incomplete directory", err)
	}
	if err := patch(MCPClientSettings{NoticeMembers: &members, NoticeProactive: &on, NoticeTeam: &on, EventsAuthorizedPhones: &phones}); !errors.Is(err, domain.ErrMCPNoticeConsent) {
		t.Fatal("allowed notices without recorded consent", err)
	}
	if err := patch(MCPClientSettings{NoticeMembers: &members, NoticeConsent: &on, NoticeProactive: &on, NoticeTeam: &on, EventsAuthorizedPhones: &phones}); err != nil {
		t.Fatal(err)
	}
	first := get()
	if !first.NoticeTeam || !first.NoticeProactive || first.NoticeDelegated || !first.EventsRepliesOnly || first.NoticeRevision <= old.NoticeRevision || !slices.Equal(first.NoticeMembers, members) {
		t.Fatal("missing persisted permissions, revision or members")
	}
	clients, err := repo.ListMessagingClients(f.ctx, a.Account)
	if err != nil || len(clients) != 1 || !slices.Equal(clients[0].NoticeMembers, members) {
		t.Fatal("administrative projection incorrect", err)
	}
	other := f.line(t, nil, "51900000010")
	if err := repo.ChangeMessagingClient(f.ctx, other.actor.Account, other.actor.User, a.Client, "", "", nil, MCPClientSettings{NoticeTeam: &off}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("another account changed a policy", err)
	}
	firstID, secondID := getID(phones[0]), getID(phones[1])
	checkConsent := func(want []string) {
		t.Helper()
		var matches int
		if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM mcp_notice_members WHERE account_id=$1 AND client_id=$2 AND consent_purposes=$3::text[]
			AND CASE WHEN cardinality($3::text[])>0 THEN consented_at IS NOT NULL AND consented_by=$4 ELSE consented_at IS NULL AND consented_by IS NULL END`,
			a.Account, a.Client, want, a.User).Scan(&matches); err != nil || matches != 2 {
			t.Fatal("expected per-member consent for the active purposes", err)
		}
	}
	checkConsent([]string{"proactive", "team"})
	email := "eva+agenda@example.org"
	withEmail := slices.Clone(members)
	withEmail[0].Email = &email
	if err := patch(MCPClientSettings{NoticeMembers: &withEmail, NoticeMembersRevision: &first.NoticeMembersRevision}); err != nil {
		t.Fatal(err)
	}
	saved := get()
	if !slices.EqualFunc(saved.NoticeMembers, withEmail, sameNoticeMember) || saved.NoticeMembersRevision != first.NoticeMembersRevision+1 {
		t.Fatal("email edit lost or associated with another number")
	}
	if err := patch(MCPClientSettings{NoticeMembers: &withEmail, NoticeMembersRevision: &saved.NoticeMembersRevision}); err != nil || get().NoticeMembersRevision != saved.NoticeMembersRevision {
		t.Fatal("same address changed directory version", err)
	}
	renamed := slices.Clone(members)
	renamed[0].Name = "Eva R."
	if err := patch(MCPClientSettings{NoticeMembers: &renamed, NoticeMembersRevision: &saved.NoticeMembersRevision}); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.NoticeMembers[0].Email == nil || *got.NoticeMembers[0].Email != email {
		t.Fatal("legacy rename discarded email")
	}
	clear := slices.Clone(renamed)
	empty := ""
	clear[0].Email = &empty
	if err := patch(MCPClientSettings{NoticeMembers: &clear}); err != nil {
		t.Fatal(err)
	}
	if err := patch(MCPClientSettings{NoticeMembers: &members, NoticeMembersRevision: &first.NoticeMembersRevision}); !errors.Is(err, ErrMCPEventSettingsConflict) {
		t.Fatal("stale rename accepted", err)
	}
	updated := get()
	if updated.EventsRevision != first.EventsRevision || updated.NoticeRevision != first.NoticeRevision || getID(phones[0]) != firstID || !slices.Equal(updated.NoticeMembers, renamed) {
		t.Fatal("renaming changed authority or replaced a recipient")
	}
	one := phones[:1]
	if err := patch(MCPClientSettings{EventsAuthorizedPhones: &one}); err != nil {
		t.Fatal(err)
	}
	single := get()
	if len(single.NoticeMembers) != 1 || !single.EventsRepliesOnly || single.NoticeRevision != first.NoticeRevision || getID(phones[0]) != firstID {
		t.Fatal("removal enabled free sending, changed grant revision, or lost a member")
	}
	if err := patch(MCPClientSettings{NoticeMembers: &renamed, EventsAuthorizedPhones: &phones}); !errors.Is(err, domain.ErrMCPNoticeConsent) {
		t.Fatal("re-enrollment requires fresh consent", err)
	}
	if err := patch(MCPClientSettings{NoticeMembers: &renamed, EventsAuthorizedPhones: &phones, NoticeConsent: &on}); err != nil {
		t.Fatal(err)
	}
	if getID(phones[1]) == secondID {
		t.Fatal("re-enrolled member inherited previous approvals")
	}
	checkConsent([]string{"proactive", "team"})
	if err := patch(MCPClientSettings{NoticeTeam: &off}); err != nil {
		t.Fatal(err)
	}
	checkConsent([]string{"proactive"})
	if err := patch(MCPClientSettings{NoticeProactive: &off}); err != nil {
		t.Fatal(err)
	}
	if err := patch(MCPClientSettings{NoticeRevision: &first.NoticeRevision, NoticeTeam: &on}); !errors.Is(err, ErrMCPEventSettingsConflict) {
		t.Fatal("stale permission change accepted", err)
	}
	checkConsent([]string{})
	disabled := get()
	if disabled.NoticesEnabled() || !disabled.EventsEnabled || !disabled.EventsRepliesOnly {
		t.Fatal("disabling notices affected shared replies")
	}
}
