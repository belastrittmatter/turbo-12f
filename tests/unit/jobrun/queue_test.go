package jobrun_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/queue"
)

// fakeHost answers git and prepare from tables and records what it was asked.
type fakeHost struct {
	merged   map[string]bool // "candidate base" -> ancestor
	refuse   map[string]string
	launch   error
	asked    []string
	prepared []string
}

func (h *fakeHost) IsAncestor(commit, ref string) bool {
	h.asked = append(h.asked, commit+" "+ref)
	return h.merged[commit+" "+ref]
}

func (h *fakeHost) Prepare(home, taskPath string) (bool, string, error) {
	if h.launch != nil {
		return false, "", h.launch
	}
	id := strings.TrimSuffix(filepath.Base(taskPath), ".json")
	h.prepared = append(h.prepared, id)
	if msg, bad := h.refuse[id]; bad {
		return false, msg, nil
	}
	return true, "", nil
}

func task(id string, touches []string, dependsOn ...string) queue.Task {
	return queue.Task{ID: id, Path: "/q/" + id + ".json", Touches: touches, DependsOn: dependsOn}
}

func run(id, phase string, touches ...string) queue.Run {
	return queue.Run{TaskID: id, Phase: phase, Base: "main", Candidate: "cand-" + id, Touches: touches}
}

// pass runs one admission pass and returns its output lines.
func pass(t *testing.T, h *fakeHost, runs []queue.Run, tasks []queue.Task, max int) []string {
	t.Helper()
	var out bytes.Buffer
	if err := queue.Admit(h, "/home", runs, tasks, max, &out); err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if out.Len() == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

func expectLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("lines:\n got %q\nwant %q", got, want)
	}
}

func TestATaskThatCollidesWithNothingStartsAndClaimsItsTouches(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	got := pass(t, h, nil, []queue.Task{task("a", []string{"app.py"}), task("b", []string{"app.py"}), task("c", []string{"docs"})}, 5)
	expectLines(t, got, "started a", "waiting b: touches overlap a", "started c")
	expect(t, h.prepared, []string{"a", "c"})
}

