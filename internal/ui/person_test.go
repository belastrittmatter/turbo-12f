package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// activityWorld is a small factory: ada works in two teams, kim shares one of them with her, zed shares none.
//
//	shop-crew (project shop):  ada, kim
//	vault-crew (project vault): ada
type activityWorld struct {
	accountFixture
	ada, kim, zed viewer
	opv           viewer
	seq           map[string]int
}

func newActivityWorld(t *testing.T) *activityWorld {
	t.Helper()
	w := &activityWorld{accountFixture: newAccountFixture(t), seq: map[string]int{}}
	for _, name := range []string{"ada", "kim", "zed"} {
		email := name + "@example.com"
		w.addUser(t, email)
		if err := w.acc.SetHandle(w.user(t, email), name); err != nil {
			t.Fatal(err)
		}
	}
	shop, err := w.acc.CreateTeam(w.op, "shop-crew", "Shop crew", "")
	if err != nil {
		t.Fatal(err)
	}
	vault, err := w.acc.CreateTeam(w.op, "vault-crew", "Vault crew", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ team, email string }{{shop.Slug, "ada@example.com"}, {shop.Slug, "kim@example.com"}, {vault.Slug, "ada@example.com"}} {
		if _, _, err := w.acc.InviteTeamMember(w.op, m.team, m.email, access.TeamMember, access.InviteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for project, team := range map[string]string{"shop": shop.Slug, "vault": vault.Slug} {
		if _, err := w.srv.Home.DB.Exec(w.srv.ctx(), `INSERT INTO projects (name, repository) VALUES ($1, $2)`, project, "acme/"+project); err != nil {
			t.Fatal(err)
		}
		if err := w.acc.AssignProjectToTeam(w.op, project, team); err != nil {
			t.Fatal(err)
		}
	}
	w.ada, w.kim, w.zed = viewerOf(w.accountFixture, t, "ada@example.com"), viewerOf(w.accountFixture, t, "kim@example.com"), viewerOf(w.accountFixture, t, "zed@example.com")
	w.opv = viewerOf(w.accountFixture, t, "op@example.com")
	return w
}

func (w *activityWorld) conversation(t *testing.T, id, project, title string) {
	t.Helper()
	if _, err := w.srv.Home.DB.Exec(w.srv.ctx(), `INSERT INTO conversations (request_id, project, title) VALUES ($1, $2, $3)`, id, project, title); err != nil {
		t.Fatal(err)
	}
}

// event writes one event of a conversation at a given time, straight into the log.
func (w *activityWorld) event(t *testing.T, id, typ, at string, detail map[string]any) {
	t.Helper()
	w.seq[id]++
	doc, _ := json.Marshal(map[string]any{"type": typ, "detail": detail})
	if _, err := w.srv.Home.DB.Exec(w.srv.ctx(), `INSERT INTO events (stream, seq, prev_hash, hash, line, doc, created_at)
VALUES ($1, $2, '', $3, decode('7b7d', 'hex'), $4::jsonb, $5::timestamptz)`, "request:"+id, w.seq[id], id+typ+at, string(doc), at); err != nil {
		t.Fatal(err)
	}
}

func (w *activityWorld) logLine(t *testing.T, stream, at string, line map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(line)
	if _, err := w.srv.Home.DB.Exec(w.srv.ctx(), `INSERT INTO log_entries (stream, at, line) VALUES ($1, $2::timestamptz, $3::jsonb)`, stream, at, string(raw)); err != nil {
		t.Fatal(err)
	}
}

// populate gives ada 12 things to her name in 2026 and one on the last second of 2025.
func (w *activityWorld) populate(t *testing.T) {
	t.Helper()
	w.conversation(t, "c1", "shop", "Shop checkout")
	w.conversation(t, "c2", "vault", "Vault audit")
	w.conversation(t, "c3", "", "Private notes")
	w.event(t, "c1", "request-opened", "2026-03-10T10:00:00Z", map[string]any{"opened_by": "person:ada@example.com"})
	w.event(t, "c1", "input", "2026-03-10T11:00:00Z", map[string]any{"by": "person:ada@example.com", "text": "hi"})
	w.event(t, "c1", "input", "2026-03-10T11:30:00Z", map[string]any{"by": "person:kim@example.com", "text": "me too"})
	w.event(t, "c1", "input", "2026-03-10T11:40:00Z", map[string]any{"by": "observer", "text": "automated"})
	w.event(t, "c1", "confirmed", "2026-03-11T09:00:00Z", map[string]any{"by": "ada@example.com"})
	w.event(t, "c1", "delivered", "2026-03-12T09:00:00Z", map[string]any{"by": "Ada"})
	w.event(t, "c1", "input", "2026-01-01T00:00:00Z", map[string]any{"by": "person:ada@example.com"})
	w.event(t, "c1", "input", "2025-12-31T23:59:59Z", map[string]any{"by": "person:ada@example.com"})
	w.event(t, "c2", "request-opened", "2026-03-10T09:00:00Z", map[string]any{"opened_by": "person:ada@example.com"})
	w.event(t, "c2", "input", "2026-03-10T12:00:00Z", map[string]any{"by": "person:ada@example.com"})
	w.event(t, "c3", "request-opened", "2026-03-10T08:00:00Z", map[string]any{"opened_by": "person:ada@example.com"})
	w.logLine(t, "board:shop", "2026-03-10T13:00:00Z", map[string]any{"by": "ada@example.com", "action": "created", "issue": "bi_1", "detail": map[string]any{"title": "Gift wrap"}})
	w.logLine(t, "board:shop", "2026-03-13T13:00:00Z", map[string]any{"by": "ada@example.com", "action": "commented", "issue": "bi_1"})
	w.logLine(t, "board:shop", "2026-03-13T14:00:00Z", map[string]any{"by": "ada@example.com", "action": "moved", "issue": "bi_1"})
	w.logLine(t, "board:vault", "2026-03-10T13:30:00Z", map[string]any{"by": "ada@example.com", "action": "created", "issue": "bi_2", "detail": map[string]any{"title": "Rotate keys"}})
	w.logLine(t, "release:shop:signoffs", "2026-03-14T08:00:00Z", map[string]any{"by": "ada@example.com", "request": "c1", "tree": "abc", "at": 1})
}

func (w *activityWorld) activity(t *testing.T, viewer viewer, handle, query string) activityPage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/people/"+handle+"/activity?"+query, nil)
	req.SetPathValue("handle", handle)
	rec := httptest.NewRecorder()
	w.srv.personActivityPage(rec, req, viewer)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity of %s as %s: %d %s", handle, viewer.User.Email, rec.Code, rec.Body.String())
	}
	var page activityPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func dayCount(p activityPage, date string) int {
	for _, d := range p.Days {
		if d.Date == date {
			return d.Count
		}
	}
	return 0
}

func TestAPersonSeesEverythingTheyDidOnTheirOwnProfile(t *testing.T) {
	w := newActivityWorld(t)
	w.populate(t)
	p := w.activity(t, w.ada, "me", "year=2026")
	// 10 Mar: ada opened c1, c2 and c3, answered in c1 and c2, filed a ticket in each board = 7.
	want := map[string]int{"2026-01-01": 1, "2026-03-10": 7, "2026-03-11": 1, "2026-03-12": 1, "2026-03-13": 1, "2026-03-14": 1}
	for date, n := range want {
		if got := dayCount(p, date); got != n {
			t.Errorf("%s: %d, want %d", date, got, n)
		}
	}
	if p.Total != 12 || len(p.Days) != len(want) {
		t.Fatalf("total %d over %d days: %+v", p.Total, len(p.Days), p.Days)
	}
	wantKinds := map[string]int{actConversation: 3, actAnswer: 3, actPlan: 1, actRelease: 1, actTicket: 2, actComment: 1, actSignoff: 1}
	for kind, n := range wantKinds {
		if *p.Kinds.slot(kind) != n {
			t.Errorf("kind %s: %d, want %d", kind, *p.Kinds.slot(kind), n)
		}
	}
	if p.Max != 7 || p.Days[0].Level != 1 || p.Days[1].Level != 4 {
		t.Errorf("max %d, levels %d and %d", p.Max, p.Days[0].Level, p.Days[1].Level)
	}
	// Handle in the URL and "me" are the same person.
	if q := w.activity(t, w.ada, "ada", "year=2026"); q.Total != p.Total {
		t.Errorf("by handle %d, by me %d", q.Total, p.Total)
	}
	// The feed is newest first, and says where each thing happened.
	if len(p.Feed) == 0 || p.Feed[0].Date != "2026-03-14" || p.Feed[0].Kind != actSignoff || p.Feed[0].Title != "Shop checkout" || p.Feed[0].Project != "shop" {
		t.Fatalf("feed head: %+v", p.Feed)
	}
	if !slices.IsSortedFunc(p.Feed, func(a, b activityItem) int { return strings.Compare(b.At, a.At) }) {
		t.Errorf("feed is not newest first: %+v", p.Feed)
	}
}

func TestOthersSeeOnlyActivityInProjectsTheyMayOpen(t *testing.T) {
	w := newActivityWorld(t)
	w.populate(t)
	// kim is on shop-crew only: the shop's work counts, the vault's and the private conversation do not.
	p := w.activity(t, w.kim, "ada", "year=2026")
	if got := dayCount(p, "2026-03-10"); got != 3 {
		t.Errorf("10 Mar as kim: %d, want 3 (opened c1, answered c1, shop ticket)", got)
	}
	if p.Total != 8 {
		t.Errorf("total as kim: %d, want 8", p.Total)
	}
	for _, it := range p.Feed {
		if it.Project == "vault" || it.Title == "Vault audit" || it.Title == "Private notes" || it.Title == "Rotate keys" {
			t.Errorf("kim sees %+v", it)
		}
	}
	// zed shares nothing: an empty heat map, not an error.
	if z := w.activity(t, w.zed, "ada", "year=2026"); z.Total != 0 || len(z.Days) != 0 || len(z.Feed) != 0 {
		t.Errorf("zed sees %+v", z)
	}
	// An Operator can open everything, so everything counts.
	if o := w.activity(t, w.opv, "ada", "year=2026"); o.Total != 12 {
		t.Errorf("operator sees %d, want 12", o.Total)
	}
	// Years offered are those in which the viewer sees something: zed sees none but the current one.
	if z := w.activity(t, w.zed, "ada", ""); len(z.Years) != 1 || z.Years[0] != time.Now().UTC().Year() {
		t.Errorf("zed's years: %v", z.Years)
	}
}

func TestTheYearSwitcherSplitsAtMidnightUTC(t *testing.T) {
	w := newActivityWorld(t)
	w.populate(t)
	if p0 := w.activity(t, w.kim, "ada", "year=0"); p0.Year != 0 || p0.Start != w.activity(t, w.kim, "ada", "").Start {
		t.Errorf("year=0 is the default window: %+v", p0.Start)
	}
	p25 := w.activity(t, w.kim, "ada", "year=2025")
	if p25.Total != 1 || dayCount(p25, "2025-12-31") != 1 || p25.Start != "2025-01-01" || p25.End != "2025-12-31" {
		t.Fatalf("2025: %+v", p25)
	}
	p26 := w.activity(t, w.kim, "ada", "year=2026")
	if dayCount(p26, "2026-01-01") != 1 || dayCount(p26, "2025-12-31") != 0 || p26.Start != "2026-01-01" || p26.End != "2026-12-31" {
		t.Fatalf("2026: %+v", p26)
	}
	if len(p26.Years) < 2 || p26.Years[0] < p26.Years[1] || !slices.Contains(p26.Years, 2025) || !slices.Contains(p26.Years, 2026) {
		t.Errorf("years: %v", p26.Years)
	}
	for _, bad := range []string{"year=abc", "year=1999", "year=-1"} {
		req := httptest.NewRequest(http.MethodGet, "/api/people/ada/activity?"+bad, nil)
		req.SetPathValue("handle", "ada")
		rec := httptest.NewRecorder()
		w.srv.personActivityPage(rec, req, w.kim)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
}

func TestTheDefaultWindowIs52WeeksOfSevenDaysEndingToday(t *testing.T) {
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC) // a Monday
	start, end := activityWindow(now, 0)
	if start.Weekday() != time.Sunday || end.Format(time.DateOnly) != "2026-11-30" {
		t.Fatalf("window %s .. %s", start, end)
	}
	if weeks := int(end.Sub(start).Hours()/24)/7 + 1; weeks != heatWeeks {
		t.Errorf("%d weeks", weeks)
	}
	if start.Format(time.DateOnly) != "2025-12-07" {
		t.Errorf("start %s", start.Format(time.DateOnly))
	}
	rows := []activityRow{
		{Day: "2025-12-06", Kind: actTicket, N: 9}, // the day before the window
		{Day: "2025-12-07", Kind: actTicket, N: 1},
		{Day: "2026-11-30", Kind: actAnswer, N: 3, Last: now},
	}
	page := buildActivity(rows, start, end)
	if page.Total != 4 || page.Max != 3 || len(page.Days) != 2 || page.Days[0].Level != 1 || page.Days[1].Level != 4 {
		t.Errorf("%+v", page)
	}
	if s, e := activityWindow(now, 2024); s.Format(time.DateOnly) != "2024-01-01" || e.Format(time.DateOnly) != "2024-12-31" {
		t.Errorf("2024: %s .. %s", s, e)
	}
}

func TestOneHugeDayDoesNotWashOutTheOthers(t *testing.T) {
	rows := []activityRow{{Day: "2026-03-01", N: 500}}
	for d := 2; d <= 10; d++ {
		rows = append(rows, activityRow{Day: time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), N: d})
	}
	start, end := activityWindow(time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), 0)
	page := buildActivity(rows, start, end)
	levels := map[string]int{}
	for _, d := range page.Days {
		levels[d.Date] = d.Level
	}
	if page.Max != 500 || levels["2026-03-01"] != 4 || levels["2026-03-02"] != 1 || levels["2026-03-06"] < 2 || levels["2026-03-10"] != 4 {
		t.Errorf("max %d, levels %v", page.Max, levels)
	}
}

