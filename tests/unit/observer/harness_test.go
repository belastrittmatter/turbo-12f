package observer_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

type factory struct {
	t       *testing.T
	home    record.Home
	repo    string
	acc     access.Store
	calls   string
	t12     string
	session string
	ask     string
	decider *decider
	srv     http.Handler
	ui      *ui.Server
	out     lockedLog
	ticks   atomic.Int64
	tick    chan struct{}
}

type decider struct {
	mu       sync.Mutex
	kinds    []observer.Kind
	rejected []string
	hold     func()
}

func (d *decider) calls() []observer.Kind {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]observer.Kind(nil), d.kinds...)
}

func (d *decider) refusals() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.rejected...)
}

type itemJSON struct {
	Kind observer.Kind `json:"kind"`
	Read []string      `json:"read"`
}

var choose = map[observer.Kind][2]string{observer.Command: {"allow", ""}, observer.ApprovePart: {"approve", ""},
	observer.Stuck: {"retry", "Run the migration before the tests."}, observer.Answer: {"answer", "Moderate every comment."},
	observer.Confirm: {"confirm", "bakery-blog"}, observer.Build: {"build", ""}, observer.SignOff: {"signoff", ""},
	observer.Hold: {"hold", "The release checks fail."}, observer.Release: {"release", ""}}

var parked = []record.Event{
	{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment box"}},
	{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "a person's OK"}},
}

func (d *decider) run(spec omprpc.Spec) omprpc.Outcome {
	d.mu.Lock()
	hold := d.hold
	d.mu.Unlock()
	if hold != nil {
		hold()
	}
	_, raw, _ := strings.Cut(spec.Prompt, "--- the item (JSON) ---\n")
	var it itemJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &it); err != nil {
		return omprpc.Outcome{Status: "error", Detail: err.Error()}
	}
	d.mu.Lock()
	d.kinds = append(d.kinds, it.Kind)
	d.mu.Unlock()
	action, text := choose[it.Kind][0], choose[it.Kind][1]
	options := []any{action + ": it fits the task", "the other option: it does not"}
	notOffered := "release"
	if it.Kind == observer.Release {
		notOffered = "build"
	}
	for _, wrong := range []map[string]any{
		{"action": notOffered, "text": "", "options": options, "reason": "a guess", "evidence": []any{it.Read[0]}},
		{"action": action, "text": text, "options": options, "reason": "a guess", "evidence": []any{"/no/such/file"}},
	} {
		ok, problem, _ := spec.OnCall(observer.Tool, wrong)
		if ok {
			return omprpc.Outcome{Status: "error", Detail: "a wrong decision was accepted"}
		}
		d.mu.Lock()
		d.rejected = append(d.rejected, problem)
		d.mu.Unlock()
	}
	answer := map[string]any{"action": action, "text": text, "options": options,
		"reason": "The spec asks for it and the evidence shows it works.", "evidence": []any{it.Read[0]}}
	if ok, problem, _ := spec.OnCall(observer.Tool, answer); !ok {
		return omprpc.Outcome{Status: "error", Detail: problem}
	}
	return omprpc.Outcome{Status: omprpc.StatusAccepted}
}

func newFactory(t *testing.T, lanes []record.Event) *factory {
	t.Helper()
	return newFactoryOpenedBy(t, "", lanes)
}

func newFactoryOpenedBy(t *testing.T, opener string, lanes []record.Event) *factory {
	t.Helper()
	return newFactoryWith(t, opener, lanes, true)
}

