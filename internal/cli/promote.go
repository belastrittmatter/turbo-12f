package cli

import (
	"cmp"
	"flag"
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func init() {
	commands["promote"] = command{"[--home DIR] --conversation ID [--ref main]", cmdPromote}
}

func cmdPromote(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "the conversation whose release was merged")
	ref := set.String("ref", "", "the branch production runs (default the project's main branch)")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := release.BoundOf(h, *req)
	if err != nil {
		return err
	}
	branch := cmp.Or(*ref, b.Project.Branches.Main, project.DefaultMainBranch)
	res, err := devops.Promote(h, devops.PromoteSpec{Request: *req, Project: b.Project.Name, RepoDir: b.Repo, Ref: branch, Deployer: devops.AccountFromEnv(os.Getenv).Deployer(b.Project.Name, b.Repo)})
	if err != nil {
		return err
	}
	pr := res.Promotion
	fmt.Fprintf(e.stdout, "%s: tree %.12s (%s) by %s\n", pr.Outcome, pr.Tree, branch, pr.Deployer)
	if pr.URL != "" {
		fmt.Fprintf(e.stdout, "  live at %s\n", pr.URL)
	}
	if pr.Detail != "" {
		fmt.Fprintf(e.stdout, "  %s\n", pr.Detail)
	}
	if res.Verdict != record.Pass {
		return errFailed
	}
	return nil
}