func expect(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheQueueScenarioFromTheCoreCliTestPlaysOutOverFivePasses(t *testing.T) {
	t.Parallel()
	h := &fakeHost{merged: map[string]bool{}}
	tasks := []queue.Task{
		task("q-a", []string{"app.py", "tests"}), task("q-b", []string{"app.py"}), task("q-c", []string{"docs"}),
		task("q-d", []string{"lib"}, "q-a"), task("q-e", []string{"app.py"}),
	}
	runs := []queue.Run(nil)
	expectLines(t, pass(t, h, runs, tasks, 2),
		"started q-a", "waiting q-b: touches overlap q-a", "started q-c",
		"waiting q-d: depends on q-a, not merged yet", "waiting q-e: touches overlap q-a")
	runs = []queue.Run{run("q-a", "prepared", "app.py", "tests"), run("q-c", "prepared", "docs")}
	expectLines(t, pass(t, h, runs, tasks, 2),
		"waiting q-b: touches overlap q-a", "waiting q-d: depends on q-a, not merged yet", "waiting q-e: touches overlap q-a")
	runs[0].Phase = "local-verified"
	expectLines(t, pass(t, h, runs, tasks, 2)[:1], "waiting q-b: touches overlap q-a")
	h.merged["cand-q-a main"] = true
	expectLines(t, pass(t, h, runs, tasks, 2),
		"started q-b", "waiting q-d: at capacity (2 active)", "waiting q-e: touches overlap q-b")
	runs = append(runs, run("q-b", "prepared", "app.py"))
	runs[1].Phase = "stopped"
	expectLines(t, pass(t, h, runs, tasks, 2), "started q-d", "waiting q-e: touches overlap q-b")
}

func TestATaskWaitsForEveryTaskItDependsOnToBeLocalVerifiedAndMerged(t *testing.T) {
	t.Parallel()
	h := &fakeHost{merged: map[string]bool{"cand-m main": true}}
	runs := []queue.Run{run("m", "local-verified", "x"), run("v", "local-verified", "y"), run("p", "prepared", "z")}
	tasks := []queue.Task{
		task("none", []string{"a"}, "ghost"),
		task("two", []string{"b"}, "m", "v", "p", "ghost"),
		task("ok", []string{"c"}, "m"),
	}
	expectLines(t, pass(t, h, runs, tasks, 9),
		"waiting none: depends on ghost, not merged yet",
		"waiting two: depends on v, p, ghost, not merged yet",
		"started ok")
}

func TestARunThatIsNotLocalVerifiedIsNeverAskedAboutMerging(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	pass(t, h, []queue.Run{run("a", "prepared"), run("b", "stopped"), run("c", "local-verified")}, nil, 3)
	expect(t, h.asked, []string{"cand-c main"})
}

func TestAMergedRunReleasesItsTouchesAndAStoppedRunToo(t *testing.T) {
	t.Parallel()
	h := &fakeHost{merged: map[string]bool{"cand-m main": true}}
	runs := []queue.Run{run("m", "local-verified", "app.py"), run("s", "stopped", "lib"), run("u", "local-verified", "docs")}
	tasks := []queue.Task{task("t1", []string{"app.py"}), task("t2", []string{"lib"}), task("t3", []string{"docs"})}
	expectLines(t, pass(t, h, runs, tasks, 9), "started t1", "started t2", "waiting t3: touches overlap u")
}

func TestALocalVerifiedRunThatIsNotMergedKeepsItsClaimButFreesACapacitySlot(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	runs := []queue.Run{run("a", "local-verified", "app.py"), run("b", "prepared", "lib")}
	tasks := []queue.Task{task("t1", []string{"app.py"}), task("t2", []string{"docs"}), task("t3", []string{"more"})}
	expectLines(t, pass(t, h, runs, tasks, 2),
		"waiting t1: touches overlap a", "started t2", "waiting t3: at capacity (2 active)")
}

func TestCapacityCountsEveryRunThatIsNeitherStoppedNorLocalVerified(t *testing.T) {
	t.Parallel()
	phases := []string{"prepared", "tdd", "qc", "paused", "unadmitted", "verifying"}
	var runs []queue.Run
	for _, p := range phases {
		runs = append(runs, run("r-"+p, p, "own-"+p))
	}
	runs = append(runs, run("s", "stopped", "x"), run("l", "local-verified", "y"))
	h := &fakeHost{}
	expectLines(t, pass(t, h, runs, []queue.Task{task("t", []string{"free"})}, 6), "waiting t: at capacity (6 active)")
	expectLines(t, pass(t, h, runs, []queue.Task{task("t", []string{"free"})}, 7), "started t")
}

func TestAStartedTaskCountsAgainstCapacityWithinTheSamePass(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	got := pass(t, h, nil, []queue.Task{task("a", []string{"x"}), task("b", []string{"y"}), task("c", []string{"z"})}, 2)
	expectLines(t, got, "started a", "started b", "waiting c: at capacity (2 active)")
}

func TestAMaxOfZeroStartsNothing(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	expectLines(t, pass(t, h, nil, []queue.Task{task("a", []string{"x"})}, 0), "waiting a: at capacity (0 active)")
	expect(t, h.prepared, nil)
}

func TestTheReasonsAreReportedInOrderDependsThenTouchesThenCapacity(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	runs := []queue.Run{run("a", "prepared", "app.py")}
	expectLines(t, pass(t, h, runs, []queue.Task{task("t", []string{"app.py"}, "ghost")}, 1),
		"waiting t: depends on ghost, not merged yet")
	expectLines(t, pass(t, h, runs, []queue.Task{task("t", []string{"app.py"})}, 1),
		"waiting t: touches overlap a")
	expectLines(t, pass(t, h, runs, []queue.Task{task("t", []string{"free"})}, 1),
		"waiting t: at capacity (1 active)")
}

func TestATaskThatAlreadyHasARunIsNeverPreparedAgain(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	runs := []queue.Run{run("a", "stopped"), run("b", "local-verified"), run("c", "prepared")}
	got := pass(t, h, runs, []queue.Task{task("a", nil), task("b", nil), task("c", nil)}, 9)
	if got != nil || h.prepared != nil {
		t.Errorf("lines %q, prepared %q; want nothing", got, h.prepared)
	}
}

func TestTwoOverlappingTasksInOnePassStartOnlyTheFirst(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	got := pass(t, h, nil, []queue.Task{task("a", []string{"lib/x"}), task("b", []string{"lib"}), task("c", []string{"lib/x/y"})}, 9)
	expectLines(t, got, "started a", "waiting b: touches overlap a", "waiting c: touches overlap a")
}

func TestATaskWithMalformedTouchesWaitsForEveryRunAndClaimsEverything(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	expectLines(t, pass(t, h, []queue.Run{run("a", "prepared", "app.py"), run("b", "prepared", "lib")},
		[]queue.Task{task("bad", nil)}, 9), "waiting bad: touches overlap a, b")
	// Nothing is running: the malformed task goes on to prepare, which refuses it. A refused task claims nothing.
	h = &fakeHost{refuse: map[string]string{"bad": "touches must be a list"}}
	expectLines(t, pass(t, h, nil, []queue.Task{task("bad", nil), task("good", []string{"x"})}, 9),
		"failed bad: touches must be a list", "started good")
}

func TestARunWithNoTouchesClaimsEverything(t *testing.T) {
	t.Parallel()
	h := &fakeHost{}
	expectLines(t, pass(t, h, []queue.Run{{TaskID: "a", Phase: "prepared", Base: "main"}},
		[]queue.Task{task("t", []string{"anything"})}, 9), "waiting t: touches overlap a")
}

func TestAFailedPrepareIsReportedWithItsMessageAndClaimsNothing(t *testing.T) {
	t.Parallel()
	h := &fakeHost{refuse: map[string]string{"a": "  touches must be a non-empty list\n"}}
	got := pass(t, h, nil, []queue.Task{task("a", []string{"x"}), task("b", []string{"x"})}, 1)
	expectLines(t, got, "failed a: touches must be a non-empty list", "started b")
}

func TestAPrepareThatCannotBeStartedStopsThePass(t *testing.T) {
	t.Parallel()
	h := &fakeHost{launch: errors.New("cannot run /x/t12")}
	var out bytes.Buffer
	err := queue.Admit(h, "/home", nil, []queue.Task{task("a", []string{"x"}), task("b", []string{"y"})}, 9, &out)
	if err == nil || !strings.Contains(err.Error(), "cannot run") || out.Len() != 0 {
		t.Errorf("error %v, output %q", err, out.String())
	}
}

func TestAnUnmergedRunIsAskedAboutItsOwnBaseAndCandidate(t *testing.T) {
	t.Parallel()
	h := &fakeHost{merged: map[string]bool{"c9 develop": true}}
	r := queue.Run{TaskID: "a", Phase: "local-verified", Base: "develop", Candidate: "c9"}
	expectLines(t, pass(t, h, []queue.Run{r}, []queue.Task{task("t", []string{"x"}, "a")}, 9), "started t")
	expect(t, h.asked, []string{"c9 develop"})
}

func TestNormalizeTurnsTouchesIntoCleanPathsAndRefusesWhatIsNotAListOfStrings(t *testing.T) {
	t.Parallel()
	got := queue.Normalize([]any{"./app.py", "a//b/", "lib/../x", "."})
	expect(t, got, []string{"app.py", "a/b", "x", "."})
	expect(t, queue.Normalize([]string{"./a"}), []string{"a"})
	for name, v := range map[string]any{"a string": "app.py", "null": nil, "mixed": []any{"a", 5}, "object": map[string]any{}} {
		if got := queue.Normalize(v); got != nil {
			t.Errorf("%s: Normalize = %v, want nil", name, got)
		}
	}
}

func TestOverlapsIsEqualityOrNestingInEitherDirection(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		a, b []string
		want bool
	}{
		"equal":                 {[]string{"app.py"}, []string{"app.py"}, true},
		"a inside b":            {[]string{"lib/x/y.py"}, []string{"lib"}, true},
		"b inside a":            {[]string{"lib"}, []string{"lib/x/y.py"}, true},
		"one of many":           {[]string{"a", "b"}, []string{"c", "b/c"}, true},
		"siblings":              {[]string{"lib/a"}, []string{"lib/b"}, false},
		"a prefix of a name":    {[]string{"app"}, []string{"app.py"}, false},
		"a name prefix, deep":   {[]string{"lib"}, []string{"library/x"}, false},
		"disjoint":              {[]string{"a"}, []string{"b"}, false},
		"empty lists":           {[]string{}, []string{"a"}, false},
		"a missing":             {nil, []string{"a"}, true},
		"b missing":             {[]string{"a"}, nil, true},
		"both missing":          {nil, nil, true},
		"dot is not everything": {[]string{"."}, []string{"app.py"}, false},
	} {
		if got := queue.Overlaps(c.a, c.b); got != c.want {
			t.Errorf("%s: Overlaps(%v, %v) = %v, want %v", name, c.a, c.b, got, c.want)
		}
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRunsReadsRunRecordsInFileNameOrderAndIgnoresSupersededOnes(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	runs := filepath.Join(home, "runs")
	writeFile(t, filepath.Join(runs, "b.json"), `{"task_id": "b", "phase": "tdd", "base": "main", "touches": ["x"], "candidate": null}`)
	writeFile(t, filepath.Join(runs, "a.json"), `{"task_id": "a", "phase": "local-verified", "base": "develop", "touches": ["./y"], "candidate": {"commit": "c1"}}`)
	writeFile(t, filepath.Join(runs, "a.superseded-1700000000.json"), `{"task_id": "a", "phase": "stopped", "touches": ["z"]}`)
	writeFile(t, filepath.Join(runs, "a.events.jsonl"), `not json at all`)
	writeFile(t, filepath.Join(runs, "a.lock"), ``)
	writeFile(t, filepath.Join(runs, "notes.txt"), `ignored`)
	got, err := queue.LoadRuns(home)
	want := []queue.Run{
		{TaskID: "a", Phase: "local-verified", Base: "develop", Candidate: "c1", Touches: []string{"y"}},
		{TaskID: "b", Phase: "tdd", Base: "main", Touches: []string{"x"}},
	}
	if err != nil || len(got) != 2 || !equalRuns(got, want) {
		t.Errorf("LoadRuns = %+v, %v; want %+v", got, err, want)
	}
}

func equalRuns(a, b []queue.Run) bool {
	for i := range a {
		if a[i].TaskID != b[i].TaskID || a[i].Phase != b[i].Phase || a[i].Base != b[i].Base ||
			a[i].Candidate != b[i].Candidate || !slices.Equal(a[i].Touches, b[i].Touches) {
			return false
		}
	}
	return true
}

func TestLoadRunsRefusesARecordItCannotReadAndKeepsMissingTouchesAsNone(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"not json":      `{nope`,
		"no task id":    `{"phase": "tdd"}`,
		"no phase":      `{"task_id": "a"}`,
		"not an object": `[]`,
	} {
		home := t.TempDir()
		writeFile(t, filepath.Join(home, "runs", "a.json"), text)
		if _, err := queue.LoadRuns(home); err == nil {
			t.Errorf("%s: LoadRuns accepted %s", name, text)
		}
	}
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "runs", "a.json"), `{"task_id": "a", "phase": "tdd", "touches": [1, 2]}`)
	got, err := queue.LoadRuns(home)
	if err != nil || len(got) != 1 || got[0].Touches != nil {
		t.Errorf("LoadRuns = %+v, %v; want touches nil", got, err)
	}
	if _, err := queue.LoadRuns(t.TempDir()); err == nil {
		t.Error("a home without runs/ was accepted")
	}
}

