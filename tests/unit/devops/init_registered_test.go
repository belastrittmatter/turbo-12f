package devops_test

import (
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

// The cloud creates a new project's repository, registers it, then asks a runner to initialise it: the runner's init
// must take that registration as its own, and still refuse a name registered to another repository.
func TestInitTakesTheCloudsRegistrationOfTheSameRepositoryAsItsOwn(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if err := h.RegisterProject(record.ConnectedProject{Name: "planner", Repository: "ann/planner", RepoDir: record.ProjectDir(h.Dir, "planner")}); err != nil {
		t.Fatal(err)
	}
	res, err := devops.InitLocalProject(h, devops.InitOptions{Slug: "planner", Repository: "ann/planner", Actor: "ann@example.com"})
	if err != nil {
		t.Fatalf("init after the cloud registered the same repository: %v", err)
	}
	if res.Repository != "ann/planner" || res.StagingCommit == "" {
		t.Fatalf("init result %+v: want the repository bootstrapped", res)
	}
	if _, err := devops.InitLocalProject(h, devops.InitOptions{Slug: "planner", Repository: "bob/planner"}); !errors.Is(err, devops.ErrProjectExists) {
		t.Fatalf("init of a name registered to another repository: %v", err)
	}
}
