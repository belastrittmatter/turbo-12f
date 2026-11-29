package wizard_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

func TestTakeLabelsEachIssueRunsIntakeOnceAndReportsEachIssue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	r := w.wizardIn(w.wd, "", "take", "5", "6", "7", "8", "123")
	if r.code != 0 {
		t.Fatal(r.all())
	}
	calls := w.log()
	var edits [][]string
	last := -1
	for i, c := range calls {
		if c.Tool == "gh" && len(c.Args) > 1 && c.Args[0] == "issue" {
			edits = append(edits, c.Args)
			last = i
		}
	}
	var want [][]string
	for _, n := range []string{"5", "6", "7", "8", "123"} {
		want = append(want, []string{"issue", "edit", n, "-R", "acme/shop", "--add-label", "factory"})
	}
	if !reflect.DeepEqual(edits, want) {
		t.Fatalf("labelled %v, want %v", edits, want)
	}
	intake := callsOf(calls, "t12-adapter")
	if len(intake) != 1 {
		t.Fatalf("intake ran %d times", len(intake))
	}
	state := filepath.Join(w.wd, "state")
	wantArgs := []string{"github-issues", "intake", "--repo", "acme/shop", "--label", "factory",
		"--out-dir", filepath.Join(state, "queue"), "--home", state}
	if intake[0].Exe != w.tool("t12-adapter") || !reflect.DeepEqual(intake[0].Args, wantArgs) {
		t.Fatalf("intake = %s %v, want %s %v", intake[0].Exe, intake[0].Args, w.tool("t12-adapter"), wantArgs)
	}
	if intake[0].Token != "tok-123" {
		t.Fatalf("intake got token %q, want the one gh printed", intake[0].Token)
	}
	if first := indexOf(t, calls, func(c wizardfake.Call) bool { return c.Tool == "t12-adapter" }); first < last {
		t.Fatal("intake ran before the last issue was labelled")
	}
	wantOut := []string{
		"issue 5: queued",
		"issue 6: skipped: no Acceptance criteria heading with a list",
		"issue 7: queued",
		"issue 8: skipped: left alone, a run exists in " + state,
		"issue 123: queued",
	}
	if got := lines(r.out); !reflect.DeepEqual(got, wantOut) {
		t.Fatalf("stdout = %q, want %q", got, wantOut)
	}
}

func TestTakeSaysSoWhenIntakeDidNotMentionAnIssueOrFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	r := w.wizardIn(w.wd, "", "take", "9")
	if r.code != 0 || !strings.HasPrefix(r.out, "issue 9: not queued; intake said: wrote gh-5: ") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}

	w = newWorld(t)
	w.workspace("main", nil)
	w.env["FAKE_INTAKE_FAIL"] = "rate limited"
	r = w.wizardIn(w.wd, "", "take", "5")
	if r.code != 1 || strings.TrimSpace(r.out) != "issue 5: not queued; intake said: rate limited" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
}

func TestTakeStopsAtAnIssueItCannotLabelAndNamesTheOnesAlreadyLabelled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.env["FAKE_FAIL"] = "issue edit 6"
	r := w.wizardIn(w.wd, "", "take", "5", "6", "7")
	want := "could not label issue 6: boom from issue edit 6; labelled but not run through intake: 5"
	if r.code != 1 || strings.TrimSpace(r.errOut) != want {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if len(callsOf(w.log(), "t12-adapter")) != 0 || len(callsOf(w.log(), "gh", "issue", "edit", "7")) != 0 {
		t.Fatal("take went on after a label failed")
	}
}

func TestTakeWithoutALoginExplainsAndChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.env["FAKE_NO_AUTH"] = "1"
	r := w.wizardIn(w.wd, "", "take", "5")
	if r.code != 1 || !strings.Contains(r.errOut, "no forge login found; run `gh auth login` and retry") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	for _, c := range w.log() {
		if c.Tool != "gh" || c.Args[0] != "auth" {
			t.Fatalf("take changed something without a login: %v", c)
		}
	}
}

func TestStatusSaysInOneSentencePerRunWhatTheRunNeeds(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.board(
		map[string]any{"task_id": "gh-1", "phase": "local-verified", "next": "human: merge"},
		map[string]any{"task_id": "gh-2", "phase": "paused", "next": "human: answer 'Which colour?'"},
		map[string]any{"task_id": "gh-3", "phase": "tdd", "next": "red: red"},
		map[string]any{"task_id": "gh-4", "phase": "stopped", "next": "stopped: budget spent"},
		map[string]any{"task_id": "gh-5", "phase": "stopped", "next": "stopped"},
		map[string]any{"task_id": "gh-6", "phase": "paused", "next": "human: resume (was green)"},
		map[string]any{"task_id": "gh-7", "phase": "qc", "next": nil},
	)
	r := w.wizard("status")
	if r.code != 0 {
		t.Fatal(r.all())
	}
	want := []string{
		"gh-1: finished and verified; deliver it.",
		"gh-2: waiting for you; answer 'Which colour?'.",
		"gh-3: still in progress (tdd); rerun the factory to keep it moving.",
		"gh-4: stopped (budget spent); report it.",
		"gh-5: stopped (stopped); report it.",
		"gh-6: waiting for you; resume (was green).",
		"gh-7: still in progress (qc); rerun the factory to keep it moving.",
	}
	if got := lines(r.out); !reflect.DeepEqual(got, want) {
		t.Fatalf("status =\n%q\nwant\n%q", got, want)
	}
	board := callsOf(w.log(), "t12", "board")
	if len(board) != 1 || board[0].Exe != w.tool("t12") ||
		!reflect.DeepEqual(board[0].Args, []string{"board", "--home", filepath.Join(w.wd, "state"), "--json"}) {
		t.Fatalf("board call = %v", board)
	}
}

func TestStatusWithNoRunsSuggestsTake(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.board()
	r := w.wizard("status")
	got := lines(r.out)
	if r.code != 0 || len(got) != 1 || !strings.Contains(got[0], "take") {
		t.Fatalf("code %d: %q", r.code, r.all())
	}
}

func TestStatusSaysWhenTheBoardCannotBeRead(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.env["FAKE_FAIL"] = "t12 board"
	if r := w.wizard("status"); r.code != 1 || !strings.Contains(r.errOut, "could not read the board: boom from t12 board") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	delete(w.env, "FAKE_FAIL")
	os.WriteFile(filepath.Join(w.state, "board.json"), []byte("not json"), 0o644)
	if r := w.wizard("status"); r.code != 1 || !strings.Contains(r.errOut, "could not read the board: ") || r.out != "" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
}

func TestBadArgumentsExitTwoBeforeAnythingRuns(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{}, {"nonsense"}, {"take"}, {"take", "abc"}, {"deliver"}, {"deliver", "7", "8"},
		{"answer", "x"}, {"status", "--now"}, {"setup", "--no-such-flag"}, {"status", "extra"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.workspace("main", nil)
			r := w.wizard(args...)
			if r.code != 2 || r.errOut == "" || len(w.log()) != 0 {
				t.Fatalf("code %d, %d calls: %s", r.code, len(w.log()), r.all())
			}
		})
	}
}

func TestHelpExitsZero(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if r := w.wizard("setup", "-h"); r.code != 0 || !strings.Contains(r.out, "project-repo") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
}
