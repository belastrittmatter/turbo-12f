package bugbash_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func t12(h record.Home, args ...string) (int, string) {
	var out, errOut bytes.Buffer
	deps := cli.Real()
	deps.DB = h.DB
	code := cli.Main(args, &out, &errOut, deps)
	return code, out.String() + errOut.String()
}

func TestABugBashMarkIsAStepOfTheScriptOnStagingAndAFailSaysWhatWasSeen(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := project.Write(repo, cat.NewProject("bakery-blog"), project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "project")
	git(t, repo, "checkout", "-q", "-b", "staging")
	c := spec.Change{ID: "reader-comments", Title: "Reader comments", Why: "Readers talk back.",
		Capabilities: []spec.Capability{{Name: "comments", Story: "As a reader, I want to comment.",
			Requirements: []spec.Requirement{{ID: "BLOG-REQ-010", Title: "Comment", Priority: spec.Must, Source: spec.Said, Turn: 1,
				Text:      "A reader SHALL leave a comment.",
				Scenarios: []spec.Scenario{{ID: "BLOG-SC-010", Name: "A reader comments", Given: []string{"a post"}, When: []string{"a reader comments"}, Then: []string{"it waits"}}}}}}}}
	if _, err := spec.Write(repo, c); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "comments")
	git(t, repo, "checkout", "-q", "main")

	h := recordtest.New(t)
	const req = "r-20261122-230000-b0b0"
	if _, err := h.Create(req, map[string]any{"title": "Reader comments"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo, "change": c.ID}}); err != nil {
		t.Fatal(err)
	}
	base := []string{"bugbash", "mark", "--home", h.Dir, "--request", req, "--by", "tess@example.com"}
	for _, bad := range [][]string{{"--step", "2", "--result", "pass"}, {"--step", "1", "--result", "maybe"}, {"--step", "1", "--result", "fail"}} {
		if code, out := t12(h, append(base, bad...)...); code == 0 {
			t.Errorf("%v was accepted: %s", bad, out)
		}
	}
	if code, out := t12(h, append(base, "--step", "1", "--result", "pass")...); code != 0 || !strings.Contains(out, "step 1 (A reader comments): pass") {
		t.Fatalf("a pass: %d %s", code, out)
	}
	events, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != record.EvUATResult || last.Detail["scenario"] != "BLOG-SC-010" || last.Detail["by"] != "tess@example.com" || len(events) != 3 {
		t.Fatalf("recorded: %d events, last %+v", len(events), last)
	}
}
