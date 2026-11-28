package jobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
)

type call struct {
	argv []string
	dir  string
	env  []string
}

// fakeRunner is cubic's command runner without processes: it records every call and
// answers from handle (nil: every command succeeds with no output).
type fakeRunner struct {
	calls  []call
	handle func(c call) (int, string, string)
}

func (f *fakeRunner) run(argv []string, dir string, env []string) (int, string, string) {
	c := call{argv, dir, env}
	f.calls = append(f.calls, c)
	if f.handle == nil {
		return 0, "", ""
	}
	return f.handle(c)
}

func (c call) is(prefix ...string) bool {
	return len(c.argv) >= len(prefix) && reflect.DeepEqual(c.argv[:len(prefix)], prefix)
}

// branchOf is the branch the last run made for its review: named after the run's checkout.
func branchOf(f *fakeRunner) string {
	for _, v := range slices.Backward(f.calls) {
		if v.is("git", "worktree", "add") {
			return "t12-job/" + filepath.Base(v.argv[4])
		}
	}
	return ""
}

// withReport answers git with success and `cubic review` with exit 1 and the report, as a
// cubic that found issues does.
func withReport(report any) func(call) (int, string, string) {
	data, err := json.Marshal(report)
	if err != nil {
		panic(err)
	}
	return func(c call) (int, string, string) {
		if c.argv[0] == "git" {
			return 0, "", ""
		}
		return 1, string(data), ""
	}
}

var p1Issue = map[string]any{"priority": "P1", "file": "src/a.py", "line": 3,
	"title": "Null deref", "description": "x is None"}

func cubicJob() map[string]any {
	return map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{"since": "abc"}}
}

type cubicResult struct {
	code     int
	stderr   string
	out      string
	home     string
	findings []map[string]any
	wrote    bool
}

func runCubic(t *testing.T, f *fakeRunner, job map[string]any, commit, home string) cubicResult {
	t.Helper()
	if home == "" {
		home = t.TempDir()
	}
	out := filepath.Join(home, "findings.json")
	env, stderr := testEnv(nil, nil)
	code := adapter.Cubic(jobArgs(job, "/repo", commit, home, out), env, f.run)
	findings, wrote := readFindings(t, out)
	return cubicResult{code, stderr.String(), out, home, findings, wrote}
}

func record(t *testing.T, home, commit string) {
	t.Helper()
	path := lastRecord(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"commit": "`+commit+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func recorded(t *testing.T, home string) string {
	t.Helper()
	data, err := os.ReadFile(lastRecord(home))
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]string
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	return rec["commit"]
}

func TestCommitEqualToTheRecordedBaseWritesNoFindingsAndCallsNoProcess(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	record(t, home, "abc")
	f := &fakeRunner{}
	res := runCubic(t, f, cubicJob(), "abc", home)
	if res.code != 0 || !res.wrote || len(res.findings) != 0 || len(f.calls) != 0 {
		t.Fatalf("code %d, wrote %v, findings %v, calls %v", res.code, res.wrote, res.findings, f.calls)
	}
}

func TestOneCubicP1IssueBecomesOneFindingTitledWithItsPriority(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	res := runCubic(t, f, cubicJob(), "def", "")
	if res.code != 0 || len(res.findings) != 1 || res.findings[0]["title"] != "[P1] Null deref" {
		t.Fatalf("code %d, findings %v", res.code, res.findings)
	}
	if res.findings[0]["url"] != nil {
		t.Fatalf("a cubic finding has no url: %v", res.findings[0])
	}
}

func TestOneCubicP1IssueDetailStartsWithItsFileAndLine(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	res := runCubic(t, f, cubicJob(), "def", "")
	if len(res.findings) != 1 || res.findings[0]["detail"] != "src/a.py:3\n\nx is None" {
		t.Fatalf("findings %v", res.findings)
	}
}

