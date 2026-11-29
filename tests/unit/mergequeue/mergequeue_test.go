package mergequeue_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/mergequeue"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

func TestMain(m *testing.M) { os.Exit(privatetmp.Run(m)) }

const req = "r-merge"

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

type world struct {
	t     *testing.T
	repo  string
	home  record.Home
	trees string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	write(t, repo, "app.txt", "line1\nline2\nline3\n")
	write(t, repo, "keep.txt", "keep\n")
	commit(t, repo, "base")
	git(t, repo, "branch", "staging")
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	return &world{t: t, repo: repo, home: home, trees: t.TempDir()}
}

func (w *world) lane(name, from string, files map[string]string) string {
	w.t.Helper()
	dir := filepath.Join(w.trees, name)
	git(w.t, w.repo, "worktree", "add", "-q", "-b", name, dir, from)
	for rel, text := range files {
		write(w.t, dir, rel, text)
	}
	return commit(w.t, dir, name)
}

func (w *world) advance(branch string, files map[string]string) string {
	return w.lane("adv-"+branch+"-"+time.Now().Format("150405.000000000"), branch, files)
}

func (w *world) tip(branch string) string { return git(w.t, w.repo, "rev-parse", "refs/heads/"+branch) }

func (w *world) input(branch string, recheck mergequeue.Recheck) mergequeue.Input {
	return mergequeue.Input{Home: w.home, Request: req, Lane: branch, Repo: w.repo, Branch: branch, Recheck: recheck}
}

func neverRecheck(t *testing.T) mergequeue.Recheck {
	return func(string, string) (mergequeue.Outcome, error) {
		t.Error("the recheck ran although the merged tree equals the checked tree")
		return mergequeue.Outcome{Pass: true}, nil
	}
}

func mergedEvents(t *testing.T, w *world) []record.Event {
	t.Helper()
	events, err := w.home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	var out []record.Event
	for _, e := range events {
		if e.Type == record.EvMerged {
			out = append(out, e)
		}
	}
	return out
}

func mergeReports(t *testing.T, w *world) []record.RoleReport {
	t.Helper()
	all, err := w.home.Reports(req)
	if err != nil {
		t.Fatal(err)
	}
	var out []record.RoleReport
	for _, r := range all {
		if r.Role == "orchestrator" && r.Step == "merge" {
			out = append(out, r)
		}
	}
	return out
}

func worktreeCount(t *testing.T, repo string) int {
	return strings.Count(git(t, repo, "worktree", "list", "--porcelain"), "worktree ")
}

func TestAnUnchangedStagingFastForwardsWithoutARecheck(t *testing.T) {
	w := newWorld(t)
	tip := w.lane("lane-1", "staging", map[string]string{"new.txt": "n\n"})
	before := worktreeCount(t, w.repo)
	res, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != mergequeue.Merged || res.Commit != tip || w.tip("staging") != tip || res.Rechecked {
		t.Fatalf("result %+v, staging %s", res, w.tip("staging"))
	}
	if w.tip("main") == tip {
		t.Fatal("main moved")
	}
	events := mergedEvents(t, w)
	if len(events) != 1 || events[0].Lane != "lane-1" || events[0].Detail["commit"] != tip || events[0].Role != "orchestrator" {
		t.Fatalf("events %+v", events)
	}
	reports := mergeReports(t, w)
	if len(reports) != 1 || reports[0].Verdict != record.Pass || reports[0].Stub || len(reports[0].NotDone) == 0 {
		t.Fatalf("reports %+v", reports)
	}
	if problems := w.home.Verify(req); len(problems) != 0 {
		t.Fatalf("record: %v", problems)
	}
	if worktreeCount(t, w.repo) != before {
		t.Fatal("the scratch worktree was left behind")
	}
}

