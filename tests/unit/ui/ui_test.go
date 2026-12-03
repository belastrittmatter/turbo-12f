package ui_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

const base = "http://t12.test"

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

const (
	bakeryReq  = "r-20261122-100000-aaaa"
	floristReq = "r-20261122-100000-bbbb"
)

type app struct {
	t      *testing.T
	srv    http.Handler
	acc    access.Store
	home   record.Home
	log    *syncLog
	clk    *clock
	calls  string
	origin string
}

type syncLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *syncLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *syncLog) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Len()
}

func newApp(t *testing.T, with ...func(*ui.Server)) *app {
	t.Helper()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	for id, p := range map[string][2]string{bakeryReq: {"bakery-blog", "Bakery blog: reader comments"}, floristReq: {"florist", "Florist shop: wedding orders"}} {
		repo := filepath.Join(t.TempDir(), p[0])
		if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
			t.Fatal(err)
		}
		if p[0] == "bakery-blog" {
			cat, err := project.Embedded("web-blog")
			if err != nil {
				t.Fatal(err)
			}
			if err := project.Write(repo, cat.NewProject(p[0]), project.DefaultPreferences()); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "project"}, {"branch", "staging"}} {
				cmd := exec.Command("git", args...)
				cmd.Dir = repo
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
		} else if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"`+p[0]+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Create(id, map[string]any{"title": p[1]}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "t12")
	if err := exefile.Write(fake, []byte("#!/bin/sh\nprintf '%s %s %s %s\\n' \"$T12_HARNESS\" \"$T12_MODEL\" \"$T12_THINKING\" \"${SSH_CONNECTION:-no-ssh}\" >> '"+calls+".env'\nfor a in \"$@\"; do printf '%s|' \"$a\"; done >> '"+calls+"'\necho >> '"+calls+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)}
	acc := access.Store{DB: h.DB, Now: clk.now}
	log := &syncLog{}
	server := &ui.Server{Home: h, Access: acc, BaseURL: base, Log: log, T12: fake, PersonalGitHubViaHooks: true}
	for _, set := range with {
		set(server)
	}
	srv := server.Handler()
	return &app{t: t, srv: srv, acc: acc, home: h, log: log, clk: clk, calls: calls, origin: base}
}

// raw sends exactly the headers it is given: tests of what the server refuses build their request with it.
func (a *app) raw(method, path string, form url.Values, session string, header map[string]string) *httptest.ResponseRecorder {
	a.t.Helper()
	req := httptest.NewRequest(method, a.origin+path, strings.NewReader(form.Encode()))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	a.srv.ServeHTTP(rec, req)
	return rec
}

// do is a browser of this app: a POST names the app as its origin and carries the session's CSRF token.
func (a *app) do(method, path string, form url.Values, session string) *httptest.ResponseRecorder {
	a.t.Helper()
	header := map[string]string{}
	if method == http.MethodPost {
		header["Origin"] = a.origin
		if session != "" {
			header["X-CSRF-Token"] = a.csrf(session)
		}
	}
	return a.raw(method, path, form, session, header)
}

func (a *app) get(path, session string) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.do(http.MethodGet, path, nil, session)
}

func (a *app) post(path string, form url.Values, session string) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.do(http.MethodPost, path, form, session)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type %q, status %d, body %s", ct, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v in %s", err, rec.Body.String())
	}
	return v
}

type errorBody struct{ Error string }

func (a *app) csrf(session string) string {
	a.t.Helper()
	s := decode[struct {
		SignedIn bool
		CSRF     string
	}](a.t, a.raw(http.MethodGet, "/api/session", nil, session, nil))
	if !s.SignedIn || s.CSRF == "" {
		a.t.Fatal("no csrf token for the session")
	}
	return s.CSRF
}

func (a *app) signIn(token, email string) string {
	a.t.Helper()
	rec := a.post("/api/link", url.Values{"t": {token}, "email": {email}}, "")
	for _, c := range rec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" {
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				a.t.Fatalf("session cookie %+v: want HttpOnly and SameSite=Lax", c)
			}
			a.connectFake(c.Value)
			return c.Value
		}
	}
	a.t.Fatalf("redeem gave no session: %d %s", rec.Code, rec.Body.String())
	return ""
}

var linkRe = regexp.MustCompile(`/link\?t=([A-Za-z0-9_-]+)`)

// operator signs the first account in: the bootstrap link, as the Operator.
func (a *app) operator() string {
	a.t.Helper()
	boot, err := a.acc.Bootstrap()
	if err != nil {
		a.t.Fatal(err)
	}
	return a.signIn(boot, "lan@example.com")
}

