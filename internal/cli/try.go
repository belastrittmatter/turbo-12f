package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/trysite"
)

func init() {
	commands["try"] = command{"publish [--home DIR] --conversation ID [--by NAME] [--ref BRANCH] | sweep", cmdTry}
}

// cmdTry is the factory's free test site: publish builds the project's staging (else main) tip and puts it online on the
// factory's own hosting account for a few hours; sweep deletes the sites that expired. Both read the account and the
// limits from the T12_TRY_* environment (internal/trysite).
func cmdTry(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "publish: the conversation the test site is for")
	by := set.String("by", "", "publish: who asked")
	ref := set.String("ref", "", "publish: the branch to publish (default the project's staging branch, else main)")
	if err := parse(set, args[1:]); err != nil {
		return err
	}
	cfg, err := trysite.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	switch verb {
	case "sweep":
		rep, err := trysite.Open(e.DB).Sweep(context.Background(), cfg.Providers(hosting.Adapter{}))
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "test sites: %d expired site(s) deleted\n", rep.Deleted)
		for _, f := range rep.Failed {
			fmt.Fprintf(e.stderr, "test sites: %v\n", f)
		}
		return nil
	case "publish":
		if *req == "" {
			return errors.New("--conversation is required")
		}
		h, unlock, err := e.openActiveHome(*home)
		if err != nil {
			return err
		}
		defer unlock()
		return tryPublish(e, h, cfg, *req, *by, *ref)
	}
	set.Usage()
	return errUsage
}

func tryPublish(e env, h record.Home, cfg trysite.Config, req, by, ref string) error {
	b, err := release.BoundOf(h, req)
	if err != nil {
		return err
	}
	p := b.Project
	branch := cmp.Or(ref, project.StagingBranchOf(b.Repo), p.Branches.Staging)
	commit, err := gitio.Exec.RevParse(b.Repo, branch)
	if err != nil {
		if ref != "" {
			return fmt.Errorf("cannot read %s: %w", ref, err)
		}
		branch = cmp.Or(p.Branches.Main, project.DefaultMainBranch)
		if commit, err = gitio.Exec.RevParse(b.Repo, branch); err != nil {
			return fmt.Errorf("the project has neither a staging nor a main branch to publish: %w", err)
		}
	}
	tree, err := gitio.Exec.RevParse(b.Repo, commit+"^{tree}")
	if err != nil {
		return err
	}
	info, err := hosting.Inspect(gitio.Tree{Dir: b.Repo}, commit)
	if err != nil {
		return fmt.Errorf("reading the project's deploy configuration: %w", err)
	}
	fmt.Fprintf(e.stdout, "test site: publishing %s at %.12s\n", branch, commit)
	build := func(ctx context.Context) (string, error) {
		art, err := devops.LoadArtifact(h, p.Name, tree)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return "", err
		}
		if err == nil && art.Dir != "" {
			return art.Dir, nil
		}
		res, err := devops.DeployDryRun(h, devops.DeploySpec{Request: req, RepoDir: b.Repo, Commit: commit, Image: p.CageImage})
		if err != nil {
			return "", err
		}
		if res.Verdict != record.Pass {
			return "", fmt.Errorf("the build did not pass (%s): see the deploy report of %s", res.Verdict, req)
		}
		if art, err = devops.LoadArtifact(h, p.Name, tree); err != nil {
			return "", err
		}
		if art.Dir == "" {
			return "", errors.New("the build kept no output to publish")
		}
		return art.Dir, nil
	}
	out, err := trysite.Open(e.DB).Publish(context.Background(), cfg, cfg.Providers(hosting.Adapter{}),
		trysite.Request{Project: p.Name, Tree: tree, RequestID: req, By: by, Info: info}, build)
	if out.Swept > 0 {
		fmt.Fprintf(e.stdout, "test site: %d expired site(s) deleted first\n", out.Swept)
	}
	for _, n := range out.Notes {
		fmt.Fprintf(e.stdout, "test site: %s\n", n)
	}
	if err != nil {
		return err
	}
	switch out.State {
	case trysite.Live:
		fmt.Fprintf(e.stdout, "test site: live at %s until %s\n", out.URL, out.ExpiresAt.UTC().Format("15:04 UTC"))
	default:
		fmt.Fprintf(e.stdout, "test site: refused: %s\n", out.Reason)
	}
	return nil
}
