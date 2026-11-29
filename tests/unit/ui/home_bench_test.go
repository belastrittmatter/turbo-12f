package ui_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type countingGit struct {
	gitio.Git
	revParses atomic.Int64
}

func (g *countingGit) RevParse(dir, ref string) (string, error) {
	g.revParses.Add(1)
	return g.Git.RevParse(dir, ref)
}

func readProcIO() (syscr, rchar int64, ok bool) {
	data, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return 0, 0, false
	}
	var gotR, gotS bool
	for line := range strings.SplitSeq(string(data), "\n") {
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(k) {
		case "syscr":
			syscr, gotS = n, true
		case "rchar":
			rchar, gotR = n, true
		}
	}
	return syscr, rchar, gotR && gotS
}

type homeBenchFixture struct {
	home    record.Home
	acc     access.Store
	session string
}

func newHomeBenchFixture(b *testing.B, requests, perProjectOnTest int) homeBenchFixture {
	b.Helper()
	h, err := record.Open(filepath.Join(b.TempDir(), "home"))
	if err != nil {
		b.Fatal(err)
	}
	projectNames := []string{"bakery-blog", "florist", "bookshop"}
	repos := make([]string, len(projectNames))
	cat, err := project.Embedded("web-blog")
	if err != nil {
		b.Fatal(err)
	}
	for i, name := range projectNames {
		repo := filepath.Join(b.TempDir(), name)
		if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := project.Write(repo, cat.NewProject(name), project.DefaultPreferences()); err != nil {
			b.Fatal(err)
		}
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "project"}, {"branch", "staging"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
			if out, err := cmd.CombinedOutput(); err != nil {
				b.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		cmd := exec.Command("git", "rev-parse", "staging^{tree}")
		cmd.Dir = repo
		tree, err := cmd.Output()
		if err != nil {
			b.Fatal(err)
		}
		ledger := release.LedgerOf(h, name)
		if err := ledger.SaveChecks(release.Checks{Tree: strings.TrimSpace(string(tree)), Checks: []release.Check{{Name: "e2e", Verdict: "pass"}}}); err != nil {
			b.Fatal(err)
		}
		repos[i] = repo
	}

	now := time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)
	for i := range requests {
		pIdx := i % len(projectNames)
		inProject := i / len(projectNames)
		id := fmt.Sprintf("r-20261122-%06d-%04x", 100000+i, i+1)
		title := fmt.Sprintf("%s request %d: build feature and tests", projectNames[pIdx], i)
		if _, err := h.Create(id, map[string]any{"title": title, "opened_by": "person:lan@example.com"}); err != nil {
			b.Fatal(err)
		}
		events := []record.Event{
			{Type: record.EvProjectBound, Detail: map[string]any{"repo": repos[pIdx]}},
			{Type: record.EvInput, Detail: map[string]any{"text": "Build " + title + " with full coverage", "turn": float64(1), "by": "person:lan@example.com"}},
			{Type: record.EvConfirmed},
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Primary lane"}},
			{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Review lane"}},
			{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
			{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Engineer, Detail: map[string]any{"by": "orchestrator"}},
			{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QC},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.QC, Detail: map[string]any{"by": "orchestrator"}},
		}
		switch {
		case inProject < perProjectOnTest:
			events = append(events, record.Event{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}})
		case inProject == perProjectOnTest:
			events = append(events, record.Event{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth", "waiting_for": "sign-in review"}})
		case inProject >= perProjectOnTest+1 && inProject < perProjectOnTest+4:
			events = append(events,
				record.Event{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
				record.Event{Type: record.EvDelivered, Detail: map[string]any{"by": "lan@example.com", "promotion": "dry-run"}},
			)
		}
		for _, ev := range events {
			if _, err := h.Append(id, ev); err != nil {
				b.Fatal(err)
			}
		}
		stateJSON := fmt.Sprintf(`{"messages":[{"from":"person","text":"hi","turn":1}],"draft":{"id":"c1","title":"%s draft %d","why":"feature"}}`, projectNames[pIdx], i)
		if _, err := h.Blob(id, "context/state.json", []byte(stateJSON)); err != nil {
			b.Fatal(err)
		}
		for _, role := range []string{"qc", "deslop", "red-team", "code-review"} {
			if _, err := h.WriteReport(record.RoleReport{
				Role: role, Request: id, Lane: "t1", Step: role, Verdict: record.Pass,
				Did: []string{"checked " + role}, Next: "merge",
				Started: now, Ended: now.Add(5 * time.Second), Cost: record.Cost{Tokens: 500, USD: 0.05, Seconds: 5},
			}); err != nil {
				b.Fatal(err)
			}
		}
		for d := range 2 {
			if _, err := h.WriteDecision(record.Decision{
				Request: id, Lane: "t1", Kind: "decided-for-you", Question: fmt.Sprintf("Q%d", d),
				Options: []string{"A", "B"}, Choice: "A", Reason: "default", By: "factory:context-creator", DecidedForYou: true,
			}); err != nil {
				b.Fatal(err)
			}
		}
	}

	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: func() time.Time { return now }}
	boot, err := acc.Bootstrap()
	if err != nil {
		b.Fatal(err)
	}
	sess, _, err := acc.Redeem(boot, "lan@example.com", "")
	if err != nil {
		b.Fatal(err)
	}
	return homeBenchFixture{home: h, acc: acc, session: sess}
}

func runHomeBenchRequest(b *testing.B, hnd http.Handler, session string, wantReqs, wantInbox int) {
	b.Helper()
	req := httptest.NewRequest(http.MethodGet, base+"/api/home", nil)
	req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: session})
	rec := httptest.NewRecorder()
	hnd.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		b.Fatalf("GET /api/home: %d %s", rec.Code, rec.Body.String())
	}
	var payload homePayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		b.Fatal(err)
	}
	if len(payload.Requests) != wantReqs || len(payload.Projects) != 3 || len(payload.Inbox) != wantInbox {
		b.Fatalf("unexpected payload counts: requests=%d projects=%d inbox=%d", len(payload.Requests), len(payload.Projects), len(payload.Inbox))
	}
}