// member is an account the Operator invites onto project at level, signed in through its mailed link.
func (a *app) member(op, email, project, level string) string {
	a.t.Helper()
	a.ensureTeam(op, project)
	before := a.log.Len()
	rec := a.post("/api/access/invite", url.Values{"email": {email}, "project": {project}, "level": {level}}, op)
	if rec.Code != http.StatusOK {
		a.t.Fatalf("invite %s: %d %s", email, rec.Code, rec.Body.String())
	}
	m := linkRe.FindStringSubmatch(a.log.String()[before:])
	if m == nil {
		a.t.Fatalf("no link for %s in %q", email, a.log.String()[before:])
	}
	return a.signIn(m[1], "")
}

// ensureTeam puts a project in a team its Operator administers. The Operator flag grants nothing inside a team, so once
// a project has people the Operator must be a member of its team to keep acting on it.
func (a *app) ensureTeam(session, project string) {
	a.t.Helper()
	u, ok, err := a.acc.User(session)
	if err != nil || !ok {
		a.t.Fatalf("no account behind session: %v %v", ok, err)
	}
	st, err := a.acc.Read()
	if err != nil {
		a.t.Fatal(err)
	}
	if _, in := st.TeamOfProject(project); in {
		return
	}
	wt, err := a.acc.CreateTeam(u, "", "Team of "+project, "")
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.acc.AssignProjectToTeam(u, project, wt.Slug); err != nil {
		a.t.Fatal(err)
	}
}

// admin is a team admin of the project's team: the one role besides Operator-on-unclaimed that manages people.
func (a *app) admin(op, email, project string) string {
	a.t.Helper()
	session := a.member(op, email, project, "developer")
	u, _, err := a.acc.User(op)
	if err != nil {
		a.t.Fatal(err)
	}
	st, err := a.acc.Read()
	if err != nil {
		a.t.Fatal(err)
	}
	wt, ok := st.TeamOfProject(project)
	if !ok {
		a.t.Fatalf("%s has no team", project)
	}
	_, invite, err := a.acc.InviteTeamMember(u, wt.Slug, email, "admin", access.InviteOptions{})
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.acc.RespondToTeamInvite(access.User{Email: email}, wt.Slug, invite.ID, true); err != nil {
		a.t.Fatal(err)
	}
	return session
}

type homePayload struct {
	Requests []struct{ ID, Title, Project, Now string }
	Projects []string
	Seen     []string
	Inbox    []struct{ Request, Title, What string }
	Testing  []string
}

func (h homePayload) ids() []string {
	var out []string
	for _, r := range h.Requests {
		out = append(out, r.ID)
	}
	return out
}

type taskPayload struct{ Lane, Title, State, Reason string }

type requestPayload struct {
	ID, Project string
	Access      struct{ Editor, Acceptor, Run bool }
	Detailed    bool
	Busy        bool
	Failed      string
	Title, Now  string
	State       string
	Steps       []string
	Lanes       []struct {
		Lane, Title, State, Reason string
		Cells                      []string
	}
	Spend struct {
		Tokens  int
		USD     float64
		Seconds float64
	}
	ExtraTries   int
	OpenFindings []struct{ Lane, Role, Message string }
	Recent       []struct {
		Seq        int
		Type, Text string
	}
	Bound    bool
	Building bool
	Preview  struct {
		Running            bool
		URL, Other, Failed string
	}
}

