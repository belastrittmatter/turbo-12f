package e2e

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectsProject is a toy repo with two projects: alpha, which has a unit tier, and beta,
// which is declared and not started (no tiers).
func projectsProject(t *testing.T) *prepProject {
	t.Helper()
	p := newPrepProject(t, map[string]any{"unit": prepTier("true")})
	p.commitRawProfile(map[string]any{"version": 3, "projects": map[string]any{
		"alpha": map[string]any{"paths": []any{"alpha/**"}, "tiers": map[string]any{"unit": prepTier("true")}},
		"beta":  map[string]any{"paths": []any{"beta/**"}},
	}})
	return p
}

func (p *prepProject) commitRawProfile(profile map[string]any) {
	data, _ := json.Marshal(profile)
	prepWriteIn(p.t, filepath.Join(p.repo, ".t12", "project.json"), string(data))
	p.commitVerifySkills(data)
	prepGitIn(p.t, p.repo, "add", ".")
	prepGitIn(p.t, p.repo, "commit", "-qm", "profile")
}

func (p *prepProject) setTask(extra map[string]any) {
	task := map[string]any{"id": "demo-1", "title": "toy", "base": "main",
		"acceptance_criteria": []any{"it works"},
		"static":              []any{map[string]any{"name": "unit", "command": []any{"true"}}}}
	maps.Copy(task, extra)
	data, _ := json.Marshal(task)
	prepWriteIn(p.t, p.taskPath, string(data))
}

func (p *prepProject) runRecord() map[string]any {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.home, "runs", "demo-1.json"))
	if err != nil {
		p.t.Fatal(err)
	}
	var run map[string]any
	if err := json.Unmarshal(data, &run); err != nil {
		p.t.Fatal(err)
	}
	return run
}

func TestATaskOfAProjectWithTiersIsPreparedAndTheRunRecordsTheProject(t *testing.T) {
	t.Parallel()
	p := projectsProject(t)
	p.setTask(map[string]any{"project": "alpha", "touches": []any{"alpha/src"}})
	out, _ := p.prepare(0)
	if !strings.Contains(out, "ready: task=demo-1") {
		t.Fatalf("prepare:\n%s", out)
	}
	run := p.runRecord()
	if run["project"] != "alpha" || run["version"] != float64(8) {
		t.Errorf("project %v version %v", run["project"], run["version"])
	}
	if paths, _ := run["project_paths"].([]any); len(paths) != 1 || paths[0] != "alpha/**" {
		t.Errorf("project_paths %v", run["project_paths"])
	}
}

func TestATaskThatDoesNotFitItsProjectIsRefusedAtPrepare(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		task map[string]any
		want string
	}{
		"a project with no tiers":      {map[string]any{"project": "beta"}, "project beta has no tiers yet"},
		"touches in the other project": {map[string]any{"project": "alpha", "touches": []any{"beta/src"}}, `touches "beta/src" is outside the paths of project alpha`},
		"no project":                   {map[string]any{}, "task names no project: set project to one of alpha, beta"},
		"a project the profile lacks":  {map[string]any{"project": "gamma"}, "unknown project gamma"},
	} {
		p := projectsProject(t)
		p.setTask(c.task)
		out, _ := p.prepare(1)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: prepare said:\n%s\nwant %q", name, out, c.want)
		}
		p.leftNothing()
	}
}

func TestAVersionTwoProfileIsRefusedAtPrepare(t *testing.T) {
	t.Parallel()
	p := projectsProject(t)
	p.commitRawProfile(map[string]any{"version": 2, "tiers": map[string]any{"unit": prepTier("true")}})
	out, _ := p.prepare(1)
	if !strings.Contains(out, `version 2 is no longer read; set "version" to 3`) {
		t.Errorf("prepare said:\n%s", out)
	}
	p.leftNothing()
}

func TestARunOfAnOlderVersionIsRefusedAndSupersededByPrepare(t *testing.T) {
	t.Parallel()
	p := projectsProject(t)
	p.setTask(map[string]any{"project": "alpha"})
	p.prepare(0)
	path := filepath.Join(p.home, "runs", "demo-1.json")
	run := p.runRecord()
	run["version"] = 4
	delete(run, "project")
	data, _ := json.Marshal(run)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := p.t12(1, "status", "--home", p.home, "--task-id", "demo-1")
	if !strings.Contains(out, "unsupported run version: 4; supersede the run (prepare --supersede)") {
		t.Errorf("status said:\n%s", out)
	}
	// The branch and worktree of the old run are the new run's to reuse.
	out, _ = p.prepare(0, "--supersede")
	if !strings.Contains(out, "ready: task=demo-1") {
		t.Fatalf("supersede:\n%s", out)
	}
	if run := p.runRecord(); run["version"] != float64(8) || run["project"] != "alpha" {
		t.Errorf("version %v project %v", run["version"], run["project"])
	}
}
