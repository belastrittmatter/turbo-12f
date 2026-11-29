package devops_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func bakeryProject(t *testing.T) project.Project {
	t.Helper()
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	return cat.NewProject("bakery")
}

func TestTheCIWorkflowPinsEveryActionToACommit(t *testing.T) {
	t.Parallel()
	text := devops.CIWorkflow(bakeryProject(t))
	uses := regexp.MustCompile(`uses: (\S+)`).FindAllStringSubmatch(text, -1)
	if len(uses) == 0 {
		t.Fatalf("the workflow uses no action:\n%s", text)
	}
	pinned := regexp.MustCompile(`@[0-9a-f]{40}$`)
	for _, u := range uses {
		if !pinned.MatchString(u[1]) {
			t.Errorf("action %s is not pinned to a commit: a moved tag would change what CI runs", u[1])
		}
	}
}

func TestTheCIWorkflowNeverRunsInAnImageOnlyTheFactoryHas(t *testing.T) {
	t.Parallel()
	p := bakeryProject(t)
	p.CageImage = "t12-local-cage:dev"
	text := devops.CIWorkflow(p)
	if strings.Contains(text, p.CageImage) {
		t.Errorf("the workflow runs in %s, which GitHub cannot pull:\n%s", p.CageImage, text)
	}
	if !strings.Contains(text, "    container: ") {
		t.Errorf("the workflow names no pullable image for a web-blog:\n%s", text)
	}
}

func TestARejectedCredentialWinsOverANetworkSymptom(t *testing.T) {
	t.Parallel()
	for _, out := range []string{
		"fetch failed: network error, then 403 Forbidden",
		"ECONNRESET while the API answered: Authentication error",
		"502 Bad Gateway: invalid token",
	} {
		if got := devops.Classify(out); got != devops.Credential {
			t.Errorf("Classify(%q) = %s, want %s", out, got, devops.Credential)
		}
	}
}

func TestAnArtifactHoldsFilesOnlyAndASymlinkKeepsNothing(t *testing.T) {
	t.Parallel()
	home, req := newHome(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(built, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(built, "index.js"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(built, "leak")); err != nil {
		t.Fatal(err)
	}
	_, err := devops.KeepArtifact(home, devops.Artifact{Project: "bakery-blog", Tree: "treeA", Request: req}, built)
	if err == nil {
		t.Error("an artifact with a symlink in it was kept")
	}
	if _, err := devops.LoadArtifact(home, "bakery-blog", "treeA"); err == nil {
		t.Error("a refused artifact can be promoted")
	}
}

func TestTwoRunsKeepingTheSameTreeBothSucceedAndLeaveOneArtifact(t *testing.T) {
	t.Parallel()
	home, req := newHome(t)
	const runs = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, runs)
	for i := range runs {
		built := filepath.Join(t.TempDir(), "dist")
		if err := os.MkdirAll(built, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(built, "index.js"), []byte("same build"), 0o644); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			<-start
			_, errs[i] = devops.KeepArtifact(home, devops.Artifact{Project: "bakery-blog", Tree: "treeA", Request: req}, built)
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("run %d: %v", i, err)
		}
	}
	art, err := devops.LoadArtifact(home, "bakery-blog", "treeA")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(art.Dir, "index.js")); err != nil || string(data) != "same build" {
		t.Errorf("the kept build: %q %v", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(filepath.Dir(art.Dir)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "treeA" {
			t.Errorf("a run left %s beside the artifact", e.Name())
		}
	}
}

func TestSRECanRollBackAfterAPromotionRolledItselfBackFromANewerTree(t *testing.T) {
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
	release("v3")
	if res := promote(&fakeDeployer{unhealthy: errors.New("GET /healthz: 500")}); res.Promotion.Outcome != "rolled-back" {
		t.Fatalf("v3: %+v", res.Promotion)
	}
	d := &fakeDeployer{}
	p, err := devops.RollBack(home, "bakery-blog", d, time.Now())
	if err != nil || p.Tree != v1 || p.Outcome != "rolled-back" || len(d.deployed) != 1 || d.deployed[0] != v1 {
		t.Fatalf("SRE rollback of the live v2: %+v %v, deployed %v; want one step back to v1 %.8s", p, err, d.deployed, v1)
	}
	if _, err := devops.RollBack(home, "bakery-blog", &fakeDeployer{}, time.Now()); err == nil {
		t.Fatal("rolled back a second time")
	}
}