func TestAMovedStagingIsRebasedRecheckedAndFastForwarded(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"lane.txt": "from the lane\n"})
	other := w.advance("staging", map[string]string{"other.txt": "from another lane\n"})
	git(t, w.repo, "branch", "-f", "staging", other)
	var rechecked, seenCommit string
	var files []string
	recheck := func(dir, commit string) (mergequeue.Outcome, error) {
		rechecked, seenCommit = dir, commit
		for _, f := range []string{"lane.txt", "other.txt", "keep.txt"} {
			if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
				files = append(files, f)
			}
		}
		return mergequeue.Outcome{Pass: true, Summary: "qc passed"}, nil
	}
	res, err := mergequeue.Merge(w.input("lane-1", recheck))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != mergequeue.Merged || !res.Rechecked || res.Previous != other {
		t.Fatalf("result %+v", res)
	}
	if rechecked == "" || seenCommit != res.Commit || strings.Join(files, ",") != "lane.txt,other.txt,keep.txt" {
		t.Fatalf("recheck ran in %q at %s over %v", rechecked, seenCommit, files)
	}
	if _, err := os.Stat(rechecked); err == nil {
		t.Fatal("the scratch worktree was not removed")
	}
	if w.tip("staging") != res.Commit {
		t.Fatalf("staging %s, want %s", w.tip("staging"), res.Commit)
	}
	if parent := git(t, w.repo, "rev-parse", res.Commit+"^"); parent != other {
		t.Fatalf("the rebased commit's parent is %s, want the old staging tip %s", parent, other)
	}
	if git(t, w.repo, "rev-list", "--count", res.Commit+"^..staging") != "1" {
		t.Fatal("history is not linear")
	}
	if got := git(t, w.repo, "show", "staging:lane.txt"); got != "from the lane" {
		t.Fatalf("staging:lane.txt = %q", got)
	}
	if len(mergedEvents(t, w)) != 1 {
		t.Fatal("EvMerged not logged once")
	}
	reports := mergeReports(t, w)
	if !strings.Contains(strings.Join(reports[0].Did, "\n"), "recheck passed") {
		t.Fatalf("report %+v", reports[0])
	}
}

func TestATextConflictIsReturnedAndNothingMoves(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"app.txt": "line1\nlane edit\nline3\n"})
	other := w.advance("staging", map[string]string{"app.txt": "line1\nstaging edit\nline3\n"})
	git(t, w.repo, "branch", "-f", "staging", other)
	before := worktreeCount(t, w.repo)
	res, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != mergequeue.Conflict || strings.Join(res.Conflicts, ",") != "app.txt" {
		t.Fatalf("result %+v", res)
	}
	if w.tip("staging") != other {
		t.Fatal("staging moved on a conflict")
	}
	if len(mergedEvents(t, w)) != 0 {
		t.Fatal("EvMerged logged for a conflict")
	}
	reports := mergeReports(t, w)
	if len(reports) != 1 || reports[0].Verdict != record.Fail || len(reports[0].Findings) != 1 ||
		reports[0].Findings[0].Severity != record.Blocking || reports[0].Findings[0].Path != "app.txt" {
		t.Fatalf("reports %+v", reports)
	}
	if worktreeCount(t, w.repo) != before {
		t.Fatal("the scratch worktree was left behind")
	}
	if git(t, w.repo, "worktree", "prune", "--dry-run") != "" {
		t.Fatal("stale worktree metadata")
	}
	again, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t)))
	if err != nil || again.Status != mergequeue.Conflict {
		t.Fatalf("a second attempt: %v %+v", err, again)
	}
	if reports := mergeReports(t, w); len(reports) != 2 || reports[0].Findings[0].ID != reports[1].Findings[0].ID {
		t.Fatalf("conflict finding ids should repeat: %+v", reports)
	}
}

func TestAFailedRecheckKeepsStagingWhereItWas(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"lane.txt": "x\n"})
	other := w.advance("staging", map[string]string{"other.txt": "y\n"})
	git(t, w.repo, "branch", "-f", "staging", other)
	finding := record.Finding{ID: "qc-unit-1", Severity: record.Blocking, Message: "merged tree fails"}
	res, err := mergequeue.Merge(w.input("lane-1", func(string, string) (mergequeue.Outcome, error) {
		return mergequeue.Outcome{Pass: false, Summary: "unit failed", Findings: []record.Finding{finding}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != mergequeue.RecheckFailed || w.tip("staging") != other || len(mergedEvents(t, w)) != 0 {
		t.Fatalf("result %+v, staging %s", res, w.tip("staging"))
	}
	reports := mergeReports(t, w)
	if len(reports) != 1 || reports[0].Verdict != record.Fail || len(reports[0].Findings) != 1 || reports[0].Findings[0].ID != "qc-unit-1" {
		t.Fatalf("reports %+v", reports)
	}
}

func TestARecheckErrorIsAnErrorAndNothingMoves(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"lane.txt": "x\n"})
	other := w.advance("staging", map[string]string{"other.txt": "y\n"})
	git(t, w.repo, "branch", "-f", "staging", other)
	_, err := mergequeue.Merge(w.input("lane-1", func(string, string) (mergequeue.Outcome, error) {
		return mergequeue.Outcome{}, os.ErrDeadlineExceeded
	}))
	if err == nil || w.tip("staging") != other {
		t.Fatalf("err %v, staging %s", err, w.tip("staging"))
	}
}

func TestStagingCheckedOutInAWorktreeFollowsTheFastForward(t *testing.T) {
	w := newWorld(t)
	git(t, w.repo, "checkout", "-q", "staging")
	tip := w.lane("lane-1", "staging", map[string]string{"new.txt": "n\n"})
	res, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t)))
	if err != nil || res.Status != mergequeue.Merged {
		t.Fatalf("%v %+v", err, res)
	}
	if got, err := os.ReadFile(filepath.Join(w.repo, "new.txt")); err != nil || string(got) != "n\n" {
		t.Fatalf("the checked-out staging did not get the file: %q %v", got, err)
	}
	if w.tip("staging") != tip {
		t.Fatal("staging not at the lane tip")
	}
}