func TestHeatLevels(t *testing.T) {
	for _, c := range []struct{ count, peak, want int }{{0, 8, 0}, {1, 8, 1}, {2, 8, 1}, {3, 8, 2}, {4, 8, 2}, {5, 8, 3}, {6, 8, 3}, {7, 8, 4}, {8, 8, 4}, {1, 1, 1}, {3, 1, 4}, {5, 0, 0}} {
		if got := heatLevel(c.count, c.peak); got != c.want {
			t.Errorf("heatLevel(%d, %d) = %d, want %d", c.count, c.peak, got, c.want)
		}
	}
}

func TestANameThatTwoAccountsAnswerToCountsForNeither(t *testing.T) {
	st := access.State{Users: []access.User{
		{Email: "ann@a.example", Handle: "sam", GitHubLogin: "annhub"},
		{Email: "sam@b.example"},
		{Email: "bob@c.example", Handle: "bob"},
	}}
	got := activityIdents(st, st.Users[0])
	if !slices.Equal(got, []string{"ann@a.example", "annhub", "ann"}) {
		t.Errorf("ann: %v", got)
	}
	if got := activityIdents(st, st.Users[1]); !slices.Equal(got, []string{"sam@b.example"}) {
		t.Errorf("sam: %v", got)
	}
	if got := activityIdents(st, st.Users[2]); !slices.Equal(got, []string{"bob@c.example", "bob"}) {
		t.Errorf("bob: %v", got)
	}
	if got := activityIdents(st, access.User{Email: "observer@x.example", Handle: "observer"}); slices.Contains(got, "observer") {
		t.Errorf("a generic name was claimed: %v", got)
	}
}

