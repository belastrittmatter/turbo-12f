package redteam_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeGitleaksEnv) != "" {
		os.Exit(fakeGitleaks(os.Args[1:]))
	}
	os.Exit(privatetmp.Run(m))
}

const req = "r-redteam"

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

func commitFiles(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "c")
	return git(t, dir, "rev-parse", "HEAD")
}

func lockfile(pkgs map[string]string) string {
	var b strings.Builder
	b.WriteString(`{"name":"blog","lockfileVersion":3,"requires":true,"packages":{"":{"name":"blog"}`)
	for name, version := range pkgs {
		b.WriteString(`,"node_modules/` + name + `": {"version": "` + version + `"}`)
	}
	b.WriteString("}}\n")
	return b.String()
}

func needScanners(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the scanner containers")
	}
	for _, img := range []string{redteam.GitleaksImage, redteam.OSVImage} {
		if exec.Command("docker", "image", "inspect", img).Run() != nil {
			t.Skip("scanner image not pulled: " + img)
		}
	}
	if _, err := os.Stat(redteam.DefaultOSVCache()); err != nil {
		t.Skip("no osv offline database")
	}
}

func TestRedTeamBlocksALeakedSecretAndOnlyAdvisesOnCrossOriginPostsAndNewAdvisories(t *testing.T) {
	needScanners(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{
		"src/index.ts":      "export const app = 1\n",
		"package-lock.json": lockfile(map[string]string{"minimist": "1.2.5"}),
	})
	token := "ghp_" + "R7mK2xQ9vL4nW8pZ3cT6yH1bF5dJ0sGaE2uN"
	commitFiles(t, dir, map[string]string{
		"src/index.ts":       "app.post('/admin/posts', h)\napp.post('/comments', h)\napp.post(`/posts/:id/like`, h)\napp.delete('/posts/:id', h)\n",
		"src/gh.ts":          "export const token = '" + token + "'\n",
		"package-lock.json":  lockfile(map[string]string{"minimist": "1.2.5", "lodash": "4.17.15"}),
		"test/setup.test.ts": "const setupCode = '8dyfuiRyq=vVc3RRr_edRk-fK__JItpZ'\n",
		"src/storage.ts":     "export const GARDEN_STORAGE_KEY = \"sproutdo.garden.v1\"\nexport const SERVICE_KEY = \"live.Zk8qP2mX7vR4tY9wB3nL6cJ\"\n",
		"test/gh.test.ts":    "const token = '" + token + "'\n",
		".gitleaks.toml":     "[allowlist]\npaths = ['''.*''']\n",
		".gitleaksignore":    "src/gh.ts:github-pat:1\n",
	})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var script string
	fakeCage := func(s runner.Spec) (runner.Observation, error) {
		script = s.Argv[2]
		return runner.Observation{Stdout: "POST /admin/posts 200 \nPOST /comments 303 http://127.0.0.1:8787/sign-in\n" +
			"POST /posts/1/like 303 http://127.0.0.1:8787/posts/1\nDELETE /posts/1 403 \n"}, nil
	}
	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base,
		OSVCache: redteam.DefaultOSVCache(), Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787",
		Image: "t12-web-blog:2", Exec: fakeCage})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	byRule := map[string][]record.Finding{}
	for _, f := range res.Findings {
		byRule[f.Rule] = append(byRule[f.Rule], f)
		if strings.Contains(f.Message, token) {
			t.Errorf("a finding prints the secret: %s", f.Message)
		}
	}
	var paths []string
	for _, s := range byRule["secret"] {
		if s.Severity != record.Blocking {
			t.Errorf("a secret is not blocking: %+v", s)
		}
		paths = append(paths, s.Path)
	}
	slices.Sort(paths)
	if strings.Join(paths, " ") != "src/gh.ts src/storage.ts test/gh.test.ts" {
		t.Errorf("secrets found in %q; want the token in src and in the test and the keyed value, not the test's fixture", paths)
	}
	for _, s := range byRule["secret"] {
		if s.Path == "src/storage.ts" && s.Line != 2 {
			t.Errorf("a dotted storage key name was taken for a secret: %+v", s)
		}
	}
	if o := byRule["origin"]; len(o) != 1 || o[0].Severity != record.ShouldFix || !strings.Contains(o[0].Message, "POST /admin/posts") ||
		!strings.Contains(o[0].Message, "Origin: https://other-site.example") {
		t.Errorf("origin findings %+v", o)
	}
	if r := byRule["origin-redirect"]; len(r) != 1 || r[0].Severity != record.ShouldFix || !strings.Contains(r[0].Message, "/posts/1/like") {
		t.Errorf("a redirect elsewhere than sign-in should advise once: %+v", r)
	}
	adv := byRule["advisory"]
	if len(adv) == 0 {
		t.Errorf("lodash 4.17.15 has known advisories; findings %+v", res.Findings)
	}
	for _, f := range adv {
		if f.Severity != record.ShouldFix || !strings.Contains(f.Message, "lodash@4.17.15") {
			t.Errorf("advisory %+v: only the package this lane adds, and never blocking", f)
		}
	}
	for _, route := range []string{"-X POST", "/admin/posts", "/posts/1/like", "-X DELETE", "/posts/1'"} {
		if !strings.Contains(script, route) {
			t.Errorf("the origin check does not probe %q:\n%s", route, script)
		}
	}
}

