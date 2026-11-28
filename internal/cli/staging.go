package cli

import (
	"cmp"
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
)

func commitOnStaging(repo string, edit func(dir string) error, msg string, paths ...string) (string, error) {
	p, _, err := product.LoadRepo(repo)
	if err != nil {
		return "", err
	}
	staging := cmp.Or(p.Branches.Staging, product.StagingBranchOf(repo))
	old, err := gitio.Run(repo, "rev-parse", "refs/heads/"+staging)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "t12-staging-")
	if err != nil {
		return "", err
	}
	if err := os.Remove(dir); err != nil {
		return "", err
	}
	if _, err := gitio.Run(repo, "worktree", "add", "--detach", dir, old); err != nil {
		return "", err
	}
	defer func() {
		_, _ = gitio.Run(repo, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
	}()
	if err := edit(dir); err != nil {
		return "", err
	}
	if _, err := gitio.Run(dir, append([]string{"add", "--"}, paths...)...); err != nil {
		return "", err
	}
	if _, err := gitio.Run(dir, "-c", "user.name=t12", "-c", "user.email=t12@localhost", "commit", "-q", "-m", msg); err != nil {
		return "", err
	}
	head, err := gitio.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if _, err := gitio.Run(repo, "update-ref", "refs/heads/"+staging, head, old); err != nil {
		return "", fmt.Errorf("staging moved while the change was committed; run it again: %w", err)
	}
	return head, nil
}