func TestAMemberSeesOnlyTheirTeamsProjectAndNothingOfAnother(t *testing.T) {
	a := newApp(t)
	if rec := a.get("/api/home", ""); rec.Code != http.StatusUnauthorized || decode[errorBody](t, rec).Error != "sign in" {
		t.Fatalf("signed out: %d %s", rec.Code, rec.Body.String())
	}
	if s := decode[struct{ SignedIn, Mail bool }](t, a.get("/api/session", "")); s.SignedIn || s.Mail {
		t.Fatalf("signed-out session: %+v", s)
	}
	boot, err := a.acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	op := a.signIn(boot, "Lan@Example.com")
	if again := a.post("/api/link", url.Values{"t": {boot}, "email": {"mallory@example.com"}}, ""); again.Code != http.StatusBadRequest || decode[errorBody](t, again).Error == "" {
		t.Fatalf("a used link signed in again: %d", again.Code)
	}
	if s := decode[struct {
		SignedIn, Operator bool
		Email              string
	}](t, a.get("/api/session", op)); !s.SignedIn || !s.Operator || s.Email != "lan@example.com" {
		t.Fatalf("the Operator's session: %+v", s)
	}
	home := decode[homePayload](t, a.get("/api/home", op))
	if len(home.Requests) != 2 || home.Requests[0].ID != floristReq || home.Requests[1].Title != "Bakery blog: reader comments" {
		t.Fatalf("the Operator's home: %+v", home)
	}

	rec := a.post("/api/access/invite", url.Values{"email": {"baker@example.com"}, "project": {"bakery-blog"}, "level": {"pm"}}, op)
	if notice := decode[struct {
		Ok     bool
		Notice string
	}](t, rec); rec.Code != http.StatusOK || !notice.Ok || notice.Notice != "Invited baker@example.com to bakery-blog as pm." {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	m := linkRe.FindStringSubmatch(a.log.String())
	if m == nil || !strings.Contains(a.log.String(), "no SMTP set up; give baker@example.com this link") {
		t.Fatalf("no invite link for the Operator to pass on: %q", a.log.String())
	}
	if page := a.get("/link?t="+m[1], ""); strings.Contains(page.Header().Get("Set-Cookie"), ui.CookieName) {
		t.Fatal("opening the link (as a mail scanner would) used it")
	}
	member := a.signIn(m[1], "")
	home = decode[homePayload](t, a.get("/api/home", member))
	if ids := home.ids(); len(ids) != 1 || ids[0] != bakeryReq || len(home.Projects) != 0 || len(home.Seen) != 1 || home.Seen[0] != "bakery-blog" {
		t.Fatalf("the Member's home shows another project or misses theirs: %+v", home)
	}
	if rec := a.get("/api/access", member); rec.Code != http.StatusNotFound {
		t.Errorf("a Member opened the access page: %d", rec.Code)
	}
	if rec := a.post("/api/access/invite", url.Values{"email": {"x@example.com"}, "project": {"florist"}, "level": {"developer"}}, member); rec.Code != http.StatusForbidden {
		t.Errorf("a Member invited someone: %d", rec.Code)
	}
}

func TestTheAccessPageAndItsActionsAreForOperators(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.member(op, "ed@example.com", "bakery-blog", "developer")

	page := decode[struct {
		Users []struct {
			Email    string
			Operator bool
		}
		Teams []struct {
			Project string
			Members []struct{ Email, Level string }
		}
	}](t, a.get("/api/access", op))
	if len(page.Users) != 2 || page.Users[0].Email != "ed@example.com" || page.Users[0].Operator || !page.Users[1].Operator ||
		len(page.Teams) != 1 || page.Teams[0].Project != "bakery-blog" || page.Teams[0].Members[0].Level != "developer" {
		t.Fatalf("access page: %+v", page)
	}
	notice := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return decode[struct{ Notice string }](t, rec).Notice
	}
	if n := notice(a.post("/api/access/level", url.Values{"email": {"ed@example.com"}, "project": {"bakery-blog"}, "level": {"pm"}}, op)); n != "ed@example.com is now pm on bakery-blog." {
		t.Errorf("level notice %q", n)
	}
	if n := notice(a.post("/api/access/level", url.Values{"email": {"ed@example.com"}, "project": {"bakery-blog"}, "level": {""}}, op)); n != "ed@example.com is off the bakery-blog team." {
		t.Errorf("removal notice %q", n)
	}
	if n := notice(a.post("/api/access/operator", url.Values{"email": {"ed@example.com"}, "operator": {"1"}}, op)); n != "ed@example.com is now an Operator." {
		t.Errorf("operator notice %q", n)
	}
	if n := notice(a.post("/api/access/operator", url.Values{"email": {"ed@example.com"}, "operator": {"0"}}, op)); n != "ed@example.com is a Member again." {
		t.Errorf("member notice %q", n)
	}
	if n := notice(a.post("/api/access/transfer", url.Values{"email": {"ed@example.com"}}, op)); n != "You handed the Operator role to ed@example.com." {
		t.Errorf("transfer notice %q", n)
	}
	if rec := a.post("/api/access/invite", url.Values{"email": {"not an address"}, "project": {"bakery-blog"}, "level": {"pm"}}, a.signInAs(t, "ed@example.com")); rec.Code != http.StatusBadRequest ||
		decode[errorBody](t, rec).Error == "" {
		t.Errorf("a bad address: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/access/invite", url.Values{"email": {"x@example.com"}, "project": {"bakery-blog"}, "level": {"pm"}}, op); rec.Code != http.StatusForbidden {
		t.Errorf("a former Operator invited: %d", rec.Code)
	}
}

// signInAs mails a fresh link to an existing account and signs in with it.
// t12 actions run in the background, one per request at a time: callsAfter waits for want calls and for the page
// at path to stop being busy.
func (a *app) callsAfter(want int, session, path string) []string {
	a.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var lines []string
	for {
		raw, _ := os.ReadFile(a.calls)
		// The fake writes a call one argument at a time; a call is complete at its newline.
		done := string(raw)
		if i := strings.LastIndexByte(done, '\n'); i >= 0 {
			done = done[:i]
		} else {
			done = ""
		}
		lines = strings.Split(done, "\n")
		if done != "" && len(lines) >= want {
			break
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("t12 was not called %d times", want)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for strings.Contains(a.get(path, session).Body.String(), `"busy":true`) {
		if time.Now().After(deadline) {
			a.t.Fatalf("%s is still busy", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return lines
}

type decisionPayload struct {
	ID, Question              string
	Options                   []string
	Choice                    string
	Reason, By                string
	DecidedForYou, Changeable bool
}

func TestAViewerReadsAndAnEditorsAnswerReachesTheFactoryUnderTheirName(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer, editor := a.member(op, "viewer@example.com", "bakery-blog", "client"), a.member(op, "editor@example.com", "bakery-blog", "developer")
	if _, err := a.home.WriteDecision(record.Decision{Request: bakeryReq, Kind: "decided-for-you", Question: "Who sees a new comment?", Options: []string{"everyone", "Lan first"},
		Choice: "Lan first", Reason: "<script>alert(1)</script> moderation stops spam", By: "factory:context-creator", DecidedForYou: true}); err != nil {
		t.Fatal(err)
	}

	conv := a.get("/api/r/"+bakeryReq+"/conversation", viewer)
	if c := decode[struct {
		Access    struct{ Editor, Acceptor bool }
		Messages  []struct{ From, Text, Writer string }
		NeedsName bool
	}](t, conv); conv.Code != http.StatusOK || c.Access.Editor || c.Access.Acceptor {
		t.Fatalf("the Viewer's conversation: %d %s", conv.Code, conv.Body.String())
	}
	if rec := a.post("/api/r/"+bakeryReq+"/answer", url.Values{"text": {"hi"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer answered: %d", rec.Code)
	}
	if rec := a.get("/api/r/"+floristReq, viewer); rec.Code != http.StatusNotFound {
		t.Errorf("another project's request: %d", rec.Code)
	}
	plain := decode[requestPayload](t, a.get("/api/r/"+bakeryReq, viewer))
	detailed := decode[requestPayload](t, a.get("/api/r/"+bakeryReq+"?view=detailed", viewer))
	if plain.ID != bakeryReq || plain.Project != "bakery-blog" || plain.Detailed || !detailed.Detailed || plain.Title != "Bakery blog: reader comments" ||
		plain.Now == "" || plain.State != "asking" || len(plain.Steps) != 11 || plain.Lanes == nil || plain.OpenFindings == nil || plain.Recent == nil || plain.Access.Editor {
		t.Errorf("plain and detailed request pages:\n%+v\n---\n%+v", plain, detailed)
	}
	decisions := decode[struct{ Decisions []decisionPayload }](t, a.get("/api/r/"+bakeryReq+"/decisions", viewer))
	if len(decisions.Decisions) != 1 || decisions.Decisions[0].Choice != "Lan first" || decisions.Decisions[0].Reason != "<script>alert(1)</script> moderation stops spam" ||
		!decisions.Decisions[0].DecidedForYou || len(decisions.Decisions[0].Options) != 2 {
		t.Errorf("decisions page: %+v", decisions)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/change", url.Values{"decision": {decisions.Decisions[0].ID}, "to": {"everyone"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("the Viewer, who does not accept this request, changed a choice: %d", rec.Code)
	}

	if ed := decode[struct{ Access struct{ Editor bool } }](t, a.get("/api/r/"+bakeryReq+"/conversation", editor)); !ed.Access.Editor {
		t.Fatal("the Editor cannot write in the conversation")
	}
	if rec := a.post("/api/r/"+bakeryReq+"/answer", url.Values{"text": {"Moderate every comment"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(1, editor, "/api/r/"+bakeryReq+"/conversation")
	if rec := a.post("/api/r/"+bakeryReq+"/answer", url.Values{"decide": {"1"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("decide for me: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(2, editor, "/api/r/"+bakeryReq+"/conversation")
	want := "ask|--home|" + a.home.Dir + "|--request|" + bakeryReq + "|--by|editor@example.com|--answer|"
	if calls[0] != want+"Moderate every comment|" || calls[1] != want+"Decide for me.|" {
		t.Fatalf("actions handed to t12:\n%s\nwant them by editor@example.com", strings.Join(calls, "\n"))
	}
	if rec := a.post("/api/r/"+bakeryReq+"/answer", url.Values{"text": {"  "}}, editor); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != "write an answer first" {
		t.Errorf("an empty answer: %d %s", rec.Code, rec.Body.String())
	}
}

func TestConversationPageReportsCanDecideAndHasSuggestions(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	type convFlags struct {
		CanDecide      bool
		HasSuggestions bool
	}
	for _, tc := range []struct {
		name           string
		stateJSON      string
		wantDecide     bool
		wantSuggestion bool
	}{
		{
			name:           "delegable open point",
			stateJSON:      `{"version":1,"project_type":"web-app","turns":1,"must_haves":{"goal":{"text":"g","quote":"q"},"users":{"text":"u","quote":"q"},"pages":{"text":"p","quote":"q"},"core_journey":{"text":"c","quote":"q"},"look":{"text":"l","quote":"q"},"out_of_scope":{"text":"o","quote":"q"}},"questions":[{"must_have":"open_point","text":"Max items?","recommended":"50 items"}],"messages":[],"draft":{"id":"c1","title":"t","why":""}}`,
			wantDecide:     true,
			wantSuggestion: true,
		},
		{
			name:           "suggested non-delegable must-haves only",
			stateJSON:      `{"version":1,"project_type":"web-app","turns":1,"must_haves":{"goal":{"text":"g","quote":"q"},"pages":{"text":"p","quote":"q"},"core_journey":{"text":"c","quote":"q"},"look":{"text":"l","quote":"q"}},"questions":[{"must_have":"users","text":"Who uses it?","recommended":"Solo builders"},{"must_have":"out_of_scope","text":"What is out?","recommended":"No billing"}],"messages":[],"draft":{"id":"c1","title":"t","why":""}}`,
			wantDecide:     false,
			wantSuggestion: true,
		},
		{
			name:           "unsuggested non-delegable must-haves only",
			stateJSON:      `{"version":1,"project_type":"web-app","turns":1,"must_haves":{"goal":{"text":"g","quote":"q"},"pages":{"text":"p","quote":"q"},"core_journey":{"text":"c","quote":"q"},"look":{"text":"l","quote":"q"}},"questions":[{"must_have":"users","text":"Who uses it?"}],"messages":[],"draft":{"id":"c1","title":"t","why":""}}`,
			wantDecide:     false,
			wantSuggestion: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			putState(t, a.home, bakeryReq, []byte(tc.stateJSON))
			got := decode[convFlags](t, a.get("/api/r/"+bakeryReq+"/conversation", op))
			if got.CanDecide != tc.wantDecide || got.HasSuggestions != tc.wantSuggestion {
				t.Fatalf("got %+v, want canDecide=%v hasSuggestions=%v", got, tc.wantDecide, tc.wantSuggestion)
			}
		})
	}
}

func TestTheConversationNamesWhoWroteAndWhatTheAcceptorStillMustSay(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	conv := decode[struct {
		Access   struct{ Editor, Acceptor bool }
		Messages []struct{ From, Text, Writer string }
		Pending  bool
		Gate     struct {
			Open   bool
			Reason string
		}
		Confirmed string
		Plain     *string
		NeedsName bool
		Draft     *string
		Busy      bool
	}](t, a.get("/api/r/"+req+"/conversation", op))
	if !conv.Access.Acceptor || !conv.NeedsName || conv.Plain != nil || conv.Draft != nil || conv.Messages == nil || conv.Confirmed != "" {
		t.Fatalf("a new request's conversation: %+v", conv)
	}
	if rec := a.post("/api/r/"+req+"/confirm", url.Values{"name": {"Bad Name"}}, op); rec.Code != http.StatusConflict ||
		!strings.Contains(decode[errorBody](t, rec).Error, "lower-case letters") {
		t.Errorf("a bad project name: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/confirm", url.Values{"name": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/r/"+req+"/conversation")
	if !strings.HasPrefix(calls[0], "confirm|--home|"+a.home.Dir+"|--request|"+req+"|--acceptor|lan@example.com|--project-dir|") || !strings.HasSuffix(calls[0], "/bakery-blog|--name|bakery-blog|") {
		t.Fatalf("confirm handed to t12: %s", calls[0])
	}
}

func TestTheEvidenceViewsFollowTheirAudienceAndTheScorecardWritesNothing(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "pm")
	for _, path := range []string{"/report", "/report?view=detailed", "/acceptance", "/acceptance?view=detailed", "/trace"} {
		if rec := a.get("/api/r/"+bakeryReq+path, viewer); rec.Code != http.StatusOK {
			t.Errorf("the Viewer's %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	type reportPayload struct {
		Asked  []string
		Tasks  []any
		Chosen []any
		Checks []any
		Detail *struct {
			NeedsOk, RoleResults, NotDoneByRole, CostPerRole, Lanes []any
		}
		CatchRate *float64
		Cost      struct{ Tokens, ExtraTries int }
	}
	if doc := decode[reportPayload](t, a.get("/api/r/"+bakeryReq+"/report", viewer)); doc.Asked == nil || doc.Tasks == nil || doc.Chosen == nil || doc.Checks == nil || doc.Detail != nil {
		t.Errorf("plain report payload: %+v", doc)
	}
	if doc := decode[reportPayload](t, a.get("/api/r/"+bakeryReq+"/report?view=detailed", viewer)); doc.Detail == nil || doc.Detail.NeedsOk == nil || doc.Detail.RoleResults == nil ||
		doc.Detail.NotDoneByRole == nil || doc.Detail.CostPerRole == nil || doc.Detail.Lanes == nil {
		t.Errorf("detailed report payload: %+v", doc)
	}
	if acc := decode[struct{ Rows []any }](t, a.get("/api/r/"+bakeryReq+"/acceptance", viewer)); acc.Rows == nil {
		t.Error("acceptance rows are null, not a list")
	}
	if rec := a.get("/api/r/"+bakeryReq+"/quality", viewer); rec.Code != http.StatusNotFound {
		t.Errorf("the Viewer's Quality: %d", rec.Code)
	}
	if rec := a.get("/api/scorecard", viewer); rec.Code != http.StatusNotFound {
		t.Errorf("the Viewer's Scorecard: %d", rec.Code)
	}
	before, _ := a.home.Events(bakeryReq)
	for _, path := range []string{"/api/scorecard", "/api/scorecard?view=detailed&days=7", "/api/r/" + bakeryReq + "/quality"} {
		rec := a.get(path, op)
		if rec.Code != http.StatusOK {
			t.Errorf("the Operator's %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	card := decode[struct {
		Days     int
		Detailed bool
		Requests int
		Roles    []any
		ByDay    []struct {
			Date     string
			Requests int
		}
		Escalated, Outcomes, Proposals []any
	}](t, a.get("/api/scorecard?view=detailed&days=7", op))
	if card.Days != 7 || !card.Detailed || card.Roles == nil || card.Escalated == nil || card.Outcomes == nil || card.Proposals == nil || len(card.ByDay) < 7 || len(card.ByDay) > 8 {
		t.Errorf("scorecard payload: %+v", card)
	}
	if q := decode[struct {
		Escaped, Roles, ReworkByStep, OpenFindings []any
		FindingsBySeverity                         struct{ Blocking, ShouldFix, Note int }
		ExtraTries                                 struct{ Used, Free int }
		Title                                      string
	}](t, a.get("/api/r/"+bakeryReq+"/quality?view=detailed", op)); q.Escaped == nil || q.Roles == nil || q.ReworkByStep == nil || q.OpenFindings == nil || q.Title == "" {
		t.Errorf("quality payload: %+v", q)
	}
	after, _ := a.home.Events(bakeryReq)
	if _, err := os.Stat(filepath.Join(a.home.Dir, "proposals")); !os.IsNotExist(err) || len(after) != len(before) {
		t.Fatalf("opening the Scorecard wrote: proposals dir %v, events %d -> %d", err, len(before), len(after))
	}
}

type prefField struct {
	Key, File, Kind, Help string
	Min, Max              int
	Safety                bool
	Value                 string
	Set                   bool
}

type prefsPayload struct {
	Project      string
	Detailed     bool
	Busy         bool
	Failed       string
	Fields       []prefField
	Fixed        []string
	Waiting      []struct{ Name, Key, Value, By, Why string }
	SoleOperator bool
	EditableFile string
}

func (p prefsPayload) field(key string) (prefField, bool) {
	for _, f := range p.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return prefField{}, false
}

func (p prefsPayload) has(key string) bool {
	_, ok := p.field(key)
	return ok
}

func TestPreferencesAreReadByTheTeamAndChangedByOperatorsThroughConfigSet(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer, outsider := a.member(op, "viewer@example.com", "bakery-blog", "pm"), a.member(op, "florist@example.com", "florist", "developer")

	page := a.get("/api/p/bakery-blog/preferences", viewer)
	plain := decode[prefsPayload](t, page)
	if page.Code != http.StatusOK || plain.Project != "bakery-blog" || !plain.has("tools.docs") || !plain.has("autonomy.level") || !plain.has("budgets.diff_cap_lines") || !plain.has("qc.unit_timeout_s") || !plain.has("roles.default.thinking") || plain.has("commands.unit") || plain.EditableFile != ".t12/preferences.json" ||
		plain.Fixed == nil || plain.Waiting == nil {
		t.Fatalf("the Viewer's preferences: %d\n%s", page.Code, page.Body.String())
	}
	diffCapField, ok := plain.field("budgets.diff_cap_lines")
	if !ok || diffCapField.Kind != "number" || diffCapField.Min != 0 || diffCapField.Max != 10000 || diffCapField.Value != "800" || diffCapField.Safety ||
		!strings.Contains(diffCapField.Help, "added production source lines") || !strings.Contains(diffCapField.Help, "0 disables") {
		t.Fatalf("unexpected budgets.diff_cap_lines field in plain view: %+v", diffCapField)
	}
	if rec := a.post("/api/p/bakery-blog/preferences", url.Values{"key": {"tools.docs"}, "value": {"off"}, "why": {"x"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer saved: %d", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/preferences", url.Values{"key": {"budgets.diff_cap_lines"}, "value": {"0"}, "why": {"x"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer saved diff cap: %d", rec.Code)
	}
	if rec := a.get("/api/p/bakery-blog/preferences", outsider); rec.Code != http.StatusNotFound {
		t.Errorf("someone with no grant: %d", rec.Code)
	}
	detailed := decode[prefsPayload](t, a.get("/api/p/bakery-blog/preferences?view=detailed", op))
	safety := false
	for _, f := range detailed.Fields {
		safety = safety || f.Safety
	}
	if !detailed.Detailed || !detailed.has("commands.unit") || !safety || !strings.Contains(strings.Join(detailed.Fixed, "\n"), "No step of the conversation's flow can be switched off.") || !detailed.SoleOperator {
		t.Fatalf("the Operator's detailed page lacks project keys, the fixed rules or the safety tag: %+v", detailed)
	}
	if rec := a.post("/api/p/bakery-blog/preferences", url.Values{"key": {"tools.docs"}, "value": {"off"}}, op); rec.Code != http.StatusConflict {
		t.Errorf("a save without a reason: %d", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/preferences", url.Values{"key": {"tools.docs"}, "value": {"off"}, "why": {"no network today"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/p/bakery-blog/preferences")
	if !strings.HasPrefix(calls[0], "config|set|--repo|") || !strings.HasSuffix(calls[0], "|--key|tools.docs|--value|off|--by|lan@example.com|--why|no network today|") {
		t.Fatalf("save handed to t12: %s", calls[0])
	}

	repoOf := func(req string) string {
		events, _ := a.home.Events(req)
		repo, _ := events[1].Detail["repo"].(string)
		return repo
	}
	for name, c := range map[string][2]string{
		"config-budgets-retry_tokens_per_task-1.json": {repoOf(bakeryReq), "more tries"},
		"config-merge_policy-mode-2.json":             {repoOf(floristReq), "florist only"},
	} {
		if _, err := a.home.DB.PutDoc(t.Context(), project.ProposalKind, name,
			json.RawMessage(fmt.Sprintf(`{"repo":%q,"key":"budgets.retry_tokens_per_task","value":"3","by":"lan@example.com","why":%q,"status":"proposed"}`, c[0], c[1])), db.Any); err != nil {
			t.Fatal(err)
		}
	}
	if w := decode[prefsPayload](t, a.get("/api/p/bakery-blog/preferences?view=detailed", op)).Waiting; len(w) != 1 || w[0].Why != "more tries" || w[0].Name != "config-budgets-retry_tokens_per_task-1.json" {
		t.Fatalf("the bakery's waiting changes: %+v", w)
	}
	if rec := a.post("/api/p/bakery-blog/preferences/decide", url.Values{"proposal": {"config-merge_policy-mode-2.json"}, "decision": {"approve"}, "why": {"ok"}, "confirm": {"1"}}, op); rec.Code != http.StatusNotFound {
		t.Fatalf("another project's change was decided on the bakery's page: %d", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/preferences/decide", url.Values{"proposal": {"x"}, "decision": {"maybe"}, "why": {"ok"}}, op); rec.Code != http.StatusBadRequest {
		t.Errorf("a decision that is neither approve nor reject: %d", rec.Code)
	}
	decide := url.Values{"proposal": {"config-budgets-retry_tokens_per_task-1.json"}, "decision": {"approve"}, "why": {"ok"}}
	if rec := a.post("/api/p/bakery-blog/preferences/decide", decide, op); rec.Code != http.StatusConflict {
		t.Errorf("the sole Operator approved their own change without confirming: %d", rec.Code)
	}
	decide.Set("confirm", "1")
	if rec := a.post("/api/p/bakery-blog/preferences/decide", decide, op); rec.Code != http.StatusOK {
		t.Fatalf("confirmed approval: %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(2, op, "/api/p/bakery-blog/preferences")
	if !strings.HasPrefix(calls[1], "config|approve|") || !strings.HasSuffix(calls[1], "|--by|lan@example.com|--why|ok|--operator-checked|") {
		t.Fatalf("approval handed to t12: %s", calls[1])
	}
	st, _ := a.acc.Read()
	if err := a.acc.SetOperator(operatorOf(st), "viewer@example.com", true); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/p/bakery-blog/preferences/decide", decide, op); rec.Code != http.StatusConflict {
		t.Errorf("with a second Operator, the author approved their own safety change: %d", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/preferences", url.Values{"key": {"budgets.diff_cap_lines"}, "value": {"0"}, "why": {"disable cap"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("save diff cap: %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(3, op, "/api/p/bakery-blog/preferences")
	if !strings.HasSuffix(calls[2], "|--key|budgets.diff_cap_lines|--value|0|--by|lan@example.com|--why|disable cap|") {
		t.Fatalf("diff cap save handed to t12: %s", calls[2])
	}
}

func TestARequestTextThatLooksLikeAFlagStaysText(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	text := "--by=evil@example.com"
	rec := a.post("/api/requests", url.Values{"text": {text}, "project": {"bakery-blog"}}, op)
	if id := decode[struct {
		Ok bool
		ID string
	}](t, rec); rec.Code != http.StatusOK || !id.Ok || !strings.HasPrefix(id.ID, "r-") {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/home")
	if !strings.Contains(calls[0], "|--by|lan@example.com|") || !strings.Contains(calls[0], "|--id|") || !strings.HasSuffix(calls[0], "|--|"+text+"|") {
		t.Fatalf("handed to t12: %s", calls[0])
	}
}

func TestStartingARequestChecksTheProjectAndTheRole(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer, editor := a.member(op, "viewer@example.com", "bakery-blog", "pm"), a.member(op, "editor@example.com", "bakery-blog", "developer")
	if h := decode[homePayload](t, a.get("/api/home", editor)); len(h.Projects) != 1 || h.Projects[0] != "bakery-blog" {
		t.Fatalf("the Editor may start on %v", h.Projects)
	}
	for name, c := range map[string]struct {
		session string
		form    url.Values
		want    int
	}{
		"no text":                {op, url.Values{"text": {" "}, "project": {"bakery-blog"}}, http.StatusBadRequest},
		"a Viewer":               {viewer, url.Values{"text": {"x"}, "project": {"bakery-blog"}}, http.StatusForbidden},
		"another team's project": {editor, url.Values{"text": {"x"}, "project": {"florist"}}, http.StatusForbidden},
		"a project with no name": {op, url.Values{"text": {"x"}, "project": {"nothing"}}, http.StatusBadRequest},
	} {
		if rec := a.post("/api/requests", c.form, c.session); rec.Code != c.want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := a.post("/api/requests", url.Values{"text": {"x"}}, editor); rec.Code == http.StatusForbidden {
		t.Errorf("a Member may start a new project of their own: %d %s", rec.Code, rec.Body.String())
	}
	rec := a.post("/api/requests", url.Values{"text": {"Build a tea timer"}}, op)
	if id := decode[struct {
		Ok bool
		ID string
	}](t, rec); rec.Code != http.StatusOK || !id.Ok || !strings.HasPrefix(id.ID, "r-") {
		t.Fatalf("operator auto-draft: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAMissingProjectFolderDoesNotTakeDownTheHomePage(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	events, _ := a.home.Events(floristReq)
	if err := os.RemoveAll(events[1].Detail["repo"].(string)); err != nil {
		t.Fatal(err)
	}
	rec := a.get("/api/home", op)
	if h := decode[homePayload](t, rec); rec.Code != http.StatusOK || !strings.Contains(strings.Join(h.ids(), " "), bakeryReq) {
		t.Fatalf("home with one project folder gone: %d, log %s", rec.Code, a.log.String())
	}
}
