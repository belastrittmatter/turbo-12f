package uicheck_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/uicheck"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

func TestMain(m *testing.M) { os.Exit(privatetmp.Run(m)) }

const req = "r-ui"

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

func hash(b string) string { s := sha256.Sum256([]byte(b)); return hex.EncodeToString(s[:]) }

var screenOf = regexp.MustCompile(`--\d+-(.+)--`)

func shot(file, body string) e2e.Shot {
	return e2e.Shot{Scenario: "BLOG-SC-001", Step: "a reader opens the home page", Screen: screenOf.FindStringSubmatch(file)[1],
		Viewport: "375x812", File: file, SHA256: hash(body), Stable: true}
}

func renderBase(t *testing.T, calls *int, base map[string]string) func(runner.Spec) (runner.Observation, error) {
	return func(s runner.Spec) (runner.Observation, error) {
		*calls++
		if _, err := os.Stat(filepath.Join(s.Dir, filepath.FromSlash(e2e.CapturePath))); err != nil {
			t.Errorf("the capture hook is not in the base checkout: %v", err)
		}
		dir := filepath.Join(s.Dir, filepath.FromSlash(e2e.ShotsDir))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return runner.Observation{}, err
		}
		var index strings.Builder
		for file, body := range base {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
				return runner.Observation{}, err
			}
			line, _ := json.Marshal(shot(file, body))
			index.Write(append(line, '\n'))
		}
		return runner.Observation{}, os.WriteFile(filepath.Join(dir, "shots.jsonl"), []byte(index.String()), 0o644)
	}
}

