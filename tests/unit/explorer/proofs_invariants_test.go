package explorer_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/roles/explorer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

func TestOnlyProvedBlockingFindingsAreKeptAsProofsForTheReleaseBisect(t *testing.T) {
	home, dir := setup(t)
	finding := func(title, severity string) map[string]any {
		return map[string]any{"title": title, "scenario": "BLOG-SC-003", "steps": []any{"Open a post"},
			"recipe": `node shot.mjs "$APP" "$SHOTS/x.png"`, "expect": "proof of " + title, "shot": "x.png", "severity": severity}
	}
	session := func(s omprpc.Spec) omprpc.Outcome {
		s.OnCall(explorer.Tool, map[string]any{"findings": []any{
			finding("comment lost", "blocking"), finding("back button resends", "should-fix"), finding("never shown", "blocking"),
		}, "explored": []any{}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	fresh := func(runner.Spec) (runner.Observation, error) {
		return runner.Observation{Stdout: "=== t12-recipe-0\nproof of comment lost\n=== t12-recipe-end-0\n" +
			"=== t12-recipe-1\nproof of back button resends\n=== t12-recipe-end-1\n" +
			"=== t12-recipe-2\nnothing\n=== t12-recipe-end-2\n"}, nil
	}
	if _, err := explorer.Run(explorer.Input{Home: home, Request: req, Lane: "release", Worktree: dir,
		Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Agent: &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"}, Exec: fresh,
		CageExec: func(string) (string, error) { return "", nil }}); err != nil {
		t.Fatal(err)
	}
	reports, err := home.Reports(req)
	if err != nil || len(reports) == 0 {
		t.Fatalf("reports %v %v", reports, err)
	}
	proofs, err := served.ProofsOf(home, reports[len(reports)-1])
	if err != nil {
		t.Fatal(err)
	}
	if len(proofs) != 1 || proofs[0].Title != "comment lost" {
		t.Fatalf("kept proofs %+v: want only the proved blocking finding", proofs)
	}
}

func TestServedShotsDirLivesUnderVerifyHomeNotTempDir(t *testing.T) {
	home, dir := setup(t)
	task := "explorer-" + req + "-release"
	var seen runner.Spec
	app := served.App{
		Home: home, Worktree: dir, Serve: []string{"true"}, URL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Exec: func(s runner.Spec) (runner.Observation, error) {
			seen = s
			return runner.Observation{Stdout: "=== t12-recipe-0\nok\n=== t12-recipe-end-0\n", Sandbox: "docker"}, nil
		},
	}
	shotsDir := app.ShotsDir(task)
	wantVerifyHome := sandbox.VerifyHome(home.Dir, task)
	if !strings.HasPrefix(shotsDir, wantVerifyHome+string(filepath.Separator)) {
		t.Fatalf("ShotsDir = %q, want under VerifyHome %q (not os.TempDir)", shotsDir, wantVerifyHome)
	}
	shown, _, err := app.Replay(task, []served.Proof{{ID: "p1", Title: "shot", Recipe: "echo ok", Expect: "ok"}})
	if err != nil || len(shown) != 1 || !shown[0] {
		t.Fatalf("Replay = %v, %v", shown, err)
	}
	if seen.Sandbox == nil || seen.Sandbox.VerifyHome != wantVerifyHome {
		t.Fatalf("Replay VerifyHome = %+v, want %q", seen.Sandbox, wantVerifyHome)
	}
	if cmd := strings.Join(seen.Argv, " "); !strings.Contains(cmd, shotsDir+"/0") {
		t.Fatalf("Replay script did not export SHOTS inside %s: %s", shotsDir, cmd)
	}
}