func TestLoadTasksReadsJSONFilesInFileNameOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "b.json"), `{"id": "q-b", "touches": ["./app.py"], "depends_on": ["q-a", 5, "q-c"]}`)
	writeFile(t, filepath.Join(dir, "a.json"), `{"id": "q-a", "touches": "app.py"}`)
	writeFile(t, filepath.Join(dir, "c.json"), `{"title": "no id"}`)
	writeFile(t, filepath.Join(dir, "readme.md"), `ignored`)
	writeFile(t, filepath.Join(dir, "d.json.bak"), `ignored`)
	got, err := queue.LoadTasks(dir)
	if err != nil || len(got) != 3 {
		t.Fatalf("LoadTasks = %+v, %v", got, err)
	}
	if got[0].ID != "q-a" || got[0].Touches != nil || got[0].Path != filepath.Join(dir, "a.json") {
		t.Errorf("first task = %+v", got[0])
	}
	if got[1].ID != "q-b" || !slices.Equal(got[1].Touches, []string{"app.py"}) || !slices.Equal(got[1].DependsOn, []string{"q-a", "q-c"}) {
		t.Errorf("second task = %+v", got[1])
	}
	if got[2].ID != "None" {
		t.Errorf("a task with no id is %q, want None", got[2].ID)
	}
}

func TestLoadTasksRefusesAFileThatIsNotJSONAndAMissingFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.json"), `{nope`)
	if _, err := queue.LoadTasks(dir); err == nil {
		t.Error("a task file that is not JSON was accepted")
	}
	if _, err := queue.LoadTasks(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing queue folder was accepted")
	}
}