func TestMergingAnAlreadyMergedLaneIsIdempotent(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"lane.txt": "x\n"})
	other := w.advance("staging", map[string]string{"other.txt": "y\n"})
	git(t, w.repo, "branch", "-f", "staging", other)
	pass := func(string, string) (mergequeue.Outcome, error) { return mergequeue.Outcome{Pass: true}, nil }
	first, err := mergequeue.Merge(w.input("lane-1", pass))
	if err != nil || first.Status != mergequeue.Merged {
		t.Fatalf("%v %+v", err, first)
	}
	second, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t)))
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != mergequeue.AlreadyMerged || w.tip("staging") != first.Commit {
		t.Fatalf("second %+v, staging %s", second, w.tip("staging"))
	}
	if len(mergedEvents(t, w)) != 1 {
		t.Fatalf("EvMerged logged %d times", len(mergedEvents(t, w)))
	}
}

func TestMergesRunOneAtATimeAndTheSecondRebasesOntoTheFirst(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-a", "staging", map[string]string{"a.txt": "a\n"})
	w.lane("lane-b", "staging", map[string]string{"b.txt": "b\n"})
	var running, overlap atomic.Int32
	slow := func(string, string) (mergequeue.Outcome, error) {
		if running.Add(1) > 1 {
			overlap.Add(1)
		}
		time.Sleep(300 * time.Millisecond)
		running.Add(-1)
		return mergequeue.Outcome{Pass: true, Summary: "ok"}, nil
	}
	var wg sync.WaitGroup
	results := make([]mergequeue.Result, 2)
	errs := make([]error, 2)
	for i, lane := range []string{"lane-a", "lane-b"} {
		in := w.input(lane, slow)
		in.CheckedTree = strings.Repeat("0", 40)
		wg.Go(func() {
			results[i], errs[i] = mergequeue.Merge(in)
		})
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i].Status != mergequeue.Merged {
			t.Fatalf("merge %d: %v %+v", i, errs[i], results[i])
		}
	}
	if overlap.Load() != 0 {
		t.Fatal("two merges ran at the same time")
	}
	for _, f := range []string{"a.txt", "b.txt"} {
		git(t, w.repo, "cat-file", "-e", "staging:"+f)
	}
	if git(t, w.repo, "rev-list", "--merges", "--count", "staging") != "0" {
		t.Fatal("history is not linear")
	}
}

func TestMergeRefusesIncompleteInput(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string]mergequeue.Input{
		"no recheck": {Home: w.home, Request: req, Repo: w.repo, Branch: "x"},
		"no branch":  {Home: w.home, Request: req, Repo: w.repo, Recheck: neverRecheck(t)},
		"no home":    {Request: req, Repo: w.repo, Branch: "x", Recheck: neverRecheck(t)},
	} {
		if _, err := mergequeue.Merge(in); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	in := w.input("no-such-lane", neverRecheck(t))
	if _, err := mergequeue.Merge(in); err == nil || !strings.Contains(err.Error(), "no-such-lane") {
		t.Errorf("unknown lane branch: %v", err)
	}
}

func TestMergeRefusesTamperedRequestRecord(t *testing.T) {
	w := newWorld(t)
	w.lane("lane-1", "staging", map[string]string{"new.txt": "n\n"})
	before := w.tip("staging")
	rows, err := w.home.DB.ReadEvents(context.Background(), record.RequestStream(req), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var lines [][]byte
	for _, row := range rows {
		lines = append(lines, bytes.Replace(row.Line, []byte(`"title":"t"`), []byte(`"title":"tampered"`), 1))
	}
	dbtest.RewriteEvents(t, w.home.DB, record.RequestStream(req), lines)
	if _, err := mergequeue.Merge(w.input("lane-1", neverRecheck(t))); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("tampered record should fail before merge, got err=%v", err)
	}
	if w.tip("staging") != before {
		t.Fatal("staging moved despite tampered record")
	}
}
