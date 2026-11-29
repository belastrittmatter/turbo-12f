package devops_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

type fakeDeployer struct {
	errs      []error
	unhealthy error
	deployed  []string
}

func (f *fakeDeployer) Name() string { return "fake" }
func (f *fakeDeployer) Deploy(env string, a devops.Artifact) (string, error) {
	f.deployed = append(f.deployed, a.Tree)
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		return "", err
	}
	return "uploaded " + a.Tree, nil
}
func (f *fakeDeployer) Healthy(string) error { return f.unhealthy }

func releaseRepo(t *testing.T) (repo string, tree func(ref string) string, git func(args ...string) string) {
	t.Helper()
	repo = t.TempDir()
	git = func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tree = func(ref string) string { return git("rev-parse", ref+"^{tree}") }
	git("init", "-q", "-b", "staging")
	if err := os.WriteFile(filepath.Join(repo, "app"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "app")
	git("commit", "-q", "-m", "v1")
	git("branch", "main")
	return repo, tree, git
}

func keep(t *testing.T, home record.Home, req, tree string) {
	t.Helper()
	built := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(built, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(built, "index.js"), []byte("export default {} // "+tree), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.KeepArtifact(home, devops.Artifact{Project: "bakery-blog", Tree: tree, Request: req}, built); err != nil {
		t.Fatal(err)
	}
}

func TestPromotionDeploysOnlyATreeThatRanOnStaging(t *testing.T) {
	home, req := newHome(t)
	repo, tree, git := releaseRepo(t)
	keep(t, home, req, tree("staging"))
	d := &fakeDeployer{}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.Promotion.Outcome != "promoted" || len(d.deployed) != 1 || d.deployed[0] != tree("main") {
		t.Fatalf("promotion of a staged tree: %+v, deployed %v", res, d.deployed)
	}

	git("checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(repo, "app"), []byte("hotfix straight on main"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "hotfix")
	d = &fakeDeployer{}
	res, err = devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || res.Promotion.Outcome != "refused" || len(d.deployed) != 0 {
		t.Fatalf("a tree that never ran on staging: %+v, deployed %v", res, d.deployed)
	}
	history, err := devops.Promotions(home, "bakery-blog")
	if err != nil || len(history) != 2 || history[1].Outcome != "refused" {
		t.Fatalf("promotions %+v %v", history, err)
	}
}

func TestAnArtifactWhoseBuiltFilesAreNotOnThisHostIsKeptButRefusedByPromote(t *testing.T) {
	home, req := newHome(t)
	repo, tree, _ := releaseRepo(t)
	staged := tree("staging")
	keep(t, home, req, staged)
	art, err := devops.LoadArtifact(home, "bakery-blog", staged)
	if err != nil || art.Dir == "" {
		t.Fatalf("a kept artifact has its built files here: %+v %v", art, err)
	}
	if err := os.RemoveAll(filepath.Dir(art.Dir)); err != nil {
		t.Fatal(err)
	}
	art, err = devops.LoadArtifact(home, "bakery-blog", staged)
	if err != nil || art.Dir != "" || art.Tree != staged || art.Request != req {
		t.Fatalf("the record outlives its cached dist, with no Dir: %+v %v", art, err)
	}
	d := &fakeDeployer{}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || res.Promotion.Outcome != "refused" || len(d.deployed) != 0 {
		t.Fatalf("promoting a tree whose build is not here: %+v, deployed %v", res, d.deployed)
	}
	report := lastReport(t, home, req, "promote")
	if !slices.ContainsFunc(report.Findings, func(f record.Finding) bool { return f.Rule == "promote.no-build" }) {
		t.Fatalf("no promote.no-build finding: %+v", report.Findings)
	}

	keep(t, home, req, staged)
	if art, err = devops.LoadArtifact(home, "bakery-blog", staged); err != nil || art.Dir == "" {
		t.Fatalf("keeping the tree again restores its built files: %+v %v", art, err)
	}
	res, err = devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
	if err != nil || res.Verdict != record.Pass || len(d.deployed) != 1 {
		t.Fatalf("promotion once the build is back: %+v %v, deployed %v", res, err, d.deployed)
	}
}

func TestAFailedPromotionIsRetriedRefusedOrAnIncidentByItsClass(t *testing.T) {
	for name, tc := range map[string]struct {
		errs    []error
		verdict record.Verdict
		outcome string
		class   string
		tries   int
	}{
		"network twice, then fine": {[]error{errors.New("fetch failed: ECONNRESET"), errors.New("503 Service Unavailable")}, record.Pass, "promoted", "", 3},
		"token rejected":           {[]error{errors.New("Authentication error [code: 10000]: 403")}, record.Blocked, "failed", "credential", 1},
		"script too big":           {[]error{errors.New("Your Worker exceeded the size limit of 3 MiB")}, record.Fail, "failed", "incident", 1},
		"network every time":       {[]error{errors.New("ETIMEDOUT"), errors.New("ETIMEDOUT"), errors.New("ETIMEDOUT"), errors.New("ETIMEDOUT")}, record.Fail, "failed", "transient", 4},
	} {
		t.Run(name, func(t *testing.T) {
			home, req := newHome(t)
			repo, tree, _ := releaseRepo(t)
			keep(t, home, req, tree("staging"))
			d := &fakeDeployer{errs: tc.errs}
			res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d, Wait: time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			if res.Verdict != tc.verdict || res.Promotion.Outcome != tc.outcome || res.Promotion.Class != tc.class || len(d.deployed) != tc.tries {
				t.Fatalf("got %s/%s/%s after %d tries; want %s/%s/%s after %d", res.Verdict, res.Promotion.Outcome, res.Promotion.Class, len(d.deployed),
					tc.verdict, tc.outcome, tc.class, tc.tries)
			}
		})
	}
}

func TestAnUnhealthyPromotionRollsTheCodeBackToThePreviousTree(t *testing.T) {
	home, req := newHome(t)
	repo, tree, git := releaseRepo(t)
	v1 := tree("staging")
	keep(t, home, req, v1)
	if _, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: &fakeDeployer{}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "v2")
	v2 := tree("staging")
	keep(t, home, req, v2)
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "release", "staging")
	d := &fakeDeployer{unhealthy: errors.New("GET /healthz: 500")}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || res.Promotion.Outcome != "rolled-back" || res.Promotion.Tree != v1 || res.Promotion.Previous != v2 ||
		len(d.deployed) != 2 || d.deployed[0] != v2 || d.deployed[1] != v1 {
		t.Fatalf("rollback: %+v, deployed %v (v1 %.8s, v2 %.8s)", res.Promotion, d.deployed, v1, v2)
	}
}

func TestDeployFailuresAreClassified(t *testing.T) {
	for out, want := range map[string]devops.FailureClass{
		"✘ [ERROR] Authentication error [code: 10000]":    devops.Credential,
		"A request to the Cloudflare API failed: 403":     devops.Credential,
		"fetch failed: getaddrinfo ENOTFOUND api.cf.com":  devops.Transient,
		"Cloudflare API: 502 Bad Gateway":                 devops.Transient,
		"Your Worker exceeded the size limit of 3 MiB":    devops.Incident,
		"D1 migration 0003 failed: no such column author": devops.Incident,
	} {
		if got := devops.Classify(out); got != want {
			t.Errorf("Classify(%q) = %s, want %s", out, got, want)
		}
	}
}

func TestTheBootstrapCommitsAReadOnlyCIWorkflowOfTheGateCommands(t *testing.T) {
	home, req := newHome(t)
	repo, res := bakery(t, home, req)
	ci, err := os.ReadFile(filepath.Join(repo, devops.CIPath))
	if err != nil {
		t.Fatal(err)
	}
	text := string(ci)
	for _, want := range []string{"pull_request:\n    branches: [main]", "push:\n    branches: [staging]", "permissions:\n  contents: read",
		"run: npm ci", "run: npm run build", "run: npm run lint", "run: npm run typecheck", "run: npm test"} {
		if !strings.Contains(text, want) {
			t.Errorf("ci.yml lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "secrets.") || strings.Contains(text, "@v") {
		t.Errorf("ci.yml uses a secret or an unpinned action:\n%s", text)
	}
	cmd := exec.Command("git", "-C", repo, "ls-files", "--error-unmatch", devops.CIPath)
	if out, err := cmd.CombinedOutput(); err != nil || res.MainCommit == "" {
		t.Fatalf("ci.yml is not in the bootstrap commit: %v %s", err, out)
	}
}

func TestSRERollsBackOneVersionWithinADayAndNoFurther(t *testing.T) {
	home, req := newHome(t)
	repo, tree, git := releaseRepo(t)
	v1 := tree("staging")
	keep(t, home, req, v1)
	if _, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: &fakeDeployer{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err == nil {
		t.Fatal("rolled back the first version ever promoted")
	}
	if err := os.WriteFile(filepath.Join(repo, "app"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "v2")
	keep(t, home, req, tree("staging"))
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "release", "staging")
	if _, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: &fakeDeployer{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now().Add(25*time.Hour)); err == nil {
		t.Fatal("rolled back a day after the promotion")
	}
	d := &fakeDeployer{}
	p, err := devops.RollBack(home, "bakery-blog", d, time.Now())
	if err != nil || p.Tree != v1 || len(d.deployed) != 1 || d.deployed[0] != v1 {
		t.Fatalf("rollback: %+v %v, deployed %v", p, err, d.deployed)
	}
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err == nil {
		t.Fatal("rolled back twice")
	}
}

func TestAPromotionAfterAnSRERollbackFallsBackToTheLiveTree(t *testing.T) {
	t.Parallel()
	home, req := newHome(t)
	repo, tree, git := releaseRepo(t)
	promote := func(d *fakeDeployer) devops.PromoteResult {
		t.Helper()
		res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	release := func(content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "app"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git("checkout", "-q", "staging")
		git("commit", "-q", "-am", content)
		keep(t, home, req, tree("staging"))
		git("checkout", "-q", "main")
		git("merge", "-q", "--no-ff", "-m", "release "+content, "staging")
		return tree("staging")
	}
	v1 := tree("staging")
	keep(t, home, req, v1)
	promote(&fakeDeployer{})
	release("v2")
	promote(&fakeDeployer{})
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	v3 := release("v3")
	d := &fakeDeployer{unhealthy: errors.New("GET /healthz: 500")}
	res := promote(d)
	if res.Promotion.Outcome != "rolled-back" || res.Promotion.Tree != v1 || res.Promotion.Previous != v3 || len(d.deployed) != 2 || d.deployed[1] != v1 {
		t.Fatalf("fell back to %+v, deployed %v; want the live v1 %.8s", res.Promotion, d.deployed, v1)
	}
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err == nil {
		t.Fatal("rolled back a second time")
	}
}

// Promoting the tree that is already live after an SRE rollback has nothing earlier to fall back to: the v2 that
// was rolled away from is not redeployed when the health check fails.
func TestPromotingTheLiveTreeAfterARollbackDoesNotFallBackToTheVersionRolledAwayFrom(t *testing.T) {
	t.Parallel()
	home, req := newHome(t)
	repo, tree, git := releaseRepo(t)
	v1 := tree("staging")
	v1Commit := git("rev-parse", "main")
	keep(t, home, req, v1)
	promote := func(d *fakeDeployer) devops.PromoteResult {
		t.Helper()
		res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	promote(&fakeDeployer{})
	if err := os.WriteFile(filepath.Join(repo, "app"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "v2")
	v2 := tree("staging")
	keep(t, home, req, v2)
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "release", "staging")
	promote(&fakeDeployer{})
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	git("reset", "-q", "--hard", v1Commit)
	d := &fakeDeployer{unhealthy: errors.New("GET /healthz: 500")}
	res := promote(d)
	if res.Verdict != record.Fail || res.Promotion.Outcome != "failed" || res.Promotion.Tree != v1 {
		t.Fatalf("promotion: %+v", res.Promotion)
	}
	if len(d.deployed) != 1 || d.deployed[0] != v1 {
		t.Fatalf("deployed %v; want only v1 %.8s, never the v2 %.8s that was rolled away from", d.deployed, v1, v2)
	}
}

// Promoting the live tree again after a rollback falls back to the tree it replaced when it was promoted, and a
// successful promotion records that tree as Previous. The live tree got there by an automatic rollback (v3 failed
// health) or by SRE's rollback.
func TestPromotingTheLiveTreeAgainAfterARollbackFallsBackToWhatItReplaced(t *testing.T) {
	t.Parallel()
	type scenario struct {
		name string
		// run leaves the live tree rolled back to, and returns it, the commit that holds it, and the tree it replaced.
		run func(t *testing.T, promote func(*fakeDeployer) devops.PromoteResult, release func(string) (string, string), home record.Home) (live, commit, replaced string)
	}
	for _, sc := range []scenario{
		{"v1, v2, then v3 fails health and rolls back to v2", func(t *testing.T, promote func(*fakeDeployer) devops.PromoteResult, release func(string) (string, string), _ record.Home) (string, string, string) {
			v1, _ := release("v1")
			promote(&fakeDeployer{})
			v2, v2Commit := release("v2")
			promote(&fakeDeployer{})
			release("v3")
			if res := promote(&fakeDeployer{unhealthy: errors.New("GET /healthz: 500")}); res.Promotion.Outcome != "rolled-back" || res.Promotion.Tree != v2 {
				t.Fatalf("v3: %+v", res.Promotion)
			}
			return v2, v2Commit, v1
		}},
		{"v0, v1, v2, then SRE rolls back to v1", func(t *testing.T, promote func(*fakeDeployer) devops.PromoteResult, release func(string) (string, string), home record.Home) (string, string, string) {
			v0, _ := release("v0")
			promote(&fakeDeployer{})
			v1, v1Commit := release("v1")
			promote(&fakeDeployer{})
			release("v2")
			promote(&fakeDeployer{})
			if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			return v1, v1Commit, v0
		}},
	} {
		for _, healthy := range []bool{false, true} {
			t.Run(sc.name+map[bool]string{false: ", unhealthy", true: ", healthy"}[healthy], func(t *testing.T) {
				t.Parallel()
				home, req := newHome(t)
				repo, tree, git := releaseRepo(t)
				promote := func(d *fakeDeployer) devops.PromoteResult {
					t.Helper()
					res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "bakery-blog", RepoDir: repo, Deployer: d})
					if err != nil {
						t.Fatal(err)
					}
					return res
				}
				release := func(content string) (string, string) {
					t.Helper()
					if err := os.WriteFile(filepath.Join(repo, "app"), []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
					git("checkout", "-q", "staging")
					git("commit", "-q", "-a", "--allow-empty", "-m", content)
					keep(t, home, req, tree("staging"))
					git("checkout", "-q", "main")
					git("merge", "-q", "--no-ff", "-m", "release "+content, "staging")
					return tree("staging"), git("rev-parse", "main")
				}
				live, commit, replaced := sc.run(t, promote, release, home)
				git("reset", "-q", "--hard", commit)
				d := &fakeDeployer{}
				if !healthy {
					d.unhealthy = errors.New("GET /healthz: 500")
				}
				res := promote(d)
				if healthy {
					if res.Promotion.Outcome != "promoted" || res.Promotion.Tree != live || res.Promotion.Previous != replaced {
						t.Fatalf("promotion: %+v; want promoted %.8s with previous %.8s", res.Promotion, live, replaced)
					}
					return
				}
				if res.Verdict != record.Fail || res.Promotion.Outcome != "rolled-back" || res.Promotion.Tree != replaced || res.Promotion.Previous != live ||
					len(d.deployed) != 2 || d.deployed[0] != live || d.deployed[1] != replaced {
					t.Fatalf("promotion: %+v, deployed %v; want a fall back to %.8s", res.Promotion, d.deployed, replaced)
				}
			})
		}
	}
}
