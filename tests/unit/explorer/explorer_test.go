package explorer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/explorer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const req = "r-20261122-220000-e0e0"

func setup(t *testing.T) (record.Home, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "app"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	return home, dir
}

var shotDirRe = regexp.MustCompile(`mkdir -p '([^']+)/0'`)

func TestOnlyAProblemTheExplorerProvesOnAFreshAppBlocksAndItsScreenShotIsKept(t *testing.T) {
	home, dir := setup(t)
	var cage []string
	var prompt, refusal string
	session := func(s omprpc.Spec) omprpc.Outcome {
		prompt = s.Prompt
		noShot := map[string]any{"title": "comment lost", "scenario": "BLOG-SC-003", "steps": []any{"Open a post", "Send a comment"},
			"recipe": `curl -s "$APP/posts/1"`, "expect": "No comments", "shot": "lost.png", "severity": "blocking"}
		if ok, msg, _ := s.OnCall(explorer.Tool, map[string]any{"findings": []any{noShot}, "explored": []any{}}); ok {
			t.Fatal("a recipe that saves no screen shot was accepted")
		} else {
			refusal = msg
		}
		proved := map[string]any{"title": "a comment with an emoji is lost", "scenario": "BLOG-SC-003",
			"steps": []any{"Open a post", "Write a comment with 🍰", "Send it"}, "recipe": `node shot.mjs "$APP" "$SHOTS/lost.png"; echo No comments yet`,
			"expect": "No comments yet", "shot": "lost.png", "severity": "blocking"}
		claimed := map[string]any{"title": "the back button resends the form", "scenario": "none", "steps": []any{"Send a comment", "Press back"},
			"recipe": `node back.mjs "$APP" "$SHOTS/twice.png"`, "expect": "Two comments", "shot": "twice.png", "severity": "should-fix"}
		s.OnCall(explorer.Tool, map[string]any{"findings": []any{proved, claimed}, "explored": []any{"Reading a post on a phone"}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 3}
	}
	var replayed string
	fresh := func(s runner.Spec) (runner.Observation, error) {
		replayed = s.Argv[2]
		m := shotDirRe.FindStringSubmatch(replayed)
		if m == nil {
			t.Fatalf("no screen shot folder in the replay:\n%s", replayed)
		}
		if err := os.MkdirAll(m[1]+"/0", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m[1]+"/0/lost.png", []byte("\x89PNG lost"), 0o644); err != nil {
			t.Fatal(err)
		}
		return runner.Observation{Stdout: "=== t12-recipe-0\nNo comments yet\n=== t12-recipe-end-0\n=== t12-recipe-1\nOne comment\n=== t12-recipe-end-1\n"}, nil
	}
	res, err := explorer.Run(explorer.Input{Home: home, Request: req, Lane: "release", Worktree: dir,
		Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Scenarios: []spec.Scenario{{ID: "BLOG-SC-003", Name: "A reader leaves a comment", When: []string{"a reader sends a comment"}}},
		Agent:     &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"}, Exec: fresh,
		CageExec: func(script string) (string, error) { cage = append(cage, script); return "", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || len(res.Findings) != 2 {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	proved, claimed := res.Findings[0], res.Findings[1]
	shot := regexp.MustCompile(`Screen shot: (evidence/\S+)\.`).FindStringSubmatch(proved.Message)
	if proved.Severity != record.Blocking || !strings.Contains(proved.Message, "Open a post → Write a comment with 🍰 → Send it") || shot == nil {
		t.Fatalf("the proved finding: %+v", proved)
	}
	if data, err := home.ReadFile(record.RequestScope(req), shot[1]); err != nil || string(data) != "\x89PNG lost" {
		t.Fatalf("its screen shot: %q, %v", data, err)
	}
	if claimed.Severity != record.Note {
		t.Fatalf("a recipe that did not show its problem again counted: %+v", claimed)
	}
	if ids := release.ScenarioIDs(res.Findings); len(ids) != 1 || ids[0] != "BLOG-SC-003" {
		t.Fatalf("the scenario the release check fails: %v", ids)
	}
	if !strings.Contains(refusal, `"$SHOTS"`) || !strings.Contains(prompt, "A reader leaves a comment") {
		t.Errorf("refusal %q; prompt:\n%s", refusal, prompt)
	}
	if len(cage) != 2 || !strings.Contains(cage[0], "/healthz") || !strings.Contains(cage[1], "pkill") ||
		!strings.Contains(replayed, "export APP=http://127.0.0.1:8787") {
		t.Errorf("cage scripts %v; replay:\n%s", cage, replayed)
	}
}

func TestAnExplorerSessionWithoutAnAnswerBlocks(t *testing.T) {
	home, dir := setup(t)
	session := func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{Status: "timeout", Turns: 9} }
	res, err := explorer.Run(explorer.Input{Home: home, Request: req, Lane: "release", Worktree: dir,
		Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Agent:    &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"},
		CageExec: func(string) (string, error) { return "", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || len(res.Findings) != 1 || res.Findings[0].Severity != record.Blocking {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
}
