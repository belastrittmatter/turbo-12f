package devops_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func newHome(t *testing.T) (record.Home, string) {
	t.Helper()
	home := recordtest.New(t)
	req := record.NewRequestID(time.Now())
	if _, err := home.Create(req, map[string]any{"title": "bakery"}); err != nil {
		t.Fatal(err)
	}
	return home, req
}

func bakery(t *testing.T, home record.Home, req string) (string, devops.BootstrapResult) {
	t.Helper()
	t.Setenv(project.DiffCapEnv, "")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "bakery")
	res, err := devops.Bootstrap(home, req, dir, cat, "bakery")
	if err != nil {
		t.Fatal(err)
	}
	return dir, res
}

func lastReport(t *testing.T, home record.Home, req, step string) record.RoleReport {
	t.Helper()
	reports, err := home.Reports(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, report := range slices.Backward(reports) {
		if report.Role == "devops" && report.Step == step {
			return report
		}
	}
	t.Fatalf("no devops %s report in %d reports", step, len(reports))
	return record.RoleReport{}
}

func verifyRecord(t *testing.T, home record.Home, req string) {
	t.Helper()
	if problems := home.Verify(req); len(problems) > 0 {
		t.Fatalf("the request record does not verify: %v", problems)
	}
}

func needNode(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs npm ci with network")
	}
	for _, tool := range []string{"node", "npm", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	if _, err := devops.UseHostToolchain(); err != nil {
		t.Skipf("no usable toolchain dir: %v", err)
	}
}

func TestBootstrapMakesTheRepoAndIsIdempotent(t *testing.T) {
	home, req := newHome(t)
	dir, res := bakery(t, home, req)
	if !res.Created || res.Verdict != record.Pass {
		t.Fatalf("first bootstrap: %+v", res)
	}
	for _, f := range []string{"package.json", "package-lock.json", "wrangler.jsonc", "src/worker/index.ts", "src/client/App.tsx", ".gitignore", ".t12/config.json", ".t12/preferences.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	main, err := gitio.Exec.RevParse(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	staging, err := gitio.Exec.RevParse(dir, "staging")
	if err != nil || staging != main || main != res.MainCommit {
		t.Fatalf("main %s, staging %s (%v), result %s", main, staging, err, res.MainCommit)
	}
	if branch, _ := gitio.Run(dir, "branch", "--show-current"); branch != "main" {
		t.Fatalf("checked out branch %q", branch)
	}
	if clean, _ := gitio.Exec.IsClean(dir); !clean {
		t.Fatal("bootstrap must leave a clean tree")
	}
	if problems := project.Check(dir); len(problems) != 0 {
		t.Fatalf("config check: %v", problems)
	}
	prod, prefs, err := project.Load(dir)
	if err != nil || prod.Name != "bakery" || prefs.Roles.Default.Model != "gemini-4-neon" {
		t.Fatalf("loaded %+v %+v %v", prod, prefs, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".t12-bootstrap-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary dirs left behind: %v", leftovers)
	}

	cat, _ := project.Embedded("web-blog")
	again, err := devops.Bootstrap(home, req, dir, cat, "bakery")
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.MainCommit != res.MainCommit {
		t.Fatalf("second bootstrap must change nothing: %+v", again)
	}
	if got, _ := gitio.Exec.RevParse(dir, "main"); got != main {
		t.Fatal("main moved on the second bootstrap")
	}

	if _, err := devops.Bootstrap(home, req, dir, cat, "other-shop"); err == nil || !strings.Contains(err.Error(), "already bootstrapped") {
		t.Fatalf("a different project name must be refused: %v", err)
	}
	reports, err := home.Reports(req)
	if err != nil || len(reports) != 2 {
		t.Fatalf("want 2 bootstrap reports, got %d (%v)", len(reports), err)
	}
	if first := reports[0]; first.Verdict != record.Pass || first.Next == "" || len(first.Evidence) == 0 {
		t.Fatalf("first report: %+v", first)
	}
	if again := reports[1]; again.Verdict != record.Pass || len(again.Did) == 0 {
		t.Fatalf("idempotent report: %+v", again)
	}
	events, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(e record.Event) bool {
		return e.Type == record.EvStepDone && e.Step == "bootstrap" && e.Detail["verdict"] == "pass"
	}) {
		t.Fatalf("no bootstrap step-done event: %v", events)
	}
	verifyRecord(t, home, req)
}

func TestBootstrapRefusesAForeignDirectory(t *testing.T) {
	home, req := newHome(t)
	cat, _ := project.Embedded("web-blog")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Bootstrap(home, req, dir, cat, "bakery"); err == nil || !strings.Contains(err.Error(), "not a bootstrapped") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if _, err := devops.Bootstrap(home, req, "relative/dir", cat, "bakery"); err == nil {
		t.Fatal("a relative target must be refused")
	}
	if _, err := devops.Bootstrap(home, req, filepath.Join(t.TempDir(), "x"), cat, "Bad Name"); err == nil {
		t.Fatal("an invalid project name must be refused")
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func cloneOf(t *testing.T, remote string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bakery")
	gitIn(t, t.TempDir(), "clone", "-q", remote, dir)
	return dir
}

func TestBootstrapIntoAnEmptyClone(t *testing.T) {
	t.Setenv(project.DiffCapEnv, "")
	home, req := newHome(t)
	cat, _ := project.Embedded("web-blog")
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitIn(t, t.TempDir(), "init", "-q", "--bare", "-b", "main", remote)
	dir := cloneOf(t, remote)
	res, err := devops.Bootstrap(home, req, dir, cat, "bakery")
	if err != nil || !res.Created {
		t.Fatalf("an empty clone must be bootstrapped: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".t12", "config.json")); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, dir, "remote", "get-url", "origin"); got != remote {
		t.Fatalf("origin = %q, want %q", got, remote)
	}
	for _, branch := range []string{"main", "staging"} {
		if !gitio.Exec.BranchExists(dir, branch) {
			t.Fatalf("no %s branch", branch)
		}
	}
	gitIn(t, dir, "push", "-q", "origin", "main", "staging")
	if again, err := devops.Bootstrap(home, req, dir, cat, "bakery"); err != nil || again.Created {
		t.Fatalf("second bootstrap must find the project: %+v %v", again, err)
	}
}

func TestBootstrapRefusesACloneWithOtherContent(t *testing.T) {
	home, req := newHome(t)
	cat, _ := project.Embedded("web-blog")
	seed := t.TempDir()
	gitIn(t, seed, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, seed, "add", "-A")
	gitIn(t, seed, "-c", "user.name=x", "-c", "user.email=x@x", "commit", "-q", "-m", "init")
	dir := cloneOf(t, seed)
	if _, err := devops.Bootstrap(home, req, dir, cat, "bakery"); err == nil || !strings.Contains(err.Error(), "not a bootstrapped") {
		t.Fatalf("a repo with unrelated content must be refused, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		t.Fatalf("the refused repo must be left untouched: %v", err)
	}
}

func TestBootstrapIntoAnEmptyDirectory(t *testing.T) {
	home, req := newHome(t)
	cat, _ := project.Embedded("web-blog")
	dir := t.TempDir()
	res, err := devops.Bootstrap(home, req, dir, cat, "bakery")
	if err != nil || !res.Created {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".t12", "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestProjectGateBlocksOnAMissingBase(t *testing.T) {
	home, req := newHome(t)
	dir, _ := bakery(t, home, req)
	res, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir, Base: "no-such-branch"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked {
		t.Fatalf("verdict %s", res.Verdict)
	}
	verifyRecord(t, home, req)
}

func TestProjectGateFailsOnAnInvalidConfig(t *testing.T) {
	home, req := newHome(t)
	dir, _ := bakery(t, home, req)
	git := func(args ...string) {
		t.Helper()
		if _, err := gitio.Run(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("checkout", "-q", "staging")
	if err := os.WriteFile(filepath.Join(dir, project.PreferencesPath), []byte(`{"budgets":{"fix_attempts_per_lane":9}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-qam", "bad preference")
	res, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail {
		t.Fatalf("verdict %s", res.Verdict)
	}
	report := lastReport(t, home, req, "project-gate")
	if len(report.Findings) != 1 || !strings.Contains(report.Findings[0].Message, "fix_attempts_per_lane") {
		t.Fatalf("findings: %+v", report.Findings)
	}
}

func TestRealGateAndDryRunOnABootstrappedRepo(t *testing.T) {
	needNode(t)
	home, req := newHome(t)
	dir, boot := bakery(t, home, req)

	gate, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir, Image: boot.Project.CageImage})
	if err != nil {
		t.Fatal(err)
	}
	report := lastReport(t, home, req, "project-gate")
	if gate.Verdict != record.Pass {
		t.Fatalf("project gate %s: findings %+v\ndid %v", gate.Verdict, report.Findings, report.Did)
	}
	if gate.Commit != boot.MainCommit {
		t.Fatalf("gate checked %s, base is %s", gate.Commit, boot.MainCommit)
	}
	var names []string
	for _, c := range gate.Commands {
		names = append(names, c.Name)
		if c.ExitCode != 0 || c.Evidence.Path == "" {
			t.Errorf("command %s: %+v", c.Name, c)
		}
	}
	if got := strings.Join(names, ","); got != "install,build,lint,typecheck,unit" {
		t.Fatalf("commands run: %s", got)
	}
	if gate.Toolchain.Node == "" || gate.Toolchain.NPM == "" || gate.Toolchain.CagedNode != gate.Toolchain.Node {
		t.Fatalf("toolchain: %+v", gate.Toolchain)
	}
	t.Logf("project gate: %s; sandbox %s", gate.Toolchain, gate.Sandbox)
	install := "none"
	if gate.Sandbox == "docker" {
		install = "docker"
	}
	if gate.Commands[0].Sandbox != install || gate.Commands[1].Sandbox != gate.Sandbox {
		t.Fatalf("install must run on the host (under docker, in the image) and the rest in the %s cage: %+v", gate.Sandbox, gate.Commands)
	}
	if left, _ := filepath.Glob(filepath.Join(home.Dir, "checkouts", req, "*")); len(left) != 0 {
		t.Fatalf("checkout left behind: %v", left)
	}
	if clean, _ := gitio.Exec.IsClean(dir); !clean {
		t.Fatal("the gate must not touch the project repo's working tree")
	}

	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	deploy, err := devops.DeployDryRun(home, devops.DeploySpec{Request: req, RepoDir: dir, Commit: "staging", Image: boot.Project.CageImage})
	if err != nil {
		t.Fatal(err)
	}
	dr := lastReport(t, home, req, "deploy-dry-run")
	if deploy.Verdict != record.Pass {
		t.Fatalf("deploy dry-run %s: findings %+v did %v", deploy.Verdict, dr.Findings, dr.Did)
	}
	if !strings.Contains(deploy.Upload, "KiB") || deploy.Command.Sandbox != gate.Sandbox {
		t.Fatalf("dry-run result: %+v", deploy)
	}
	t.Logf("dry-run: Total Upload %s", deploy.Upload)

	decisions, err := home.Decisions(req)
	if err != nil || len(decisions) != 1 {
		t.Fatalf("decisions %v %v", decisions, err)
	}
	d := decisions[0]
	if d.Kind != "deploy-target" || d.Choice != devops.DeployTargetDryRun || d.By != "factory:devops" || !strings.Contains(d.Choice, "H10") {
		t.Fatalf("decision: %+v", d)
	}
	if _, err := devops.DeployDryRun(home, devops.DeploySpec{Request: req, RepoDir: dir, Image: boot.Project.CageImage}); err != nil {
		t.Fatal(err)
	}
	if again, _ := home.Decisions(req); len(again) != 1 {
		t.Fatalf("the decision must be recorded once per request, got %d", len(again))
	}
	verifyRecord(t, home, req)
}

func TestGateFailsWhenAUnitTestIsRedOnBase(t *testing.T) {
	needNode(t)
	home, req := newHome(t)
	dir, boot := bakery(t, home, req)
	// The starter's vitest projects only collect test/worker/** and test/ui/**.
	if err := os.WriteFile(filepath.Join(dir, "test", "worker", "red.test.ts"), []byte("import { it, expect } from 'vitest';\nit('is red', () => { expect(1).toBe(2); });\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitio.Run(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitio.Run(dir, "commit", "-qm", "red test"); err != nil {
		t.Fatal(err)
	}
	gate, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir, Base: "main", Image: boot.Project.CageImage})
	if err != nil {
		t.Fatal(err)
	}
	if gate.Verdict != record.Fail {
		t.Fatalf("verdict %s", gate.Verdict)
	}
	report := lastReport(t, home, req, "project-gate")
	if len(report.Findings) != 1 || report.Findings[0].ID != "project-gate.unit" || report.Findings[0].Severity != record.Blocking {
		t.Fatalf("findings: %+v", report.Findings)
	}
	if !strings.Contains(strings.Join(report.Done, " "), "build, lint, typecheck") {
		t.Fatalf("done: %v", report.Done)
	}
	verifyRecord(t, home, req)
}

func TestBootstrapHonorsAndValidatesHostDiffCapEnv(t *testing.T) {
	home, req := newHome(t)
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	var existingDir string
	for _, want := range []int{1200, 0} {
		t.Setenv(project.DiffCapEnv, strconv.Itoa(want))
		dir := filepath.Join(t.TempDir(), "shop")
		if _, err := devops.Bootstrap(home, req, dir, cat, "shop"); err != nil {
			t.Fatalf("want=%d: %v", want, err)
		}
		existingDir = dir
		_, prefs, err := project.Load(dir)
		if err != nil || prefs.Budgets.DiffCapLines != want {
			t.Fatalf("want=%d: loaded %+v (%v)", want, prefs.Budgets, err)
		}
	}
	for _, bad := range []string{"-1", "abc", "10001"} {
		t.Setenv(project.DiffCapEnv, bad)
		dir := filepath.Join(t.TempDir(), "bad-shop")
		if _, err := devops.Bootstrap(home, req, dir, cat, "bad-shop"); err == nil || !strings.Contains(err.Error(), project.DiffCapEnv) {
			t.Fatalf("bad=%q: expected %s error, got %v", bad, project.DiffCapEnv, err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".t12")); !os.IsNotExist(err) {
			t.Fatalf("bad=%q: bootstrap wrote .t12 despite invalid env", bad)
		}
	}
	t.Setenv(project.DiffCapEnv, "bad")
	res, err := devops.Bootstrap(home, req, existingDir, cat, "shop")
	if err != nil || res.Created || res.Preferences.Budgets.DiffCapLines != 0 {
		t.Fatalf("re-bootstrap on existing repo should ignore invalid host env: res=%+v err=%v", res, err)
	}
}
