package unit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// prepStopped prepares demo-1 once, then marks it stopped half way through its loop, as `stop` will.
func prepStopped(e *prepEnv) model.Run {
	e.t.Helper()
	e.mustPrepare()
	run := e.run("demo-1")
	run["phase"], run["stop_reason"] = "stopped", "bad approach"
	run["tdd"].(map[string]any)["step"] = "red"
	if err := model.SaveRun(e.home, run); err != nil {
		e.t.Fatal(err)
	}
	return run
}

func TestPrepareRefusesToOverwriteARunWithoutSupersede(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	before := e.run("demo-1")
	timed := len(e.tiers.runs)
	e.refuses(`run already exists for task "demo-1"; refusing to overwrite`)
	if e.run("demo-1")["run_id"] != before["run_id"] || len(e.tiers.runs) != timed || len(e.archives()) != 0 {
		t.Error("the refused prepare touched the existing run or timed the tiers")
	}
}

func TestSupersedeRefusesARunThatIsNotStopped(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"ready", "tdd", "qc", "paused", "local-verified"} {
		e := newPrep(t)
		e.mustPrepare()
		e.setPhase("demo-1", phase)
		before := e.run("demo-1")
		e.refuses(fmt.Sprintf("cannot supersede: run is %q; stop it first", phase), "--supersede")
		if e.run("demo-1")["run_id"] != before["run_id"] || e.run("demo-1")["phase"] != phase {
			t.Errorf("%s: the run changed", phase)
		}
		if len(e.archives()) != 0 || len(e.git.removed) != 0 || len(e.git.deleted) != 0 {
			t.Errorf("%s: archived %v, removed %v, deleted %v", phase, e.archives(), e.git.removed, e.git.deleted)
		}
	}
}

func TestStopThenSupersedeArchivesTheOldRunAndStartsFromScratch(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	old := prepStopped(e)
	old["lanes"] = []any{map[string]any{"unit": "u1", "branch": "t12/demo-1/u1"}}
	if err := model.SaveRun(e.home, old); err != nil {
		t.Fatal(err)
	}
	e.git.repos[e.repo] = append(e.git.repos[e.repo], "t12/demo-1/u1")
	e.refuses("refusing to overwrite")
	out := e.mustPrepare("--supersede")
	run := e.run("demo-1")
	if run["phase"] != "ready" || prepGet(run, "tdd", "step") != "analyzer" || run["run_id"] == old["run_id"] {
		t.Errorf("phase %v, step %v: the new run did not start from scratch", run["phase"], prepGet(run, "tdd", "step"))
	}
	archives := e.archives()
	if len(archives) != 1 {
		t.Fatalf("archived runs: %v", archives)
	}
	archive := strings.TrimSuffix(filepath.Base(archives[0]), ".json")
	if run["supersedes"] != archive || !strings.HasPrefix(archive, "demo-1.superseded-") {
		t.Errorf("supersedes = %v, archive %s", run["supersedes"], archive)
	}
	if _, err := os.Stat(filepath.Join(e.home, "runs", archive+".events.jsonl")); err != nil {
		t.Errorf("the old event log was not archived: %v", err)
	}
	var archived map[string]any
	data, _ := os.ReadFile(archives[0])
	if err := json.Unmarshal(data, &archived); err != nil || archived["phase"] != "stopped" || archived["run_id"] != old["run_id"] {
		t.Errorf("archived record: %v %v", archived, err)
	}
	events, err := model.ReadEvents(model.EventsPath(e.home, "demo-1"), "demo-1")
	if err != nil || len(events) != 1 || events[0]["type"] != "prepared" || prepGet(events[0], "detail", "supersedes") != archive {
		t.Errorf("new events %v, %v", events, err)
	}
	if !strings.Contains(out, "ready: task=demo-1") {
		t.Errorf("stdout %q", out)
	}
	worktree := filepath.Join(e.home, "worktrees", "demo-1")
	lane := filepath.Join(e.home, "worktrees", "demo-1@u1")
	if !slices.Contains(e.git.removed, worktree) || !slices.Contains(e.git.removed, lane) {
		t.Errorf("worktrees removed: %v", e.git.removed)
	}
	if !slices.Contains(e.git.deleted, "task/demo-1") || !slices.Contains(e.git.deleted, "t12/demo-1/u1") {
		t.Errorf("branches deleted: %v", e.git.deleted)
	}
	if e.git.worktrees[worktree] != "task/demo-1" {
		t.Errorf("the new worktree was not added: %v", e.git.worktrees)
	}
	if code, out, stderr := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify after supersede: exit %d %s %s", code, out, stderr)
	}
}

