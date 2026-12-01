package access

import (
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
)

func TestAPersonWithNoTeamStartsAProjectInAPersonalTeam(t *testing.T) {
	s, op := newAccountStore(t)
	kim := addPasswordless(t, s, op, "kim@example.com")
	wt, err := s.ClaimProject(kim, "kims-shop", "")
	if err != nil || wt.Name != "kim's workspace" || wt.Members[kim.Email] != TeamOwner {
		t.Fatalf("claim = %+v err = %v", wt, err)
	}
	st := mustRead(t, s)
	if lvl, ok := st.Level(kim, "kims-shop"); !ok || lvl != Editor || st.RoleIn(kim, "kims-shop") != TeamOwner {
		t.Fatalf("kim on their project: level %q %v role %q", lvl, ok, st.RoleIn(kim, "kims-shop"))
	}
	// The next project goes to the same team, and asking again is harmless.
	if again, err := s.ClaimProject(kim, "kims-blog", ""); err != nil || again.Slug != wt.Slug {
		t.Fatalf("second claim = %+v err = %v", again, err)
	}
	if _, err := s.ClaimProject(kim, "kims-shop", ""); err != nil {
		t.Fatalf("claiming again: %v", err)
	}
	if got := len(mustRead(t, s).Workspaces); got != 1 {
		t.Fatalf("%d teams, want one personal team", got)
	}
}

func TestAProjectGoesOnlyIntoATeamTheirBuilderIsOnAndNeverStealsAnotherTeamsProject(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	if _, err := s.ClaimProject(kim, "x", "bakery"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a stranger put a project into someone's team: %v", err)
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, TeamViewer, InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimProject(kim, "x", "bakery"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a viewer put a project into the team: %v", err)
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, TeamMember, InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if wt, err := s.ClaimProject(kim, "bread", "bakery"); err != nil || wt.Slug != "bakery" {
		t.Fatalf("a member claims for their team: %+v %v", wt, err)
	}
	// "loaf" belongs to bakery already; someone outside it cannot take the name into their own team.
	if _, err := s.ClaimProject(lee, "loaf", ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("lee took bakery's project: %v", err)
	}
	if lvl, ok := mustRead(t, s).Level(lee, "loaf"); ok {
		t.Fatalf("lee got level %q on bakery's project", lvl)
	}
}

func TestAnOperatorsNewProjectBelongsToATeamToo(t *testing.T) {
	s, op := newAccountStore(t)
	wt, err := s.ClaimProject(op, "time-planner", "")
	if err != nil || wt.Slug == "" || wt.Members[op.Email] != TeamOwner {
		t.Fatalf("claim = %+v err = %v", wt, err)
	}
	st := mustRead(t, s)
	if got, ok := st.TeamOfProject("time-planner"); !ok || got.Slug != wt.Slug {
		t.Fatalf("the project is in %+v (%v), want the Operator's personal team %s", got, ok, wt.Slug)
	}

	// With a team of their own, the Operator's next project goes there, or into the team they name.
	bakery, err := s.CreateTeam(op, "bakery", "Bakery", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.ClaimProject(op, "bread", "bakery"); err != nil || got.Slug != bakery.Slug {
		t.Fatalf("named team: %+v %v", got, err)
	}
	if got, err := s.ClaimProject(op, "cake", ""); err != nil || got.Slug != wt.Slug {
		t.Fatalf("earliest team: %+v %v, want %s", got, err, wt.Slug)
	}
}

func projectsInTeams(t *testing.T, s Store) string {
	t.Helper()
	res, err := s.DB.Query(bg(), `SELECT coalesce(json_agg(x ORDER BY x), '[]'::json)::text FROM (
		SELECT 'ws:' || w.name || ':' || w.doc::text AS x FROM workspaces w
		UNION ALL SELECT 'member:' || slug || ':' || email || ':' || role FROM workspace_members
		UNION ALL SELECT 'project:' || slug || ':' || project FROM workspace_projects
		UNION ALL SELECT 'rev:' || rev FROM access_head) y`)
	if err != nil {
		t.Fatal(err)
	}
	var out string
	if err := res.Row(0).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheMigrationMovesProjectsInNoTeamIntoTheirCreatorsTeamAndRunsOnce(t *testing.T) {
	s, op := newAccountStore(t)
	lee := addPasswordless(t, s, op, "lee@example.com")
	if err := s.SetHandle(lee, "Lee"); err != nil {
		t.Fatal(err)
	}
	addPasswordless(t, s, op, "kim@example.com")
	for _, w := range []struct {
		by   User
		slug string
		made int
	}{{lee, "cafe", 200}, {lee, "bakery", 100}} {
		if _, err := s.CreateTeam(w.by, w.slug, w.slug, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec(bg(), `UPDATE workspaces SET doc = jsonb_set(doc, '{created}', to_jsonb($2::int)) WHERE name = $1`, w.slug, w.made); err != nil {
			t.Fatal(err)
		}
	}
	// "loaf" is in a team already and is not touched, whoever made it.
	if err := s.AssignProjectToTeam(op, "loaf", "cafe"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ name, by string }{
		{"time-planner-team", "op@example.com"},
		{"personal-time-planner-team", "OP@example.com "},
		{"loaf", "lee@example.com"},
		{"scones", "lee@example.com"},
		{"kims-shop", "kim@example.com"},
		{"orphan", ""},
		{"stranger", "nobody@example.com"},
	} {
		if _, err := s.DB.Exec(bg(), `INSERT INTO projects (name, connected_by) VALUES ($1, $2)`, p.name, p.by); err != nil {
			t.Fatal(err)
		}
	}

	all, err := schema.All()
	if err != nil {
		t.Fatal(err)
	}
	var sql string
	for _, m := range all {
		if m.Name == "projects_in_teams" {
			sql = m.SQL
		}
	}
	if sql == "" {
		t.Fatal("no projects_in_teams migration")
	}
	run := func() {
		t.Helper()
		if _, err := s.DB.Exec(bg(), "DO $x$\nBEGIN\n"+sql+"\nEND\n$x$"); err != nil {
			t.Fatal(err)
		}
	}

	run()
	st := mustRead(t, s)
	teamOf := func(project string) string {
		wt, ok := st.TeamOfProject(project)
		if !ok {
			return ""
		}
		return wt.Slug
	}
	personal := teamOf("time-planner-team")
	if personal == "" || personal != teamOf("personal-time-planner-team") {
		t.Fatalf("the Operator's projects are in %q and %q, want one personal team", personal, teamOf("personal-time-planner-team"))
	}
	if wt := st.Workspaces[personal]; wt.Name != "op's workspace" || wt.Members[op.Email] != TeamOwner || wt.CreatedBy != op.Email {
		t.Fatalf("personal team = %+v", wt)
	}
	for project, want := range map[string]string{"loaf": "cafe", "scones": "bakery", "orphan": "", "stranger": ""} {
		if got := teamOf(project); got != want {
			t.Errorf("%s is in %q, want %q", project, got, want)
		}
	}
	if kim := teamOf("kims-shop"); kim == "" || kim == personal || st.Workspaces[kim].Name != "kim's workspace" {
		t.Fatalf("kim's project is in %q", kim)
	}
	if lvl, ok := st.Level(userOf(t, s, "kim@example.com"), "kims-shop"); !ok || lvl != Editor {
		t.Fatalf("kim on their project: %q %v", lvl, ok)
	}

	after := projectsInTeams(t, s)
	run()
	if again := projectsInTeams(t, s); again != after {
		t.Fatalf("a second run changed teams:\nbefore %s\nafter  %s", after, again)
	}
}