func TestTheTeamHeatMapCountsMembersOnTheTeamsOwnProjects(t *testing.T) {
	w := newActivityWorld(t)
	w.populate(t)
	get := func(v viewer, team, query string) (int, activityPage) {
		req := httptest.NewRequest(http.MethodGet, "/api/t/"+team+"/activity?"+query, nil)
		req.SetPathValue("team", team)
		rec := httptest.NewRecorder()
		w.srv.teamActivityPage(rec, req, v)
		var page activityPage
		_ = json.Unmarshal(rec.Body.Bytes(), &page)
		return rec.Code, page
	}
	// shop-crew: ada's 8 things in the shop (incl. 1 Jan and the signoff) plus kim's answer.
	code, p := get(w.kim, "shop-crew", "year=2026")
	if code != http.StatusOK || p.Total != 9 || dayCount(p, "2026-03-10") != 4 || len(p.Feed) != 0 {
		t.Fatalf("shop-crew: %d %+v", code, p)
	}
	if _, p := get(w.ada, "vault-crew", "year=2026"); p.Total != 3 {
		t.Errorf("vault-crew: %d, want ada's 3 in the vault", p.Total)
	}
	// A team the viewer cannot see does not exist for them.
	if code, _ := get(w.kim, "vault-crew", "year=2026"); code != http.StatusNotFound {
		t.Errorf("vault-crew as kim: %d", code)
	}
}