func TestSupersedeReplacesARunOfAnOlderVersionInAnyPhase(t *testing.T) {
	t.Parallel()
	// Version 4 is the run a factory without projects wrote: it has no `project`, so it is refused too.
	for _, version := range []int{3, 4} {
		for _, phase := range []string{"tdd", "paused", "qc", "local-verified"} {
			e := newPrep(t)
			prepSaveRaw(t, e, "demo-1", map[string]any{"version": version, "task_id": "demo-1", "run_id": "old", "phase": phase,
				"worktree": filepath.Join(e.home, "worktrees", "demo-1"), "branch": "task/demo-1",
				"tdd": map[string]any{"test_globs": []any{"tests/**"}}})
			e.refuses("refusing to overwrite")
			e.mustPrepare("--supersede")
			run := e.run("demo-1")
			if fmt.Sprint(run["version"]) != fmt.Sprint(model.Version) || fmt.Sprint(run["version"]) != "8" || run["phase"] != "ready" {
				t.Errorf("v%d %s: new run version %v, phase %v", version, phase, run["version"], run["phase"])
			}
			var archived map[string]any
			data, _ := os.ReadFile(e.archives()[0])
			if err := json.Unmarshal(data, &archived); err != nil || archived["phase"] != phase || archived["version"] != float64(version) {
				t.Errorf("v%d %s: archived record %v, %v", version, phase, archived, err)
			}
		}
	}
}

func TestARefusedSupersedeLeavesTheOldRunAlone(t *testing.T) {
	t.Parallel()
	cases := map[string]func(e *prepEnv){
		"slow unit tier": func(e *prepEnv) { e.tiers.duration["unit"] = 10.5 },
		"failing build": func(e *prepEnv) {
			e.setProfile(map[string]any{"test_build_command": []any{"go", "build"}})
			e.tiers.build = failedBuild()
		},
		"forbidden flags":  func(e *prepEnv) { e.setProfile(map[string]any{"lint_command": []any{"x", "--no-sandbox"}}) },
		"profile unusable": func(e *prepEnv) { e.git.files[".t12/project.json"] = "{" },
	}
	for name, change := range cases {
		e := newPrep(t)
		old := prepStopped(e)
		change(e)
		e.refuses("", "--supersede")
		if len(e.archives()) != 0 || len(e.git.removed) != 0 || len(e.git.deleted) != 0 {
			t.Errorf("%s: archived %v, removed %v, deleted %v", name, e.archives(), e.git.removed, e.git.deleted)
		}
		kept := e.run("demo-1")
		if kept["run_id"] != old["run_id"] || kept["phase"] != "stopped" {
			t.Errorf("%s: the old run changed: %v", name, kept["phase"])
		}
		if _, err := os.Stat(filepath.Join(e.home, "worktrees", "demo-1")); err != nil {
			t.Errorf("%s: the old worktree is gone: %v", name, err)
		}
		if _, err := os.Stat(model.EventsPath(e.home, "demo-1")); err != nil {
			t.Errorf("%s: the old event log is gone: %v", name, err)
		}
	}
}

func TestCarryWithoutSupersedeIsRefused(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.refuses("--carry only applies with --supersede", "--carry")
	e.untouched("demo-1")
	if len(e.tiers.runs) != 0 {
		t.Error("a tier ran before the refusal")
	}
	prepStopped(e)
	e.refuses("--carry only applies with --supersede", "--carry")
	if len(e.archives()) != 0 || e.run("demo-1")["phase"] != "stopped" {
		t.Error("the stopped run was replaced without --supersede")
	}
}

func prepEscalations() []any {
	return []any{
		map[string]any{"question": "the test is wrong, which fix?", "answer": "use fix A"},
		map[string]any{"question": "green: the test never reaches demo-1", "answer": nil},
	}
}

