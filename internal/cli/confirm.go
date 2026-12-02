package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func loadProjectOnStaging(repoDir string) (prod project.Project, stagingBranch string, ok bool) {
	cfg, err := project.StagingConfig(repoDir)
	if err != nil {
		return project.Project{}, "", false
	}
	return cfg.Project, cfg.Project.Branches.Staging, true
}

func isAdoptedExistingRepo(repoDir string, prod project.Project) bool {
	if prod.Repository != "" {
		return true
	}
	_, err := os.Stat(project.ConfigPathIn(repoDir))
	return os.IsNotExist(err)
}

func recordIntegrations(h record.Home, repo, projectName, req string, c rolecontext.ConfirmResult) error {
	change, err := spec.LoadAt(repo, c.Commit, c.ChangeID)
	if err != nil {
		return err
	}
	if len(change.Integrations) == 0 {
		return nil
	}
	return projectenv.Open(h).SetIntegrations(projectName, req, change.Integrations)
}

func cmdConfirm(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	acceptor := set.String("acceptor", "", "the person who accepts the conversation")
	dir := set.String("project-dir", "", "where the project repository lives (default ~/t12/SLUG)")
	name := set.String("name", "", "project name (slug)")
	slug := set.String("github", "", "owner/name of the GitHub repository for the release pull request")
	if err := parse(set, args, "conversation", "acceptor"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	conv, convErr := rolecontext.View(h, *req)
	projectName := *name
	if projectName == "" && convErr == nil {
		projectName = conv.Project
	}
	if projectName == "" {
		fmt.Fprintln(e.stderr, "t12: --name is required")
		set.Usage()
		return errUsage
	}
	projectPath := *dir
	if projectPath == "" && convErr == nil && conv.ProjectDir != "" {
		projectPath = conv.ProjectDir
	}
	if projectPath == "" {
		if projectName == "." || projectName == ".." || strings.ContainsAny(projectName, "/\\") || record.ReservedProjectNames[projectName] {
			return fmt.Errorf("project name %q cannot be used as a directory under %s", projectName, filepath.Dir(h.Dir))
		}
		projectPath = record.ProjectDir(h.Dir, projectName)
	}
	repo, err := filepath.Abs(projectPath)
	if err != nil {
		return err
	}
	githubSlug := *slug
	if githubSlug == "" && convErr == nil {
		githubSlug = conv.Repository
	}
	return h.LockRequest(record.LockConfirm, *req, func() error {
		gate, err := rolecontext.Gate(h, *req)
		if err != nil {
			return err
		}
		if gate.Open {
			return fmt.Errorf("the start gate is open: %s", gate.Reason)
		}
		if _, err := devops.UseHostToolchain(); err != nil {
			return err
		}

		var gateBase, gateImage string
		if adoptedProd, adoptedStaging, ok := loadProjectOnStaging(repo); ok && isAdoptedExistingRepo(repo, adoptedProd) {
			gateBase = adoptedStaging
			gateImage = adoptedProd.CageImage
			if githubSlug == "" {
				githubSlug = adoptedProd.Repository
			}
			fmt.Fprintf(e.stdout, "project repo: %s (adopted, branch %s)\n", repo, gateBase)
		} else {
			cat, err := project.Embedded(gate.ProjectType)
			if err != nil {
				return err
			}
			if err := cat.Buildable(); err != nil {
				return err
			}
			if os.Getenv("T12_UI_PROGRESS") == "1" {
				fmt.Fprintln(e.stdout, "setup: setting up project repository...")
			}
			boot, err := devops.Bootstrap(h, *req, repo, cat, projectName)
			if err != nil {
				return err
			}
			gateImage = boot.Project.CageImage
			fmt.Fprintf(e.stdout, "project repo: %s (created: %v)\n", boot.RepoDir, boot.Created)
		}

		if os.Getenv("T12_UI_PROGRESS") == "1" {
			fmt.Fprintln(e.stdout, "project-gate: running project gate checks...")
		}
		g, err := devops.ProjectGate(h, devops.GateSpec{Request: *req, RepoDir: repo, Base: gateBase, Image: gateImage})
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "project gate: %s (%s, sandbox %s)\n", g.Verdict, g.Toolchain, g.Sandbox)
		var noopGates []string
		unitNoop := false
		for _, chk := range g.Checks {
			if chk.Coverage == record.CoverageNoopTrue {
				noopGates = append(noopGates, chk.Name)
				if chk.Name == "unit" {
					unitNoop = true
				}
			}
		}
		if len(noopGates) > 0 {
			if unitNoop {
				fmt.Fprintf(e.stderr, "warning: project gate unit check is a no-op (no unit tests ran; no-op steps: %s)\n", strings.Join(noopGates, ", "))
			} else {
				fmt.Fprintf(e.stderr, "warning: project gate check(s) use no-op commands (%s)\n", strings.Join(noopGates, ", "))
			}
		}
		if g.Verdict != record.Pass {
			return projectGateFailure(h.Dir, *req, g)
		}
		if os.Getenv("T12_UI_PROGRESS") == "1" {
			fmt.Fprintln(e.stdout, "confirm: committing spec to staging...")
		}
		c, err := rolecontext.Confirm(h, *req, *acceptor, repo)
		if err != nil {
			return err
		}
		detail := map[string]any{
			"repo": repo, "github": githubSlug, "change": c.ChangeID,
		}
		if _, err := h.Append(*req, record.Event{Type: record.EvProjectBound, Detail: detail}); err != nil {
			return err
		}
		if name, nerr := project.NameAt(repo); nerr == nil {
			if err := h.SetProject(*req, name); err != nil {
				return err
			}
			if err := recordIntegrations(h, repo, name, *req, c); err != nil {
				return err
			}
		}
		fmt.Fprintf(e.stdout, "confirmed by %s: change %s committed on staging at %s\nnext: t12 run --home %s --conversation %s\n", *acceptor, c.ChangeID, short(c.Commit), h.Dir, *req)
		return nil
	})
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func projectGateFailure(homeDir, req string, g devops.GateResult) error {
	var names []string
	var detail string
	for _, chk := range g.Checks {
		if chk.Status == "failed" {
			names = append(names, chk.Name)
			if detail == "" && strings.TrimSpace(chk.Detail) != "" {
				detail = strings.TrimSpace(chk.Detail)
			}
		}
	}
	if detail == "" {
		for _, f := range g.Findings {
			if f.Severity == record.Blocking && strings.TrimSpace(f.Message) != "" {
				detail = strings.TrimSpace(f.Message)
				break
			}
		}
	}
	switch {
	case len(names) > 0 && detail != "":
		return fmt.Errorf("project gate did not pass (%s): %s", strings.Join(names, ", "), detail)
	case detail != "":
		return fmt.Errorf("project gate did not pass: %s", detail)
	case len(names) > 0:
		return fmt.Errorf("project gate did not pass (%s); see `t12 conversation reports --home %s --conversation %s`", strings.Join(names, ", "), homeDir, req)
	default:
		return fmt.Errorf("project gate did not pass; see `t12 conversation reports --home %s --conversation %s`", homeDir, req)
	}
}

type binding struct{ repo, github, change, confirmed string }

func boundProject(h record.Home, req string) (binding, error) {
	events, err := h.Events(req)
	if err != nil {
		return binding{}, err
	}
	var b binding
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			b.repo, _ = ev.Detail["repo"].(string)
			b.github, _ = ev.Detail["github"].(string)
			b.change, _ = ev.Detail["change"].(string)
		}
		if ev.Type == record.EvConfirmed {
			b.confirmed, _ = ev.Detail["commit"].(string)
		}
	}
	if b.repo == "" {
		return b, fmt.Errorf("conversation %s is not confirmed yet; run `t12 confirm`", req)
	}
	return b, nil
}