func personOf(t *testing.T, w *activityWorld, viewer viewer, handle string) (int, personProfile) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/people/"+handle, nil)
	req.SetPathValue("handle", handle)
	rec := httptest.NewRecorder()
	w.srv.personPage(rec, req, viewer)
	var p personProfile
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return rec.Code, p
}

func TestAProfileShowsTeamsAndPinsOnlyToPeopleWhoMayOpenThem(t *testing.T) {
	w := newActivityWorld(t)
	w.populate(t)
	rec := postForm(w.srv.savePublicProfile, "/api/account/public-profile", w.ada, url.Values{"bio": {"  Ships   shops. "}, "pinned": {"vault", "shop", "shop"}}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}

	code, own := personOf(t, w, w.ada, "me")
	if code != http.StatusOK || !own.Self || own.Handle != "ada" || own.Bio != "Ships shops." || len(own.Teams) != 2 || len(own.Pinned) != 2 || own.Email != "ada@example.com" {
		t.Fatalf("own: %d %+v", code, own)
	}
	if !slices.Equal(own.Pinnable, []string{"shop", "vault"}) {
		t.Errorf("pinnable: %v", own.Pinnable)
	}

	_, kimSees := personOf(t, w, w.kim, "ada")
	if kimSees.Self || len(kimSees.Teams) != 1 || kimSees.Teams[0].Slug != "shop-crew" || len(kimSees.Pinned) != 1 || kimSees.Pinned[0].Name != "shop" || kimSees.Pinned[0].Repository != "acme/shop" || kimSees.Pinned[0].Team != "Shop crew" {
		t.Errorf("as kim: %+v", kimSees)
	}
	if kimSees.Email != "ada@example.com" || len(kimSees.Pinnable) != 0 {
		t.Errorf("kim shares a team, so the email is told, and nothing is pinnable: %+v", kimSees)
	}

	_, zedSees := personOf(t, w, w.zed, "ada")
	if len(zedSees.Teams) != 0 || len(zedSees.Pinned) != 0 || zedSees.Email != "" || zedSees.Bio != "Ships shops." {
		t.Errorf("as zed: %+v", zedSees)
	}
	if code, _ := personOf(t, w, w.zed, "nobody"); code != http.StatusNotFound {
		t.Errorf("unknown handle: %d", code)
	}
	if code, _ := personOf(t, w, w.zed, "@ADA"); code != http.StatusOK {
		t.Errorf("a handle is found however it is written: %d", code)
	}
}