func TestUICheckBlocksOnlyAnUnpredictedDifferenceAndReusesTheBaseline(t *testing.T) {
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
	base := git(t, wt, "rev-parse", "HEAD")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	baseShots := map[string]string{
		"BLOG-SC-001--1-home--375x812.png":   "home-v1",
		"BLOG-SC-001--2-post--375x812.png":   "post-v1",
		"BLOG-SC-001--3-editor--375x812.png": "editor-v1",
	}
	candidate := map[string]string{
		"BLOG-SC-001--1-home--375x812.png":   "home-v1",
		"BLOG-SC-001--2-post--375x812.png":   "post-v2",
		"BLOG-SC-001--3-editor--375x812.png": "editor-v2",
		"BLOG-SC-001--4-about--375x812.png":  "about-v1",
	}
	var shots []qc.Shot
	for file, body := range candidate {
		ref, err := home.Evidence(req, "t1", "qc", file, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		shots = append(shots, qc.Shot{Shot: shot(file, body), Ref: ref})
	}
	calls := 0
	in := uicheck.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base, Shots: shots, Predicted: []string{"post"},
		Support: map[string]string{e2e.CapturePath: "// hook\n"}, E2E: []string{"npm", "run", "e2e"}, Image: "t12-web-blog:2", Adapter: "docker",
		Exec: renderBase(t, &calls, baseShots)}
	res, err := uicheck.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	byRule := map[string][]record.Finding{}
	for _, f := range res.Findings {
		byRule[f.Rule] = append(byRule[f.Rule], f)
	}
	if res.Verdict != record.Fail || len(byRule["ui-unpredicted"]) != 1 || !strings.Contains(byRule["ui-unpredicted"][0].Message, "editor at 375x812") ||
		len(byRule["ui-predicted"]) != 1 || len(byRule["ui-new"]) != 1 || byRule["ui-unpredicted"][0].Severity != record.Blocking {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	rep, err := home.Reports(req)
	if err != nil || len(rep) == 0 || !strings.Contains(strings.Join(rep[len(rep)-1].Did, " "), "1 unchanged, 1 changed as predicted, 1 changed unpredicted, 1 new") {
		t.Fatalf("report %+v %v", rep, err)
	}
	before, _, _ := strings.Cut(strings.SplitN(byRule["ui-unpredicted"][0].Message, "before ", 2)[1], ",")
	if data, err := os.ReadFile(filepath.Join(home.RequestDir(req), before)); err != nil || string(data) != "editor-v1" {
		t.Fatalf("the before shot is not kept: %q %v", data, err)
	}

	in.Predicted = []string{"post", "editor"}
	res, err = uicheck.Run(in)
	if err != nil || res.Verdict != record.Pass || calls != 1 {
		t.Fatalf("second run: %v %s, renders %d (the baseline of the same base is reused)", err, res.Verdict, calls)
	}
	if out := git(t, wt, "worktree", "list"); strings.Count(out, "\n") != 0 {
		t.Fatalf("the base checkout is left behind:\n%s", out)
	}
}

func TestAScreenWithNoStylesBlocksOnlyWhenTheLaneMadeOrChangedIt(t *testing.T) {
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
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	candidate := []struct {
		file, body         string
		unstyled, overflow bool
	}{
		{"BLOG-SC-001--1-home--375x812.png", "home-v1", true, false},
		{"BLOG-SC-001--2-about--375x812.png", "about-v1", true, true},
		{"BLOG-SC-001--3-post--375x812.png", "post-v1", false, true},
	}
	var shots []qc.Shot
	for _, c := range candidate {
		ref, err := home.Evidence(req, "t1", "qc", c.file, []byte(c.body))
		if err != nil {
			t.Fatal(err)
		}
		s := shot(c.file, c.body)
		s.Unstyled, s.Overflow = c.unstyled, c.overflow
		shots = append(shots, qc.Shot{Shot: s, Ref: ref})
	}
	calls := 0
	res, err := uicheck.Run(uicheck.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: git(t, wt, "rev-parse", "HEAD"), Shots: shots,
		Support: map[string]string{e2e.CapturePath: "// hook\n"}, E2E: []string{"npm", "run", "e2e"}, Image: "t12-web-blog:2", Adapter: "docker",
		Exec: renderBase(t, &calls, map[string]string{"BLOG-SC-001--1-home--375x812.png": "home-v1"})})
	if err != nil {
		t.Fatal(err)
	}
	severity := map[string]string{}
	for _, f := range res.Findings {
		if f.Rule == "ui-unstyled" || f.Rule == "ui-overflow" {
			severity[f.Rule+" "+screenOf.FindStringSubmatch(f.Path)[1]] = f.Severity
		}
	}
	want := map[string]string{
		"ui-unstyled home": record.ShouldFix, "ui-unstyled about": record.Blocking,
		"ui-overflow about": record.ShouldFix, "ui-overflow post": record.ShouldFix,
	}
	if res.Verdict != record.Fail || len(severity) != len(want) {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	for k, v := range want {
		if severity[k] != v {
			t.Errorf("%s: severity %q, want %q", k, severity[k], v)
		}
	}
}

func TestLanesOnOneBaseRenderItOnceAndAChangedLockfileGetsItsOwnBaseline(t *testing.T) {
	t.Parallel()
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
	base := git(t, wt, "rev-parse", "HEAD")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	const file = "BLOG-SC-001--1-home--375x812.png"
	ref, err := home.Evidence(req, "t1", "qc", file, []byte("home-v1"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls := 0
	counted := renderBase(t, &calls, map[string]string{file: "home-v1"})
	in := uicheck.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base, Shots: []qc.Shot{{Shot: shot(file, "home-v1"), Ref: ref}},
		Support: map[string]string{e2e.CapturePath: "// hook\n"}, E2E: []string{"npm", "run", "e2e"}, Image: "t12-web-blog:2", Adapter: "docker",
		Exec: func(s runner.Spec) (runner.Observation, error) {
			mu.Lock()
			defer mu.Unlock()
			return counted(s)
		}}
	var wg sync.WaitGroup
	results := make([]record.Verdict, 4)
	for i := range results {
		wg.Go(func() {
			lane := in
			lane.Lane = "t" + string(rune('1'+i))
			res, err := uicheck.Run(lane)
			if err != nil {
				t.Error(err)
			}
			results[i] = res.Verdict
		})
	}
	wg.Wait()
	for i, v := range results {
		if v != record.Pass {
			t.Errorf("lane %d: verdict %s, want pass (parallel lanes on one base must not break each other's baseline)", i, v)
		}
	}
	if calls != 1 {
		t.Fatalf("%d renders for one base, want 1", calls)
	}
	if err := os.WriteFile(filepath.Join(wt, "package-lock.json"), []byte(`{"lockfileVersion":3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := uicheck.Run(in); err != nil || res.Verdict != record.Pass || calls != 2 {
		t.Fatalf("a lane with another lockfile: %v %s, renders %d, want its own baseline (2)", err, res.Verdict, calls)
	}
}

func TestTheBaseRenderWritesCachesInItsOwnNodeModulesAndSeesTheLanePackages(t *testing.T) {
	t.Parallel()
	wt, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, wt, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(wt, ".gitignore"), []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, wt, "add", "-A")
	git(t, wt, "commit", "-q", "-m", "base")
	base := git(t, wt, "rev-parse", "HEAD")
	for _, dir := range []string{"node_modules/vite", "node_modules/.vite-temp"} {
		if err := os.MkdirAll(filepath.Join(wt, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wt, "node_modules/vite/index.js"), []byte("vite"), 0o644); err != nil {
		t.Fatal(err)
	}
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	const file = "BLOG-SC-001--1-home--375x812.png"
	ref, err := home.Evidence(req, "t1", "qc", file, []byte("home-v1"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	rendered := renderBase(t, &calls, map[string]string{file: "home-v1"})
	in := uicheck.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base, Shots: []qc.Shot{{Shot: shot(file, "home-v1"), Ref: ref}},
		Support: map[string]string{e2e.CapturePath: "// hook\n"}, E2E: []string{"npm", "run", "e2e"}, Image: "t12-web-blog:2", Adapter: "docker",
		Exec: func(s runner.Spec) (runner.Observation, error) {
			if data, err := os.ReadFile(filepath.Join(s.Dir, "node_modules/vite/index.js")); err != nil || string(data) != "vite" {
				t.Errorf("the base checkout does not see the lane's packages: %q %v", data, err)
			}
			if err := os.MkdirAll(filepath.Join(s.Dir, "node_modules/.vite-temp"), 0o755); err != nil {
				return runner.Observation{}, err
			}
			if err := os.WriteFile(filepath.Join(s.Dir, "node_modules/.vite-temp/config.mjs"), []byte("x"), 0o644); err != nil {
				return runner.Observation{}, err
			}
			return rendered(s)
		}}
	if res, err := uicheck.Run(in); err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %s %+v", err, res.Verdict, res.Findings)
	}
	if _, err := os.Stat(filepath.Join(wt, "node_modules/.vite-temp/config.mjs")); !os.IsNotExist(err) {
		t.Fatalf("the base render wrote into the lane's node_modules: %v", err)
	}
}
