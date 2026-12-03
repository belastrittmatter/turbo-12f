package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type accountFixture struct {
	srv *Server
	acc access.Store
	op  access.User
}

func newAccountFixture(t *testing.T) accountFixture {
	t.Helper()
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	acc := access.Open(home.DB)
	if _, err := acc.SignUp("op@example.com", access.SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	f := accountFixture{srv: &Server{Home: home, Access: acc, BaseURL: "https://t12.example.com"}, acc: acc}
	f.op = f.user(t, "op@example.com")
	return f
}

func (f accountFixture) user(t *testing.T, email string) access.User {
	t.Helper()
	st, err := f.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range st.Users {
		if u.Email == email {
			return u
		}
	}
	t.Fatalf("no account %s", email)
	return access.User{}
}

func postForm(h handler, path string, v viewer, form url.Values, pathValues map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, val := range pathValues {
		req.SetPathValue(k, val)
	}
	rec := httptest.NewRecorder()
	h(rec, req, v)
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not JSON: %s", rec.Body.String())
	}
	return body.Error
}

func joinTeamForTest(t *testing.T, store access.Store, sender access.User, team, email, role string, opts access.InviteOptions) {
	t.Helper()
	_, invite, err := store.InviteTeamMember(sender, team, email, role, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RespondToTeamInvite(access.User{Email: email}, team, invite.ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteAccountEndpointConfirmsAndRefusesLastOwner(t *testing.T) {
	f := newAccountFixture(t)
	wt, err := f.acc.CreateTeam(f.op, "", "Studio", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"lead@example.com", "dev@example.com"} {
		joinTeamForTest(t, f.acc, f.op, wt.Slug, e, access.TeamDeveloper, access.InviteOptions{Password: "member-pass-123"})
	}
	if err := f.acc.SetTeamMemberRole(f.op, wt.Slug, "lead@example.com", access.TeamAdmin); err != nil {
		t.Fatal(err)
	}
	if err := f.acc.RemoveTeamMember(f.op, wt.Slug, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := f.acc.SetHandle(f.user(t, "lead@example.com"), "@Lead"); err != nil {
		t.Fatal(err)
	}
	lead := f.user(t, "lead@example.com")
	v := viewer{User: lead, Session: "sess"}

	rec := postForm(f.srv.deleteAccount, "/api/account/delete", v, url.Values{"confirm": {"lead@example.com"}}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(errorOf(t, rec), "type lead") {
		t.Fatalf("wrong confirmation: %d %s", rec.Code, rec.Body.String())
	}

	rec = postForm(f.srv.deleteAccount, "/api/account/delete", v, url.Values{"confirm": {"@lead"}}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("last-owner delete = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if msg := errorOf(t, rec); !strings.Contains(msg, "only admin of team Studio") || !strings.Contains(msg, "1 other member") {
		t.Fatalf("refusal message = %q", msg)
	}
	if f.user(t, "lead@example.com").Email == "" {
		t.Fatal("account vanished")
	}

	page := httptest.NewRecorder()
	f.srv.accountSettingsPage(page, httptest.NewRequest(http.MethodGet, "/api/account/settings", nil), v)
	var settings accountSettingsPage
	if err := json.Unmarshal(page.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.DeleteBlockers) != 1 || len(settings.Teams) != 1 || settings.Teams[0].Role != access.TeamAdmin || settings.Handle != "lead" {
		t.Fatalf("settings page = %+v", settings)
	}

	if err := f.acc.SetTeamMemberRole(f.user(t, "lead@example.com"), wt.Slug, "dev@example.com", access.TeamAdmin); err != nil {
		t.Fatal(err)
	}
	rec = postForm(f.srv.deleteAccount, "/api/account/delete", v, url.Values{"confirm": {"lead"}}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete after handing over = %d %s", rec.Code, rec.Body.String())
	}
	st, _ := f.acc.Read()
	for _, u := range st.Users {
		if u.Email == "lead@example.com" {
			t.Fatal("account survived deletion")
		}
	}
	if _, on := st.Workspaces[wt.Slug].Members["lead@example.com"]; on {
		t.Fatal("membership survived deletion")
	}
}

func TestTeamPeopleEndpointsRemoveRevokeAndInviteByHandle(t *testing.T) {
	f := newAccountFixture(t)
	wt, err := f.acc.CreateTeam(f.op, "", "Studio", "")
	if err != nil {
		t.Fatal(err)
	}
	joinTeamForTest(t, f.acc, f.op, wt.Slug, "ada@example.com", access.TeamDeveloper, access.InviteOptions{Password: "member-pass-123"})
	if err := f.acc.SetHandle(f.user(t, "ada@example.com"), "ada"); err != nil {
		t.Fatal(err)
	}
	other, err := f.acc.CreateTeam(f.op, "", "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	v := viewer{User: f.op}
	slug := map[string]string{"team": other.Slug}

	rec := postForm(f.srv.inviteTeamMember, "/api/t/other/members/invite", v, url.Values{"email": {"@ada"}, "role": {"pm"}}, slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("invite by handle = %d %s", rec.Code, rec.Body.String())
	}
	rec = postForm(f.srv.inviteTeamMember, "/api/t/other/members/invite", v, url.Values{"email": {"@nobody"}}, slug)
	if rec.Code != http.StatusBadRequest || !strings.Contains(errorOf(t, rec), "@nobody") {
		t.Fatalf("unknown handle = %d %s", rec.Code, rec.Body.String())
	}

	rec = postForm(f.srv.inviteTeamMember, "/api/t/other/members/invite", v, url.Values{"email": {"new@example.com"}}, slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("invite new address = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "inviteLink") {
		t.Fatalf("operator without mail should receive the link: %s", rec.Body.String())
	}

	detail := httptest.NewRecorder()
	dreq := httptest.NewRequest(http.MethodGet, "/api/t/other", nil)
	dreq.SetPathValue("team", other.Slug)
	f.srv.teamDetailPage(detail, dreq, v)
	var tp teamDetailPage
	if err := json.Unmarshal(detail.Body.Bytes(), &tp); err != nil {
		t.Fatalf("detail: %s", detail.Body.String())
	}
	if len(tp.Members) != 1 || len(tp.Invites) != 2 {
		t.Fatalf("pending invitations must not be members: %+v", tp)
	}
	invites := map[string]string{}
	for _, inv := range tp.Invites {
		if !inv.CanCancel || inv.By != f.op.Email || inv.Invite == "" {
			t.Fatalf("sender cannot cancel their invitation: %+v", inv)
		}
		invites[inv.Email] = inv.Invite
	}
	ada := viewer{User: f.user(t, "ada@example.com")}
	state, err := f.acc.Read()
	if err != nil || state.CanSeeTeam(ada.User, other.Slug) {
		t.Fatalf("pending recipient has team access or read failed: %v", err)
	}
	incoming := teamNotifications(state, ada.User, access.NotificationState{})
	if len(incoming) != 1 || incoming[0].Kind != "team-invite" || incoming[0].Invite != invites[ada.User.Email] {
		t.Fatalf("recipient's notifications: %+v", incoming)
	}
	response := url.Values{"action": {"accept"}, "invite": {invites[ada.User.Email]}}
	rec = postForm(f.srv.respondTeamInvite, "/api/t/other/invites/respond", v, response, slug)
	if rec.Code == http.StatusOK {
		t.Fatalf("sender could accept someone else's invitation: %s", rec.Body)
	}
	rec = postForm(f.srv.respondTeamInvite, "/api/t/other/invites/respond", ada, response, slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	notes, err := f.acc.ReadNotifications(v.User.Email)
	state, stateErr := f.acc.Read()
	if err != nil || stateErr != nil || state.TeamRole(ada.User, other.Slug) != access.TeamPM {
		t.Fatalf("accepted membership or receipt missing: %v, %v", err, stateErr)
	}
	sent := teamNotifications(state, v.User, notes)
	if !slices.ContainsFunc(sent, func(n notificationItem) bool { return n.Kind == "team-invite-accepted" && n.Team == other.Slug && !n.Read }) {
		t.Fatalf("sender's notifications: %+v", sent)
	}
	rec = postForm(f.srv.revokeTeamInvite, "/api/t/other/invites/revoke", v, url.Values{"email": {"new@example.com"}, "invite": {invites["new@example.com"]}}, slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body)
	}
	rec = postForm(f.srv.removeTeamMember, "/api/t/other/members/remove", v, url.Values{"email": {"ada@example.com"}}, slug)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove = %d %s", rec.Code, rec.Body.String())
	}
	st, _ := f.acc.Read()
	got := st.Workspaces[other.Slug].Members
	if len(got) != 1 || got["op@example.com"] != access.TeamAdmin {
		t.Fatalf("members after removals = %v", got)
	}
	if st.Workspaces[wt.Slug].Members["ada@example.com"] == "" {
		t.Fatal("removal from one team touched another team")
	}
}