func TestSavingAProfileRefusesWhatIsTooLongOrOutOfReach(t *testing.T) {
	w := newActivityWorld(t)
	save := func(v viewer, form url.Values) int {
		return postForm(w.srv.savePublicProfile, "/api/account/public-profile", v, form, nil).Code
	}
	if c := save(w.ada, url.Values{"bio": {strings.Repeat("x", access.MaxBioRunes+1)}}); c != http.StatusBadRequest {
		t.Errorf("long bio: %d", c)
	}
	if c := save(w.ada, url.Values{"bio": {strings.Repeat("é", access.MaxBioRunes)}}); c != http.StatusOK {
		t.Errorf("a bio of exactly the limit, in runes: %d", c)
	}
	if c := save(w.kim, url.Values{"pinned": {"vault"}}); c != http.StatusBadRequest {
		t.Errorf("kim cannot open the vault, so cannot pin it: %d", c)
	}
	if c := save(w.ada, url.Values{"pinned": {"shop", "vault", "a", "b", "c", "d", "e"}}); c != http.StatusBadRequest {
		t.Errorf("seven pins: %d", c)
	}
	if c := save(w.ada, url.Values{"pinned": {"ghost"}}); c != http.StatusBadRequest {
		t.Errorf("a project that does not exist: %d", c)
	}
	// Losing access takes a pin off other people's view of the page.
	if c := save(w.ada, url.Values{"pinned": {"vault"}}); c != http.StatusOK {
		t.Fatalf("pin: %d", c)
	}
	if err := w.acc.AssignProjectToTeam(w.op, "vault", "shop-crew"); err != nil {
		t.Fatal(err)
	}
	if _, kimSees := personOf(t, w, w.kim, "ada"); len(kimSees.Pinned) != 1 {
		t.Errorf("vault joined shop-crew, kim may open it now: %+v", kimSees.Pinned)
	}
}
