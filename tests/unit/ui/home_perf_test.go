package ui_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestHomePageEmptyStoreReturnsEmptyLists(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: func() time.Time { return time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC) }}
	log := &syncLog{}
	srv := (&ui.Server{Home: h, Access: acc, BaseURL: base, Log: log}).Handler()
	a := &app{t: t, srv: srv, acc: acc, home: h, log: log, origin: base}

	op := a.operator()
	rec := a.get("/api/home", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty GET /api/home: %d %s", rec.Code, rec.Body.String())
	}
	p := decode[homePayload](t, rec)
	if len(p.Requests) != 0 || len(p.Products) != 0 || len(p.Inbox) != 0 || len(p.Testing) != 0 || len(p.Seen) != 0 {
		t.Fatalf("expected empty slices for zero requests, got %+v", p)
	}
	if p.Requests == nil || p.Products == nil || p.Inbox == nil || p.Testing == nil || p.Seen == nil {
		t.Fatalf("expected non-null JSON arrays, got %s", rec.Body.String())
	}
}

func TestHomePageIgnoresReportAndDecisionBlobsAndInvalidatesCache(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	for _, e := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comments"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Type: record.EvRoleReport, Detail: map[string]any{"ref": map[string]any{"path": "blobs/missing-report.json", "sha256": "dead"}}},
		{Type: record.EvDecision, Detail: map[string]any{"ref": map[string]any{"path": "blobs/missing-decision.json", "sha256": "dead"}}},
	} {
		if _, err := a.home.Append(bakeryReq, e); err != nil {
			t.Fatal(err)
		}
	}

	titleOf := func(id string) (title, now string) {
		p := decode[homePayload](t, a.get("/api/home", op))
		for _, r := range p.Requests {
			if r.ID == id {
				return r.Title, r.Now
			}
		}
		t.Fatalf("request %s missing from %+v", id, p.Requests)
		return "", ""
	}

	gotTitle, _ := titleOf(bakeryReq)
	if gotTitle != "Bakery blog: reader comments" {
		t.Fatalf("initial title = %q", gotTitle)
	}

	statePath := filepath.Join(a.home.RequestDir(bakeryReq), "context", "state.json")
	writeState := func(content string, mod time.Time) {
		if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statePath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(statePath, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	baseMod := time.Date(2026, 11, 22, 20, 1, 0, 0, time.UTC)
	writeState(`{"draft":{"title":"Draft one from state"}}`, baseMod)
	if got, _ := titleOf(bakeryReq); got != "Draft one from state" {
		t.Fatalf("after state write: title = %q", got)
	}

	beforeLog := a.log.Len()
	writeState("{corrupt json", baseMod.Add(2*time.Second))
	if got, _ := titleOf(bakeryReq); got != "Bakery blog: reader comments" {
		t.Fatalf("after state corruption: fallback title = %q", got)
	}
	if a.log.Len() == beforeLog {
		t.Fatal("expected warning log when context/state.json is corrupt")
	}

	writeState(`{"draft":{"title":"Draft two recovered cleanly"}}`, baseMod.Add(4*time.Second))
	if got, _ := titleOf(bakeryReq); got != "Draft two recovered cleanly" {
		t.Fatalf("corrupt state poisoned cache: title = %q", got)
	}

	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	if got, _ := titleOf(bakeryReq); got != "Bakery blog: reader comments" {
		t.Fatalf("after state delete: fallback title = %q", got)
	}

	if _, err := a.home.Append(bakeryReq, record.Event{Lane: "t1", Type: record.EvProblem, Detail: map[string]any{"reason": "blocked on smtp"}}); err != nil {
		t.Fatal(err)
	}
	if _, gotNow := titleOf(bakeryReq); !strings.Contains(gotNow, "stuck") {
		t.Fatalf("events.jsonl change did not invalidate cache: now = %q", gotNow)
	}

	if err := os.RemoveAll(a.home.RequestDir(floristReq)); err != nil {
		t.Fatal(err)
	}
	p := decode[homePayload](t, a.get("/api/home", op))
	if slices.Contains(p.ids(), floristReq) {
		t.Fatalf("deleted request still present in %+v", p.ids())
	}
}

func TestHomePageDeduplicatesReleaseGateChecksPerProductAndStaysFresh(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(t)
	op := a.operator()

	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)

	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(realGit, args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	tree1 := runGit("rev-parse", "staging^{tree}")
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: tree1, Checks: []release.Check{{Name: "e2e", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}

	var stagedIDs []string
	for i := range 5 {
		id := fmt.Sprintf("r-20261122-10000%d-aa%02x", i, i+1)
		stagedIDs = append(stagedIDs, id)
		if _, err := a.home.Create(id, map[string]any{"title": fmt.Sprintf("Feature %d", i), "opened_by": "person:lan@example.com"}); err != nil {
			t.Fatal(err)
		}
		planRef, err := a.home.Blob(id, "lanes/t1/plan.json", []byte(`{"criteria":[{"id":"BAK-SC-1","name":"Comment works"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range []record.Event{
			{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
			{Type: record.EvConfirmed},
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": fmt.Sprintf("Task %d", i)}},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"plan": planRef.Path, "plan_sha256": planRef.SHA256}},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		} {
			if _, err := a.home.Append(id, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := ledger.SignOff(release.SignOff{Request: stagedIDs[0], Tree: tree1, By: "lan@example.com", At: 1}); err != nil {
		t.Fatal(err)
	}

	const deliveredID = "r-20261122-100009-dd01"
	if _, err := a.home.Create(deliveredID, map[string]any{"title": "Shipped feature", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Shipped task"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Type: record.EvDelivered, Detail: map[string]any{"by": "lan@example.com"}},
	} {
		if _, err := a.home.Append(deliveredID, ev); err != nil {
			t.Fatal(err)
		}
	}

	wrapDir := t.TempDir()
	gitLog := filepath.Join(wrapDir, "git.log")
	wrapper := "#!/bin/sh\nprintf '%s\\t%s\\n' \"$PWD\" \"$*\" >> '" + gitLog + "'\nexec '" + realGit + "' \"$@\"\n"
	if err := exefile.Write(filepath.Join(wrapDir, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	countRevParse := func() int {
		data, err := os.ReadFile(gitLog)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.Contains(line, repo) && strings.Contains(line, "rev-parse") {
				n++
			}
		}
		return n
	}

	p1 := decode[homePayload](t, a.get("/api/home", op))
	if calls := countRevParse(); calls != 1 {
		t.Fatalf("git rev-parse calls for 5 active + 1 delivered on one product = %d, want 1", calls)
	}
	inboxIDs := func(p homePayload) []string {
		out := make([]string, 0, len(p.Inbox))
		for _, it := range p.Inbox {
			out = append(out, it.Request)
		}
		return out
	}
	gotInbox1 := inboxIDs(p1)
	if slices.Contains(gotInbox1, stagedIDs[0]) || slices.Contains(gotInbox1, deliveredID) {
		t.Fatalf("unexpected signed-off or delivered item in inbox: %v", gotInbox1)
	}
	for _, id := range stagedIDs[1:] {
		if !slices.Contains(gotInbox1, id) {
			t.Fatalf("missing unsigned staged request %s in inbox %v", id, gotInbox1)
		}
	}

	if err := os.WriteFile(gitLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("checkout", "-q", "staging")
	if err := os.WriteFile(filepath.Join(repo, "bump.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "bump.txt")
	runGit("commit", "-q", "-m", "advance staging")
	tree2 := runGit("rev-parse", "staging^{tree}")
	if err := ledger.SaveChecks(release.Checks{Tree: tree2, Checks: []release.Check{{Name: "e2e", Verdict: "fail", Failed: []string{"BAK-SC-1"}}}}); err != nil {
		t.Fatal(err)
	}

	p2 := decode[homePayload](t, a.get("/api/home", op))
	if calls := countRevParse(); calls != 1 {
		t.Fatalf("git rev-parse calls after advancing staging = %d, want 1", calls)
	}
	if !slices.Contains(inboxIDs(p2), stagedIDs[0]) {
		t.Fatalf("advancing staging with failing check did not lapse sign-off for %s: inbox=%v", stagedIDs[0], inboxIDs(p2))
	}
}

func TestHomePageIsolatesUsersUnderConcurrencyAndAccessChanges(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	baker := a.member(op, "baker@example.com", "bakery-blog", "editor")
	flora := a.member(op, "flora@example.com", "florist", "viewer")

	const bakerOwn = "r-20261122-100010-bb01"
	a.openedOnBakery(t, bakerOwn, "baker@example.com")
	if _, err := a.home.Append(bakerOwn, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Oven timer"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(bakerOwn, record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 30)
	check := func(name, sess string, wantReqs, forbidReqs []string, wantInbox int) {
		defer wg.Done()
		for range 8 {
			rec := a.get("/api/home", sess)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("%s status = %d", name, rec.Code)
				return
			}
			p := decode[homePayload](t, rec)
			ids := p.ids()
			for _, id := range wantReqs {
				if !slices.Contains(ids, id) {
					errs <- fmt.Errorf("%s missing %s in %v", name, id, ids)
					return
				}
			}
			for _, id := range forbidReqs {
				if slices.Contains(ids, id) {
					errs <- fmt.Errorf("%s leaked %s in %v", name, id, ids)
					return
				}
			}
			if len(p.Inbox) != wantInbox {
				errs <- fmt.Errorf("%s inbox len = %d, want %d (%+v)", name, len(p.Inbox), wantInbox, p.Inbox)
				return
			}
		}
	}

	wg.Add(3)
	go check("op", op, []string{bakeryReq, floristReq, bakerOwn}, nil, 1)
	go check("baker", baker, []string{bakeryReq, bakerOwn}, []string{floristReq}, 1)
	go check("flora", flora, []string{floristReq}, []string{bakeryReq, bakerOwn}, 0)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if rec := a.post("/api/access/level", url.Values{"email": {"baker@example.com"}, "product": {"bakery-blog"}, "level": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("remove baker: %d %s", rec.Code, rec.Body.String())
	}
	bakerAfter := decode[homePayload](t, a.get("/api/home", baker))
	if slices.Contains(bakerAfter.ids(), bakeryReq) || slices.Contains(bakerAfter.ids(), bakerOwn) || len(bakerAfter.Inbox) != 0 {
		t.Fatalf("removed baker still sees bakery-blog or inbox items: %+v", bakerAfter)
	}
	opAfter := decode[homePayload](t, a.get("/api/home", op))
	if !slices.Contains(opAfter.ids(), bakeryReq) || !slices.Contains(opAfter.ids(), floristReq) {
		t.Fatalf("operator lost visibility after baker removal: %+v", opAfter)
	}
}

func TestHomePageInboxOrderedNewestFirst(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	ids := []string{
		"r-20261122-100001-aa01",
		"r-20261122-100002-bb02",
		"r-20261122-100003-cc03",
	}
	for i, id := range ids {
		a.openedOnBakery(t, id, "lan@example.com")
		if _, err := a.home.Append(id, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": fmt.Sprintf("Task %d", i+1)}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.home.Append(id, record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}}); err != nil {
			t.Fatal(err)
		}
	}

	p := decode[homePayload](t, a.get("/api/home", op))
	wantOrder := []string{ids[2], ids[1], ids[0]}
	if len(p.Requests) < 3 || !slices.Equal(p.ids()[:3], wantOrder) {
		t.Fatalf("requests order = %v, want newest-first prefix %v", p.ids(), wantOrder)
	}
	gotInbox := make([]string, 0, len(p.Inbox))
	for _, it := range p.Inbox {
		gotInbox = append(gotInbox, it.Request)
	}
	if !slices.Equal(gotInbox, wantOrder) {
		t.Fatalf("inbox order = %v, want newest-first %v", gotInbox, wantOrder)
	}
}

func TestHomePageCacheInvalidatesOnAtomicReplacementAndChmod(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	events, err := a.home.Events(floristReq)
	if err != nil {
		t.Fatal(err)
	}
	floristRepo, _ := events[1].Detail["repo"].(string)
	statePath := filepath.Join(a.home.RequestDir(bakeryReq), "context", "state.json")
	productPath := filepath.Join(floristRepo, ".t12", "product.json")
	baseMod := time.Date(2026, 11, 22, 20, 5, 0, 0, time.UTC)

	requestRowFor := func(id string) (title, product string) {
		t.Helper()
		p := decode[homePayload](t, a.get("/api/home", op))
		for _, r := range p.Requests {
			if r.ID == id {
				return r.Title, r.Product
			}
		}
		t.Fatalf("request %s missing from %+v", id, p.Requests)
		return "", ""
	}

	writeAt := func(path, content string, mode os.FileMode, mod time.Time) {
		t.Helper()
		if err := store.AtomicWrite(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("atomic_replacement", func(t *testing.T) {
		writeAt(statePath, `{"draft":{"title":"Draft Alpha"}}`, 0o600, baseMod)
		writeAt(productPath, `{"name":"florist-a"}`, 0o644, baseMod)

		if gotTitle, _ := requestRowFor(bakeryReq); gotTitle != "Draft Alpha" {
			t.Fatalf("initial state title = %q, want Draft Alpha", gotTitle)
		}
		if _, gotProduct := requestRowFor(floristReq); gotProduct != "florist-a" {
			t.Fatalf("initial product name = %q, want florist-a", gotProduct)
		}

		writeAt(statePath, `{"draft":{"title":"Draft Bravo"}}`, 0o600, baseMod)
		writeAt(productPath, `{"name":"florist-b"}`, 0o644, baseMod)

		if gotTitle, _ := requestRowFor(bakeryReq); gotTitle != "Draft Bravo" {
			t.Fatalf("after same-size same-mtime atomic replacement of state.json: title = %q, want Draft Bravo", gotTitle)
		}
		if _, gotProduct := requestRowFor(floristReq); gotProduct != "florist-b" {
			t.Fatalf("after same-size same-mtime atomic replacement of product.json: product = %q, want florist-b", gotProduct)
		}
	})

	t.Run("chmod", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses 0000 file mode read checks")
		}
		chmodMod := baseMod.Add(time.Second)
		writeAt(statePath, `{"draft":{"title":"Draft Charlie"}}`, 0o600, chmodMod)
		writeAt(productPath, `{"name":"florist-c"}`, 0o644, chmodMod)
		if gotTitle, _ := requestRowFor(bakeryReq); gotTitle != "Draft Charlie" {
			t.Fatalf("pre-chmod state title = %q, want Draft Charlie", gotTitle)
		}
		if _, gotProduct := requestRowFor(floristReq); gotProduct != "florist-c" {
			t.Fatalf("pre-chmod product name = %q, want florist-c", gotProduct)
		}

		t.Cleanup(func() {
			_ = os.Chmod(statePath, 0o600)
			_ = os.Chmod(productPath, 0o644)
		})
		if err := os.Chmod(statePath, 0o000); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(productPath, 0o000); err != nil {
			t.Fatal(err)
		}

		if gotTitle, _ := requestRowFor(bakeryReq); gotTitle != "Bakery blog: reader comments" {
			t.Fatalf("after chmod 000 on state.json: title = %q, want fallback Bakery blog: reader comments", gotTitle)
		}
		if _, gotProduct := requestRowFor(floristReq); gotProduct != "" {
			t.Fatalf("after chmod 000 on product.json: product = %q, want empty", gotProduct)
		}

		if err := os.Chmod(statePath, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(productPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if gotTitle, _ := requestRowFor(bakeryReq); gotTitle != "Draft Charlie" {
			t.Fatalf("after restoring state.json mode: title = %q, want Draft Charlie", gotTitle)
		}
		if _, gotProduct := requestRowFor(floristReq); gotProduct != "florist-c" {
			t.Fatalf("after restoring product.json mode: product = %q, want florist-c", gotProduct)
		}
	})
}