func TestBaseBranchIsCreatedFromSinceBeforeCubicReviewsAgainstIt(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	runCubic(t, f, cubicJob(), "def", "")
	var relevant [][]string
	for _, c := range f.calls {
		if c.is("git", "branch", "-f", branchOf(f), "abc") || c.is("cubic", "review", "--base", branchOf(f), "--json") {
			relevant = append(relevant, c.argv)
		}
	}
	want := [][]string{{"git", "branch", "-f", branchOf(f), "abc"}, {"cubic", "review", "--base", branchOf(f), "--json"}}
	if !reflect.DeepEqual(relevant, want) {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestCubicReviewRunsInADirectoryOtherThanTheRepo(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	runCubic(t, f, cubicJob(), "def", "")
	for _, c := range f.calls {
		if c.argv[0] == "cubic" && (c.dir == "/repo" || c.dir == "") {
			t.Fatalf("cubic ran in %q", c.dir)
		}
	}
}

func TestSecondRunOnANewCommitBranchesFromTheCommitOfTheFirstRun(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{}})}
	home := t.TempDir()
	runCubic(t, f, cubicJob(), "first", home)
	runCubic(t, f, cubicJob(), "second", home)
	var branches [][]string
	for _, c := range f.calls {
		if c.is("git", "branch", "-f") {
			branches = append(branches, c.argv)
		}
	}
	if len(branches) != 2 || branches[0][4] != "abc" || branches[1][4] != "first" || branches[0][3] == branches[1][3] {
		t.Fatalf("branches %v: want one per run, from abc then from first", branches)
	}
}

func TestIssuesWithTheSameFileAndTitleShareOneFingerprint(t *testing.T) {
	t.Parallel()
	other := map[string]any{"priority": "P1", "file": "src/a.py", "line": 40, "title": "Null deref", "description": "y is None"}
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue, other}})}
	res := runCubic(t, f, cubicJob(), "def", "")
	if len(res.findings) != 2 || res.findings[0]["fingerprint"] != res.findings[1]["fingerprint"] {
		t.Fatalf("findings %v", res.findings)
	}
	if got := res.findings[0]["fingerprint"].(string); !strings.HasPrefix(got, "cubic:") || len(got) != len("cubic:")+16 {
		t.Fatalf("fingerprint %q", got)
	}
}

func TestIssueWithoutALineHasADetailHeadedByTheFileAlone(t *testing.T) {
	t.Parallel()
	issue := map[string]any{"priority": "P2", "file": "src/b.py", "title": "Unused", "description": "y unused"}
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{issue}})}
	res := runCubic(t, f, cubicJob(), "def", "")
	if len(res.findings) != 1 || res.findings[0]["detail"] != "src/b.py\n\ny unused" {
		t.Fatalf("findings %v", res.findings)
	}
}

func TestLongDescriptionIsCutAt4000Characters(t *testing.T) {
	t.Parallel()
	issue := map[string]any{"priority": "P2", "file": "f", "title": "t", "description": strings.Repeat("é", 5000)}
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{issue}})}
	res := runCubic(t, f, cubicJob(), "def", "")
	if got := res.findings[0]["detail"].(string); got != "f\n\n"+strings.Repeat("é", 4000) {
		t.Fatalf("detail has %d characters", len([]rune(got)))
	}
}

func TestBaseBranchIsDeletedAfterTheCubicReview(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	runCubic(t, f, cubicJob(), "def", "")
	var relevant []string
	for _, c := range f.calls {
		switch {
		case c.is("git", "branch", "-D", branchOf(f)):
			relevant = append(relevant, "delete")
		case c.is("cubic", "review", "--base", branchOf(f), "--json"):
			relevant = append(relevant, "review")
		}
	}
	if !reflect.DeepEqual(relevant, []string{"review", "delete"}) {
		t.Fatalf("order %v", relevant)
	}
}

func TestDetachedCheckoutIsRemovedAfterTheCubicReview(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	runCubic(t, f, cubicJob(), "def", "")
	reviewAt, reviewDir := -1, ""
	for i, c := range f.calls {
		if c.argv[0] == "cubic" {
			reviewAt, reviewDir = i, c.dir
		}
	}
	var removals [][]string
	for _, c := range f.calls[reviewAt+1:] {
		if c.is("git", "worktree", "remove", "--force") {
			removals = append(removals, c.argv)
		}
	}
	if !reflect.DeepEqual(removals, [][]string{{"git", "worktree", "remove", "--force", reviewDir}}) {
		t.Fatalf("removals %v after the review in %q", removals, reviewDir)
	}
}

func TestCheckoutFolderIsGoneAfterTheRunEvenWhenGitLeavesItBehind(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{}})}
	runCubic(t, f, cubicJob(), "def", "")
	for _, c := range f.calls {
		if c.is("git", "worktree", "add") {
			if exists(c.argv[4]) {
				t.Fatalf("checkout folder %s was left behind", c.argv[4])
			}
			return
		}
	}
	t.Fatal("no worktree was added")
}