func newFactoryWith(t *testing.T, opener string, lanes []record.Event, bindFirst bool) *factory {
	t.Helper()
	h := recordtest.New(t)
	repo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Reader comments", "opened_by": opener}); err != nil {
		t.Fatal(err)
	}
	events := lanes
	if bindFirst {
		events = append([]record.Event{{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}}, lanes...)
	}
	for _, e := range events {
		if _, err := h.Append(req, e); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	f := &factory{t: t, home: h, repo: repo, acc: access.Open(h.DB), calls: filepath.Join(dir, "calls"),
		t12: filepath.Join(dir, "t12"), decider: &decider{}}
	script := "#!/bin/sh\nline=\"\"\nfor a in \"$@\"; do line=\"${line}${a}|\"; done\nprintf '%s\\n' \"$line\" >> '" + f.calls + "'\n"
	if err := exefile.Write(f.t12, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	boot, err := f.acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if f.session, _, err = f.acc.Redeem(boot, op, ""); err != nil {
		t.Fatal(err)
	}
	f.connectAI(op)
	opUser := access.User{Email: op, Operator: true}
	if _, err := f.acc.CreateTeam(opUser, "bakery-team", "Bakery", ""); err != nil {
		t.Fatal(err)
	}
	if err := f.acc.AssignProjectToTeam(opUser, "bakery", "bakery-team"); err != nil {
		t.Fatal(err)
	}
	if err := uistate.Open(h.DB).SetAgent(context.Background(), map[string]string{"harness": "omp", "model": "fake/model"}); err != nil {
		t.Fatal(err)
	}
	if f.ask, err = approvals.Ask(h, approvals.Approval{Request: req, Lane: "t1", Role: "engineer", Harness: "omp",
		Command: "npm test", Cwd: "/work"}); err != nil {
		t.Fatal(err)
	}
	f.start()
	t.Cleanup(func() {
		if f.ui != nil {
			f.ui.Close()
		}
		_ = observer.WriteSetting(f.home, observer.Setting{})
	})
	return f
}

type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (f *factory) start() {
	if f.ui != nil {
		f.ui.Close()
	}
	f.tick = make(chan struct{}, 1)
	f.ui = &ui.Server{Home: f.home, Access: f.acc, BaseURL: base, Log: &f.out, T12: f.t12,
		Observer: ui.Observer{
			Session: f.decider.run,
			Every:   5 * time.Millisecond,
			OnTick: func() {
				f.ticks.Add(1)
				select {
				case f.tick <- struct{}{}:
				default:
				}
			},
		}}
	f.srv = f.ui.Handler()
}

func (f *factory) do(method, path string, form url.Values) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.doAs(f.session, method, path, form)
}

func (f *factory) doAs(session, method, path string, form url.Values) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, base+path, strings.NewReader(form.Encode()))
	r.AddCookie(&http.Cookie{Name: ui.CookieName, Value: session})
	if method == http.MethodPost {
		var s struct{ CSRF string }
		if err := json.Unmarshal(f.doAs(session, http.MethodGet, "/api/session", nil).Body.Bytes(), &s); err != nil {
			f.t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", base)
		r.Header.Set("X-CSRF-Token", s.CSRF)
	}
	w := httptest.NewRecorder()
	f.srv.ServeHTTP(w, r)
	return w
}

type page struct {
	On                     bool
	By                     string
	Status                 string
	Projects               []string
	Conversations          []string
	AvailableProjects      []string
	AvailableConversations []struct {
		ID      string
		Title   string
		Project string
		State   string
		Done    bool
	}
	Log []observer.Entry
}

func (f *factory) page() page {
	f.t.Helper()
	var p page
	rec := f.do(http.MethodGet, "/api/observer", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		f.t.Fatalf("%v in %d %s", err, rec.Code, rec.Body.String())
	}
	return p
}

func (f *factory) switchOn() {
	f.t.Helper()
	f.switchOnWith(url.Values{"on": {"true"}, "projects": {"bakery"}})
}

func (f *factory) switchOnWith(form url.Values) {
	f.t.Helper()
	if rec := f.do(http.MethodPost, "/api/observer", form); rec.Code != http.StatusOK {
		f.t.Fatalf("switching the Observer on: %d %s", rec.Code, rec.Body.String())
	}
}

func (f *factory) calledT12() []string {
	data, _ := os.ReadFile(f.calls)
	i := strings.LastIndexByte(string(data), '\n')
	if i < 0 {
		return nil
	}
	return strings.Split(string(data[:i]), "\n")
}

func (f *factory) waitFor(what string, ok func() bool) {
	t := f.t
	t.Helper()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for !ok() {
		select {
		case <-f.tick:
		case <-timer.C:
			t.Fatalf("timed out waiting for %s; the factory said:\n%s", what, f.out.String())
		}
	}
}

func (f *factory) waitNextTicks(n int64) {
	f.t.Helper()
	target := f.ticks.Load() + n
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for f.ticks.Load() < target {
		select {
		case <-f.tick:
		case <-timer.C:
			f.t.Fatalf("timed out waiting for %d observer ticks; the factory said:\n%s", n, f.out.String())
		}
	}
}

func (f *factory) log() []observer.Entry {
	entries, err := observer.ReadLog(f.home)
	if err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func entryOf(entries []observer.Entry, k observer.Kind) (observer.Entry, int) {
	var found observer.Entry
	n := 0
	for _, e := range entries {
		if e.Kind == k {
			found, n = e, n+1
		}
	}
	return found, n
}

// connectAI gives a regular user their own AI connection: the Observer acts under their name, and a run for a
// person with no AI connected is refused. (The Operator runs on the factory's own credentials.)
func (f *factory) connectAI(email string) {
	f.t.Helper()
	if _, err := f.home.DB.Exec(context.Background(), `INSERT INTO users (email) VALUES ($1) ON CONFLICT DO NOTHING`, email); err != nil {
		f.t.Fatal(err)
	}
	if err := connections.Open(f.home).Save(email, connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-fake-" + strings.Repeat("k", 20)}, "", time.Time{}); err != nil {
		f.t.Fatal(err)
	}
}
