package uicheck_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/uicheck"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const (
	homeFile = "BLOG-SC-001--1-home--375x812.png"
	postFile = "BLOG-SC-001--2-post--375x812.png"
)

type baseCapture struct {
	file, body string
	stable     bool
}

func baseRun(captures []baseCapture, index bool, exit int) func(runner.Spec) (runner.Observation, error) {
	return func(s runner.Spec) (runner.Observation, error) {
		obs := runner.Observation{ExitCode: exit, Stderr: "scenario BLOG-SC-001 failed"}
		if !index {
			return obs, nil
		}
		dir := filepath.Join(s.Dir, filepath.FromSlash(e2e.ShotsDir))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return obs, err
		}
		var lines strings.Builder
		for _, c := range captures {
			if err := os.WriteFile(filepath.Join(dir, c.file), []byte(c.body), 0o644); err != nil {
				return obs, err
			}
			sh := shot(c.file, c.body)
			sh.Stable = c.stable
			line, _ := json.Marshal(sh)
			lines.Write(append(line, '\n'))
		}
		return obs, os.WriteFile(filepath.Join(dir, "shots.jsonl"), []byte(lines.String()), 0o644)
	}
}

func uiLane(t *testing.T, exec func(runner.Spec) (runner.Observation, error), candidate map[string]string) uicheck.Input {
	t.Helper()
	wt, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, wt, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("blog\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, wt, "add", "-A")
	git(t, wt, "commit", "-q", "-m", "base")
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var shots []qc.Shot
	for _, file := range []string{homeFile, postFile} {
		body, ok := candidate[file]
		if !ok {
			continue
		}
		ref, err := home.Evidence(req, "t1", "qc", file, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		shots = append(shots, qc.Shot{Shot: shot(file, body), Ref: ref})
	}
	return uicheck.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: git(t, wt, "rev-parse", "HEAD"), Shots: shots,
		Support: map[string]string{e2e.CapturePath: "// hook\n"}, E2E: []string{"npm", "run", "e2e"}, Image: "t12-web-blog:2", Adapter: "docker",
		Exec: exec}
}

func newScreens(res uicheck.Result) []string {
	var out []string
	for _, f := range res.Findings {
		if f.Rule == "ui-new" {
			out = append(out, screenOf.FindStringSubmatch(f.Path)[1])
		}
	}
	return out
}

func TestAShotThatIsNotStableOnTheBaseMakesNoBaseline(t *testing.T) {
	t.Parallel()
	in := uiLane(t, baseRun([]baseCapture{{homeFile, "home-v1", true}, {postFile, "post-v1", false}}, true, 0),
		map[string]string{homeFile: "home-v1", postFile: "post-v1"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := newScreens(res); res.Verdict != record.Pass || strings.Join(got, ",") != "post" {
		t.Fatalf("verdict %s, new screens %v, findings %+v: the unstable base shot is no baseline, so its screen is new", res.Verdict, got, res.Findings)
	}
}

func TestABaseRunWhoseScenariosFailStillLeavesTheShotsItReached(t *testing.T) {
	t.Parallel()
	in := uiLane(t, baseRun([]baseCapture{{homeFile, "home-v1", true}}, true, 1), map[string]string{homeFile: "home-v2"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	var unpredicted int
	for _, f := range res.Findings {
		if f.Rule == "ui-unpredicted" {
			unpredicted++
		}
	}
	if res.Verdict != record.Fail || unpredicted != 1 {
		t.Fatalf("verdict %s, findings %+v: the shot the failing base run reached is the baseline", res.Verdict, res.Findings)
	}
}

func TestABaseThatNamesNoScreenYetIsAnEmptyBaselineAndEveryCandidateShotIsNew(t *testing.T) {
	t.Parallel()
	in := uiLane(t, baseRun(nil, false, 0), map[string]string{homeFile: "home-v1", postFile: "post-v1"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := newScreens(res); res.Verdict != record.Pass || strings.Join(got, ",") != "home,post" {
		t.Fatalf("verdict %s, new screens %v, findings %+v", res.Verdict, got, res.Findings)
	}
}

func TestABaseRunThatFailsWithNoShotIsABlockedBaselineNotNoDifference(t *testing.T) {
	t.Parallel()
	in := uiLane(t, baseRun(nil, false, 1), map[string]string{homeFile: "home-v1"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || len(res.Findings) != 1 || res.Findings[0].Rule != "ui-baseline" || res.Findings[0].Severity != record.Blocking {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
}

func TestBaseCheckoutLivesUnderStateHome(t *testing.T) {
	t.Parallel()
	var seenDir string
	captureExec := func(s runner.Spec) (runner.Observation, error) {
		seenDir = s.Dir
		return baseRun([]baseCapture{{homeFile, "home-v1", true}}, true, 0)(s)
	}
	in := uiLane(t, captureExec, map[string]string{homeFile: "home-v1"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	evalHome, err := filepath.EvalSymlinks(in.Home.Dir)
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := filepath.Join(evalHome, "checkouts") + string(filepath.Separator)
	if !strings.HasPrefix(seenDir, wantPrefix) {
		t.Fatalf("base checkout %q is not under state home checkouts %q", seenDir, wantPrefix)
	}
	leftovers, err := filepath.Glob(filepath.Join(in.Home.Dir, "checkouts", "ui-base-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("ui-base checkout directories left behind: %v", leftovers)
	}
}

func TestBaseCheckoutWithoutNodeModulesOmitsMissingReadOnlyPath(t *testing.T) {
	t.Parallel()
	var seenReadOnly []string
	captureExec := func(s runner.Spec) (runner.Observation, error) {
		if s.Sandbox != nil {
			seenReadOnly = append([]string(nil), s.Sandbox.ReadOnly...)
		}
		return baseRun([]baseCapture{{homeFile, "home-v1", true}}, true, 0)(s)
	}
	in := uiLane(t, captureExec, map[string]string{homeFile: "home-v1"})
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	if len(seenReadOnly) != 0 {
		t.Fatalf("expected empty ReadOnly when worktree has no node_modules, got %v", seenReadOnly)
	}
}