func TestFailedGitBranchFailsTheRunWithoutCubicAndRecordsNoCommit(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: func(c call) (int, string, string) {
		if c.is("git", "branch") {
			return 128, "", "fatal"
		}
		return 0, "", ""
	}}
	res := runCubic(t, f, cubicJob(), "def", "")
	for _, c := range f.calls {
		if c.argv[0] == "cubic" {
			t.Fatalf("cubic ran after the branch failed: %v", f.calls)
		}
	}
	if res.code == 0 || exists(lastRecord(res.home)) || res.wrote {
		t.Fatalf("code %d, recorded %v, wrote %v", res.code, exists(lastRecord(res.home)), res.wrote)
	}
}

func TestFailedWorktreeAddFailsTheRunWithoutBranchOrCubicAndRecordsNoCommit(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: func(c call) (int, string, string) {
		if c.is("git", "worktree", "add") {
			return 128, "", "fatal"
		}
		return 0, "", ""
	}}
	res := runCubic(t, f, cubicJob(), "def", "")
	for _, c := range f.calls {
		if c.is("git", "branch") || c.argv[0] == "cubic" {
			t.Fatalf("ran %v after the worktree add failed", c.argv)
		}
	}
	if res.code == 0 || exists(lastRecord(res.home)) {
		t.Fatalf("code %d, recorded %v", res.code, exists(lastRecord(res.home)))
	}
}

func TestFailedCubicReviewStillDeletesTheBaseBranchAndRemovesTheCheckout(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: func(c call) (int, string, string) {
		if c.argv[0] == "git" {
			return 0, "", ""
		}
		return 2, "", "boom"
	}}
	res := runCubic(t, f, cubicJob(), "def", "")
	reviewDir := ""
	var cleanup [][]string
	for _, c := range f.calls {
		if c.argv[0] == "cubic" {
			reviewDir = c.dir
		}
		if c.is("git", "branch", "-D") || c.is("git", "worktree", "remove") {
			cleanup = append(cleanup, c.argv)
		}
	}
	want := [][]string{{"git", "branch", "-D", branchOf(f)}, {"git", "worktree", "remove", "--force", reviewDir}}
	if !reflect.DeepEqual(cleanup, want) || res.code != 1 {
		t.Fatalf("code %d, cleanup %v", res.code, cleanup)
	}
}

func TestFailedGitBranchStillRemovesTheDetachedCheckout(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: func(c call) (int, string, string) {
		if c.is("git", "branch") {
			return 128, "", "fatal"
		}
		return 0, "", ""
	}}
	runCubic(t, f, cubicJob(), "def", "")
	checkout := ""
	var removals [][]string
	for _, c := range f.calls {
		if c.is("git", "worktree", "add") {
			checkout = c.argv[4]
		}
		if c.is("git", "worktree", "remove") {
			removals = append(removals, c.argv)
		}
	}
	if !reflect.DeepEqual(removals, [][]string{{"git", "worktree", "remove", "--force", checkout}}) {
		t.Fatalf("removals %v for %q", removals, checkout)
	}
}

func TestCubicJSONWithoutAnIssuesListFailsTheRunAndRecordsNoCommit(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: func(c call) (int, string, string) {
		if c.argv[0] == "git" {
			return 0, "", ""
		}
		return 0, `{"error": "no review"}`, ""
	}}
	res := runCubic(t, f, cubicJob(), "def", "")
	if res.code != 1 || exists(lastRecord(res.home)) || res.wrote {
		t.Fatalf("code %d, recorded %v, wrote %v", res.code, exists(lastRecord(res.home)), res.wrote)
	}
}

// A command that cannot start (a missing cubic) is the runner's status -1 plus the reason.
func startFailure(c call) (int, string, string) {
	if c.argv[0] == "git" {
		return 0, "", ""
	}
	return -1, "", "cubic: executable file not found in $PATH"
}

func TestCubicCallThatCannotStartStillCleansUpTheBranchAndTheCheckout(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: startFailure}
	runCubic(t, f, cubicJob(), "def", "")
	checkout := ""
	reviewAt := -1
	for i, c := range f.calls {
		if c.is("git", "worktree", "add") {
			checkout = c.argv[4]
		}
		if c.argv[0] == "cubic" {
			reviewAt = i
		}
	}
	var after [][]string
	for _, c := range f.calls[reviewAt+1:] {
		after = append(after, c.argv)
	}
	want := [][]string{{"git", "branch", "-D", branchOf(f)}, {"git", "worktree", "remove", "--force", checkout}}
	if !reflect.DeepEqual(after, want) {
		t.Fatalf("after cubic: %v", after)
	}
}