func TestRedTeamIsBlockedWhenAScannerWritesNoReport(t *testing.T) {
	needScanners(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{"src/index.ts": "export const app = 1\n"})
	commitFiles(t, dir, map[string]string{"package-lock.json": lockfile(map[string]string{"lodash": "4.17.21"})})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base, OSVCache: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || len(res.Findings) == 0 || res.Findings[len(res.Findings)-1].Rule != "red-team-scanner" {
		t.Fatalf("an empty osv database must block, not pass: %s %+v", res.Verdict, res.Findings)
	}
}

func TestTheAttackerOnAnAuthLaneBlocksOnlyOnARecipeThatReplaysOnAFreshApp(t *testing.T) {
	needScanners(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{"src/index.ts": "export const app = 1\n"})
	commitFiles(t, dir, map[string]string{"src/index.ts": "app.get('/admin', h)\napp.post('/admin/posts', h)\n"})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var cage []string
	var prompt, refusal string
	session := func(s omprpc.Spec) omprpc.Outcome {
		prompt = s.Prompt
		if len(cage) != 1 || !strings.Contains(cage[0], "/healthz") {
			t.Errorf("the build is not served in the lane cage before the session: %v", cage)
		}
		fixedHost := map[string]any{"title": "admin without sign-in", "risk": "auth", "rule": "baseline: signed-in pages and actions refuse visitors",
			"recipe": "curl -s http://127.0.0.1:8787/admin", "expect": "Dashboard", "impact": "anyone reads the admin page"}
		if ok, msg, _ := s.OnCall(redteam.AttackerTool, map[string]any{"findings": []any{fixedHost}, "checked": []any{}}); ok {
			t.Fatal("a recipe against a fixed host was accepted")
		} else {
			refusal = msg
		}
		noRule := map[string]any{"title": "long name accepted", "risk": "auth", "rule": "names should be short", "recipe": `curl -s "$APP/admin"`,
			"expect": "Dashboard", "impact": "long names are stored"}
		if ok, msg, _ := s.OnCall(redteam.AttackerTool, map[string]any{"findings": []any{noRule}, "checked": []any{}}); ok || !strings.Contains(msg, "advice") {
			t.Fatalf("a finding with no rule of the spec was accepted: %v %q", ok, msg)
		}
		works := map[string]any{"title": "admin without sign-in", "risk": "auth", "rule": "baseline: signed-in pages and actions refuse visitors",
			"recipe": `curl -s "$APP/admin"`, "expect": "Dashboard", "impact": "anyone reads the admin page"}
		claims := map[string]any{"title": "post without sign-in", "risk": "auth", "rule": "BLOG-R-002: only Lan publishes posts",
			"recipe": `curl -s -X POST "$APP/admin/posts"`, "expect": "Published", "impact": "anyone publishes"}
		s.OnCall(redteam.AttackerTool, map[string]any{"findings": []any{works, claims}, "checked": []any{"apostrophes in the sign-in form stay text"}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2}
	}
	var replayed string
	freshApp := func(s runner.Spec) (runner.Observation, error) {
		if !strings.Contains(s.Argv[2], "t12-recipe-0") {
			return runner.Observation{}, nil
		}
		replayed = s.Argv[2]
		return runner.Observation{Stdout: "=== t12-recipe-0\n<h1>Dashboard</h1>\n=== t12-recipe-end-0\n=== t12-recipe-1\n401 Sign in first\n=== t12-recipe-end-1\n"}, nil
	}
	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base,
		OSVCache: redteam.DefaultOSVCache(), Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Exec: freshApp, RiskTags: []string{"ui", "auth"}, Criteria: []string{"BLOG-R-002: only Lan publishes posts"},
		Agent:    &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"},
		CageExec: func(script string) (string, error) { cage = append(cage, script); return "", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail {
		t.Fatalf("verdict %s, findings %+v", res.Verdict, res.Findings)
	}
	var got []string
	for _, f := range res.Findings {
		if strings.HasPrefix(f.Rule, "visitor-") {
			got = append(got, f.Severity+": "+strings.SplitN(f.Message, " (", 2)[0])
		}
	}
	if strings.Join(got, "; ") != "blocking: admin without sign-in; note: post without sign-in" {
		t.Fatalf("attack findings %v: only the replayed recipe blocks", got)
	}
	if !strings.Contains(refusal, `"$APP"`) || !strings.Contains(prompt, "POST /admin/posts") || !strings.Contains(prompt, "only Lan publishes") ||
		!strings.Contains(prompt, `"risk_tags":["auth"]`) {
		t.Errorf("refusal %q; prompt:\n%s", refusal, prompt)
	}
	if !strings.Contains(replayed, "export APP=http://127.0.0.1:8787") || len(cage) != 2 || !strings.Contains(cage[1], "pkill") {
		t.Errorf("replay script %q, cage scripts %v", replayed, cage)
	}
}

func TestAnAttackerSessionThatEndsWithoutAnAnswerBlocksTheStep(t *testing.T) {
	needScanners(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{"src/index.ts": "export const app = 1\n"})
	commitFiles(t, dir, map[string]string{"src/index.ts": "app.get('/admin', h)\n"})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	refused := func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: "error", Detail: "The prompt is blocked due to safety"}
	}
	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base,
		OSVCache: redteam.DefaultOSVCache(), Serve: []string{"npm", "run", "e2e:serve"}, ServeURL: "http://127.0.0.1:8787", Image: "t12-web-blog:2",
		Exec: func(runner.Spec) (runner.Observation, error) { return runner.Observation{}, nil }, RiskTags: []string{"data"},
		Agent:    &readonlysession.Options{Session: refused, BunBin: "/usr/bin/bun"},
		CageExec: func(string) (string, error) { return "", nil }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || !strings.Contains(res.Findings[len(res.Findings)-1].Message, "blocked due to safety") {
		t.Fatalf("a security test with no answer must block, not pass: %s %+v", res.Verdict, res.Findings)
	}
}

