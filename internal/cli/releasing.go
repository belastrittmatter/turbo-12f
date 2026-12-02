package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func init() {
	commands["release"] = command{"signoff|hold|gate|merge [--home DIR] --conversation ID [--by NAME] [--why TEXT]", cmdRelease}
}

func cmdRelease(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	by := set.String("by", "", "who signs off, holds back or merges (default the Operator running this)")
	why := set.String("why", "", "hold: why the conversation waits")
	if err := parse(set, args[1:], "conversation"); err != nil {
		return err
	}
	switch verb {
	case "signoff", "gate", "merge":
	case "hold":
		if *why == "" {
			return fmt.Errorf("--why is required: the release body says why a request waits")
		}
	default:
		set.Usage()
		return errUsage
	}
	h, unlock, err := e.openHomeMode(*home, verb != "gate")
	if err != nil {
		return err
	}
	defer unlock()
	if *by == "" {
		if u, err := user.Current(); err == nil {
			*by = u.Username
		}
	}
	var mergedReqs []string
	if err := withReleaseLocks(h, verb, *req, func() error {
		g, cs, b, err := release.GateFor(h, *req)
		if err != nil {
			return err
		}
		switch verb {
		case "signoff":
			if !slices.ContainsFunc(cs, func(c release.Carried) bool { return c.Request == *req }) {
				return fmt.Errorf("request %s is not in the release (nothing of it merged, or it is delivered)", *req)
			}
			now := float64(time.Now().UnixMilli()) / 1000
			if err := release.LedgerOf(h, b.Project.Name).SignOff(release.SignOff{Request: *req, Tree: g.Tree, By: *by, At: now}); err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "%s signed off on staging tree %.12s by %s\n", *req, g.Tree, *by)
		case "hold":
			now := float64(time.Now().UnixMilli()) / 1000
			if err := release.LedgerOf(h, b.Project.Name).Hold(release.Hold{Request: *req, By: *by, Why: *why, At: now}); err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "%s is held back: %s\n", *req, *why)
		case "gate":
			checks, ok, err := release.LedgerOf(h, b.Project.Name).LoadChecks(g.Tree)
			if err != nil {
				return err
			}
			var cp *release.Checks
			if ok {
				cp = &checks
			}
			fmt.Fprint(e.stdout, release.GateText(g, cp))
			if !g.Green {
				return errFailed
			}
		case "merge":
			if err := releaseMerge(e, h, g, cs, b, *req, *by); err != nil {
				return err
			}
			for _, c := range cs {
				mergedReqs = append(mergedReqs, c.Request)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if verb == "merge" {
		recordOutcomesBestEffort(e, h, mergedReqs...)
	}
	return nil
}

func withReleaseLocks(h record.Home, verb, req string, fn func() error) error {
	if verb == "gate" {
		return fn()
	}
	return h.LockRequest(record.LockRelease, req, func() error {
		if verb == "merge" {
			return h.LockRequest(record.LockRunMerge, req, fn)
		}
		return fn()
	})
}

func releaseMerge(e env, h record.Home, g release.GateResult, cs []release.Carried, b release.Bound, req, by string) error {
	p := b.Project
	if !g.Green {
		fmt.Fprint(e.stdout, release.GateText(g, nil))
		return fmt.Errorf("the release gate is red; nothing is merged")
	}
	staging, err := gitio.Exec.RevParse(b.Repo, p.Branches.Staging)
	if err != nil {
		return err
	}
	tree, err := gitio.Exec.RevParse(b.Repo, staging+"^{tree}")
	if err != nil {
		return err
	}
	if tree != g.Tree {
		return fmt.Errorf("%s moved after the release gate was read (tree %.12s, gate judged %.12s); nothing is merged: run the release again", p.Branches.Staging, tree, g.Tree)
	}
	verifyReqs := []string{req}
	for _, c := range cs {
		if c.Request != "" && !slices.Contains(verifyReqs, c.Request) {
			verifyReqs = append(verifyReqs, c.Request)
		}
	}
	for _, id := range verifyReqs {
		if problems := h.Verify(id); len(problems) > 0 {
			return fmt.Errorf("record integrity check failed for %s: %s", id, strings.Join(problems, "; "))
		}
	}
	if _, err := gitio.Run(b.Repo, "checkout", "-q", p.Branches.Main); err != nil {
		return err
	}
	if _, err := gitio.Run(b.Repo, "-c", "user.name=t12 factory", "-c", "user.email=factory@t12.invalid", "merge", "-q", "--no-ff",
		"-m", fmt.Sprintf("Release %s, merged by %s", time.Now().UTC().Format("2006-01-02"), by), staging); err != nil {
		return fmt.Errorf("merge %s into %s: %w", p.Branches.Staging, p.Branches.Main, err)
	}
	if b.GitHub != "" {
		// gitio is the factory's offline git (GIT_ALLOW_PROTOCOL=none); publishing to GitHub is the one networked step.
		if out, errOut, err := ghrepo.OSGitRun(context.Background(), b.Repo, "push", "origin", "--", "refs/heads/"+p.Branches.Main+":refs/heads/"+p.Branches.Main); err != nil {
			return fmt.Errorf("push %s: %v %s", p.Branches.Main, err, strings.TrimSpace(out+"\n"+errOut))
		}
	}
	deployer := devops.AccountFromEnv(os.Getenv).Deployer(p.Name, b.Repo)
	if err := ensureBuilt(h, b, req, deployer); err != nil {
		return err
	}
	res, err := devops.Promote(h, devops.PromoteSpec{Request: req, Project: p.Name, RepoDir: b.Repo, Ref: p.Branches.Main, Deployer: deployer})
	if err != nil {
		return err
	}
	for _, c := range cs {
		outcome := res.Promotion.Outcome
		rolledBack := outcome == "failed" || outcome == "rolled-back"
		_, err := h.Append(c.Request, record.Event{Type: record.EvDelivered, Detail: map[string]any{"tree": g.Tree, "by": by,
			"promotion": outcome, "rolled_back": rolledBack}})
		if err != nil {
			return err
		}
		state := "delivered"
		switch {
		case rolledBack:
			state = "delivered (rolled back)"
		case outcome == "refused":
			state = "delivered to main, not promoted: " + res.Promotion.Detail
		}
		fmt.Fprintf(e.stdout, "%s: %s\n", c.Request, state)
	}
	fmt.Fprintf(e.stdout, "merged %s into %s; production: %s (%s)\n", p.Branches.Staging, p.Branches.Main, res.Promotion.Outcome, res.Promotion.Deployer)
	if res.Promotion.URL != "" {
		fmt.Fprintf(e.stdout, "production is live at %s\n", res.Promotion.URL)
	}
	if res.Promotion.Outcome == "refused" && res.Promotion.Detail != "" {
		fmt.Fprintf(e.stdout, "production was refused: %s\n", res.Promotion.Detail)
	}
	return nil
}

// ensureBuilt makes the built files of main's tree present on this host when a real deploy is about to upload them.
// A worker job starts with an empty scratch, so a tree whose artifact the staging dry-run kept (in the database) has
// no dist/ here: it is built again, the same way. A tree no staging dry-run kept is left alone: Promote refuses it.
func ensureBuilt(h record.Home, b release.Bound, req string, d devops.Deployer) error {
	if _, ok := d.(*devops.AccountDeployer); !ok {
		return nil
	}
	p := b.Project
	tree, err := gitio.Exec.RevParse(b.Repo, p.Branches.Main+"^{tree}")
	if err != nil {
		return err
	}
	art, err := devops.LoadArtifact(h, p.Name, tree)
	if errors.Is(err, db.ErrNotFound) || (err == nil && art.Dir != "") {
		return nil
	} else if err != nil {
		return err
	}
	res, err := devops.DeployDryRun(h, devops.DeploySpec{Request: req, RepoDir: b.Repo, Commit: p.Branches.Main, Image: p.CageImage})
	if err != nil {
		return err
	}
	if res.Verdict != record.Pass {
		return fmt.Errorf("the production build of %s failed (%s): see its deploy report; nothing was deployed", p.Branches.Main, res.Verdict)
	}
	return nil
}