func TestCubicCallThatCannotStartNeverSucceedsAndRecordsNoCommit(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: startFailure}
	res := runCubic(t, f, cubicJob(), "def", "")
	if res.code != 1 || exists(lastRecord(res.home)) || res.wrote {
		t.Fatalf("code %d, recorded %v, wrote %v", res.code, exists(lastRecord(res.home)), res.wrote)
	}
	if !strings.Contains(res.stderr, "cubic") {
		t.Fatalf("stderr does not name the failure: %q", res.stderr)
	}
}

func TestSuccessfulReviewRecordsTheCommitAndTheNextRunOnItSkipsCubic(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{p1Issue}})}
	home := t.TempDir()
	runCubic(t, f, cubicJob(), "def", home)
	if got := recorded(t, home); got != "def" {
		t.Fatalf("recorded %q", got)
	}
	before := len(f.calls)
	res := runCubic(t, f, cubicJob(), "def", home)
	if len(f.calls) != before || res.code != 0 || len(res.findings) != 0 {
		t.Fatalf("second run on the same commit ran %v", f.calls[before:])
	}
}

func TestCubicRunsWithAutoupdateAndLSPDownloadDisabled(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{}})}
	runCubic(t, f, cubicJob(), "def", "")
	for _, c := range f.calls {
		got := strings.Join(c.env, "\n")
		if !strings.Contains(got, "CUBIC_DISABLE_AUTOUPDATE=1") || !strings.Contains(got, "CUBIC_DISABLE_LSP_DOWNLOAD=1") {
			t.Fatalf("%v ran without the cubic switches", c.argv)
		}
	}
}

func TestConfiguredCubicCommandReplacesTheDefault(t *testing.T) {
	t.Parallel()
	job := map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{"since": "abc", "cubic": "/opt/cubic"}}
	f := &fakeRunner{}
	runCubic(t, f, job, "def", "")
	for _, c := range f.calls {
		if c.is("/opt/cubic", "review", "--base", branchOf(f), "--json") {
			return
		}
	}
	t.Fatalf("calls %v", f.calls)
}

func TestJobNameThatIsNotAPlainNameIsRefusedBeforeAnyStateIsTouched(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"../escape", "a/b", "..", "", "UPPER", "-lead"} {
		f := &fakeRunner{}
		job := map[string]any{"name": name, "adapter": "cubic", "config": map[string]any{"since": "abc"}}
		home := t.TempDir()
		res := runCubic(t, f, job, "def", home)
		if res.code != 1 || len(f.calls) != 0 || res.wrote || exists(filepath.Join(home, "jobs")) {
			t.Errorf("name %q: code %d, calls %v, wrote %v", name, res.code, f.calls, res.wrote)
		}
	}
}

func TestMalformedIssueFailsTheRunWithoutFindingsOrRecord(t *testing.T) {
	t.Parallel()
	for name, issue := range map[string]any{
		"no title":       map[string]any{"priority": "P1", "file": "a", "description": "d"},
		"no description": map[string]any{"priority": "P1", "file": "a", "title": "t"},
		"not an object":  "oops",
	} {
		f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{issue}})}
		res := runCubic(t, f, cubicJob(), "def", "")
		if res.code != 1 || res.wrote || exists(lastRecord(res.home)) {
			t.Errorf("%s: code %d, wrote %v", name, res.code, res.wrote)
		}
	}
}

func TestRecordThatIsNotAnObjectFailsTheRunBeforeAnyProcess(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(lastRecord(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lastRecord(home), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{}
	res := runCubic(t, f, cubicJob(), "def", home)
	if res.code != 1 || len(f.calls) != 0 || res.wrote {
		t.Fatalf("code %d, calls %v, wrote %v", res.code, f.calls, res.wrote)
	}
}

func TestStaleWorktreeRecordsArePrunedBeforeTheCheckoutIsAdded(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{handle: withReport(map[string]any{"issues": []any{}})}
	runCubic(t, f, cubicJob(), "def", "")
	var order []string
	for _, c := range f.calls {
		switch {
		case c.is("git", "worktree", "prune"):
			order = append(order, "prune")
		case c.is("git", "worktree", "add"):
			order = append(order, "add")
		}
	}
	if !reflect.DeepEqual(order, []string{"prune", "add"}) {
		t.Fatalf("order %v", order)
	}
}