func TestSupersedeCarryKeepsTheAnswersTheOpenQuestionsAndTheUnfinishedWork(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"tiers": map[string]any{
		"unit": map[string]any{"command": []any{"go", "test", "./u"}, "globs": []any{"tests/unit/**"}},
		"e2e":  map[string]any{"command": []any{"go", "test", "./e"}, "globs": []any{"tests/e2e/**"}}}})
	old := prepStopped(e)
	old["escalations"] = prepEscalations()
	old["carried"] = map[string]any{"answers": []any{map[string]any{"question": "earlier?", "answer": "yes"}}}
	if err := model.SaveRun(e.home, old); err != nil {
		t.Fatal(err)
	}
	e.git.workDiff = "diff --git a/app.py b/app.py\n+# carried marker\n"
	e.mustPrepare("--supersede", "--carry")
	run := e.run("demo-1")
	carried, _ := run["carried"].(map[string]any)
	if carried == nil || carried["from"] != run["supersedes"] {
		t.Fatalf("carried = %v, supersedes = %v", carried, run["supersedes"])
	}
	if got := prepJSON(t, carried["answers"]); got != `[{"answer":"yes","question":"earlier?"},{"answer":"use fix A","question":"the test is wrong, which fix?"}]` {
		t.Errorf("answers = %s", got)
	}
	if got := prepStrings(carried["open_questions"]); !slices.Equal(got, []string{"green: the test never reaches demo-1"}) {
		t.Errorf("open_questions = %v", got)
	}
	patch, _ := carried["patch"].(map[string]any)
	if patch == nil || patch["name"] != "carried-"+run["supersedes"].(string)+".patch" {
		t.Fatalf("patch ref = %v", carried["patch"])
	}
	if data, err := os.ReadFile(patch["path"].(string)); err != nil || string(data) != e.git.workDiff {
		t.Errorf("patch file %q, %v", data, err)
	}
	if e.git.skip == nil || !e.git.skip("tests/unit/greet_test.go") || !e.git.skip("tests/e2e/x_test.go") || e.git.skip("app.py") {
		t.Error("the carried patch does not leave out every tier's test files")
	}
	if code, out, stderr := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify with the carried patch: exit %d %s %s", code, out, stderr)
	}
}

func TestSupersedeCarryLeavesOutTheTestFilesOfAPythonRun(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepSaveRaw(t, e, "demo-1", map[string]any{"version": 3, "task_id": "demo-1", "phase": "stopped",
		"worktree": filepath.Join(e.home, "worktrees", "demo-1"), "branch": "task/demo-1",
		"tdd": map[string]any{"test_globs": []any{"tests/**"}}})
	if err := os.MkdirAll(filepath.Join(e.home, "worktrees", "demo-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.git.workDiff = "diff\n"
	e.mustPrepare("--supersede", "--carry")
	if e.git.skip == nil || !e.git.skip("tests/test_greet.py") || e.git.skip("app.py") {
		t.Error("a Python run's test_globs were not used to leave out its tests")
	}
}

func TestSupersedeCarryWithNoUnfinishedWorkHasNoPatch(t *testing.T) {
	t.Parallel()
	for name, diff := range map[string]string{"empty": "", "blank": "  \n"} {
		e := newPrep(t)
		old := prepStopped(e)
		old["escalations"] = prepEscalations()
		if err := model.SaveRun(e.home, old); err != nil {
			t.Fatal(err)
		}
		e.git.workDiff = diff
		e.mustPrepare("--supersede", "--carry")
		carried, _ := e.run("demo-1")["carried"].(map[string]any)
		if carried == nil || carried["patch"] != nil || len(prepStrings(carried["open_questions"])) != 1 {
			t.Errorf("%s: carried = %v", name, carried)
		}
	}
}

func TestSupersedeWithoutCarryStartsClean(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	old := prepStopped(e)
	old["escalations"] = prepEscalations()
	if err := model.SaveRun(e.home, old); err != nil {
		t.Fatal(err)
	}
	e.git.workDiff = "diff --git a/app.py b/app.py\n"
	e.mustPrepare("--supersede")
	run := e.run("demo-1")
	if _, has := run["carried"]; has {
		t.Errorf("carried = %v, want none", run["carried"])
	}
	if e.git.skip != nil {
		t.Error("the old worktree was diffed without --carry")
	}
	if matches, _ := filepath.Glob(filepath.Join(e.home, "evidence", "demo-1", "carried-*")); len(matches) != 0 {
		t.Errorf("carried evidence: %v", matches)
	}
}

func TestPrepareRefusesABranchThatAlreadyExists(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.repos[e.repo] = append(e.git.repos[e.repo], "task/demo-1")
	e.refuses("branch already exists: task/demo-1")
	e.untouched("demo-1")
}

func TestASupersedeWhoseNewBranchNameIsTakenLeavesTheOldRunAlone(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepStopped(e)
	before := e.run("demo-1")
	e.git.repos[e.repo] = append(e.git.repos[e.repo], "taken")
	e.setTask(map[string]any{"branch": "taken"})
	e.refuses("branch already exists: taken", "--supersede")
	if e.run("demo-1")["run_id"] != before["run_id"] || len(e.archives()) != 0 || len(e.git.deleted) != 0 {
		t.Errorf("the refused supersede touched the old run: archives %v, deleted branches %v", e.archives(), e.git.deleted)
	}
}

func TestASupersedeMayReuseTheOldRunsOwnBranchName(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepStopped(e)
	e.mustPrepare("--supersede")
	if len(e.archives()) != 1 {
		t.Errorf("archives = %v, want the old run", e.archives())
	}
}