func BenchmarkHomePageCold(b *testing.B) {
	const totalReqs = 60
	const onTestPerProject = 5
	const wantInbox = 3*onTestPerProject + 3
	fx := newHomeBenchFixture(b, totalReqs, onTestPerProject)

	origGit := gitio.Exec
	cg := &countingGit{Git: origGit}
	gitio.Exec = cg
	defer func() { gitio.Exec = origGit }()

	var totalSyscr, totalRchar int64
	var haveProcIO bool
	iters := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		iters++
		b.StopTimer()
		srv := &ui.Server{Home: fx.home, Access: fx.acc, BaseURL: base, Log: &syncLog{}}
		hnd := srv.Handler()
		s0, r0, ok0 := readProcIO()
		b.StartTimer()

		runHomeBenchRequest(b, hnd, fx.session, totalReqs, wantInbox)

		b.StopTimer()
		if s1, r1, ok1 := readProcIO(); ok0 && ok1 {
			totalSyscr += s1 - s0
			totalRchar += r1 - r0
			haveProcIO = true
		}
		srv.Close()
		b.StartTimer()
	}
	b.StopTimer()
	n := float64(max(1, iters))
	b.ReportMetric(float64(cg.revParses.Load())/n, "git_calls/op")
	if haveProcIO {
		b.ReportMetric(float64(totalSyscr)/n, "syscr/op")
		b.ReportMetric(float64(totalRchar)/n, "rchar/op")
	}
}

func BenchmarkHomePageWarm(b *testing.B) {
	const totalReqs = 60
	const onTestPerProject = 5
	const wantInbox = 3*onTestPerProject + 3
	fx := newHomeBenchFixture(b, totalReqs, onTestPerProject)

	origGit := gitio.Exec
	cg := &countingGit{Git: origGit}
	gitio.Exec = cg
	defer func() { gitio.Exec = origGit }()

	srv := &ui.Server{Home: fx.home, Access: fx.acc, BaseURL: base, Log: &syncLog{}}
	hnd := srv.Handler()
	defer srv.Close()

	runHomeBenchRequest(b, hnd, fx.session, totalReqs, wantInbox)
	cg.revParses.Store(0)

	s0, r0, ok0 := readProcIO()
	iters := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		iters++
		runHomeBenchRequest(b, hnd, fx.session, totalReqs, wantInbox)
	}
	b.StopTimer()
	n := float64(max(1, iters))
	b.ReportMetric(float64(cg.revParses.Load())/n, "git_calls/op")
	if s1, r1, ok1 := readProcIO(); ok0 && ok1 {
		b.ReportMetric(float64(s1-s0)/n, "syscr/op")
		b.ReportMetric(float64(r1-r0)/n, "rchar/op")
	}
}