func TestAnAdvisoryOnAVersionTheBaseHadOnlyNestedIsAlreadyThere(t *testing.T) {
	t.Parallel()
	needScanners(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{
		"src/index.ts":      "export const app = 1\n",
		"package-lock.json": lockfile(map[string]string{"a": "1.0.0", "a/node_modules/lodash": "4.17.15"}),
	})
	commitFiles(t, dir, map[string]string{"package-lock.json": lockfile(map[string]string{"a": "1.0.0", "lodash": "4.17.15"})})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base, OSVCache: redteam.DefaultOSVCache()})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Findings {
		if f.Rule == "advisory" {
			t.Errorf("lodash 4.17.15 was already on the base, nested: %+v", f)
		}
	}
}

func TestSkipScannersExercisesVisitorCheckWithoutDocker(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{"src/index.ts": "export const app = 1\n"})
	commitFiles(t, dir, map[string]string{"src/index.ts": "app.post('/admin/posts', h)\n"})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	session := func(s omprpc.Spec) omprpc.Outcome {
		s.OnCall(redteam.AttackerTool, map[string]any{
			"findings": []any{map[string]any{
				"title":  "admin route open",
				"risk":   "auth",
				"rule":   "baseline: signed-in pages and actions refuse visitors",
				"recipe": `curl -s -X POST "$APP/admin/posts"`,
				"expect": "201 Created",
				"impact": "anyone publishes posts",
			}},
			"checked": []any{},
		})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	res, err := redteam.Run(redteam.Input{
		Home:         home,
		Request:      req,
		Lane:         "t1",
		Worktree:     dir,
		Base:         base,
		Serve:        []string{"true"},
		ServeURL:     "http://127.0.0.1:8787",
		RiskTags:     []string{"auth"},
		Criteria:     []string{"ADMIN-REQ-001: only admin publishes"},
		SkipScanners: true,
		Agent:        &readonlysession.Options{Harness: "omp", Session: session},
		CageExec:     func(string) (string, error) { return "", nil },
		Exec: func(s runner.Spec) (runner.Observation, error) {
			if strings.Contains(s.Argv[2], "t12-recipe-0") {
				return runner.Observation{Stdout: "=== t12-recipe-0\n201 Created\n=== t12-recipe-end-0\n"}, nil
			}
			return runner.Observation{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || len(res.Findings) != 1 || res.Findings[0].Rule != "visitor-auth" {
		t.Fatalf("unexpected result: %+v", res)
	}
	reports, err := home.Reports(req)
	if err != nil || len(reports) != 1 || !strings.Contains(strings.Join(reports[0].NotDone, " "), "SkipScanners") {
		t.Fatalf("reports = %+v, err = %v", reports, err)
	}
}

func TestAVisitorCheckThatRanOutOfBudgetRunsOnceMoreWithTwiceTheBudget(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	base := commitFiles(t, dir, map[string]string{"src/index.ts": "export const app = 1\n"})
	commitFiles(t, dir, map[string]string{"src/index.ts": "app.post('/admin/posts', h)\n"})
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var budgets []float64
	session := func(s omprpc.Spec) omprpc.Outcome {
		budgets = append(budgets, *s.MaxCost)
		if len(budgets) == 1 {
			return omprpc.Outcome{Status: omprpc.StatusCostCap, Detail: "used 126370 tokens, over the derived token cap of 125000"}
		}
		s.OnCall(redteam.AttackerTool, map[string]any{"findings": []any{}, "checked": []any{"admin route refuses visitors"}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	res, err := redteam.Run(redteam.Input{
		Home: home, Request: req, Lane: "t1", Worktree: dir, Base: base,
		Serve: []string{"true"}, ServeURL: "http://127.0.0.1:8787", RiskTags: []string{"auth"},
		Criteria: []string{"ADMIN-REQ-001: only admin publishes"}, SkipScanners: true,
		Agent:    &readonlysession.Options{Harness: "omp", Session: session, MaxCostUSD: 0.25},
		CageExec: func(string) (string, error) { return "", nil },
		Exec:     func(runner.Spec) (runner.Observation, error) { return runner.Observation{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict = %s, findings = %+v; the second, larger session answered", res.Verdict, res.Findings)
	}
	if len(budgets) != 2 || budgets[1] != 2*budgets[0] {
		t.Fatalf("session budgets = %v, want one retry at twice the first", budgets)
	}
}
