package devops

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	deployTargetKind   = "deploy-target"
	DeployTargetDryRun = "deploy target: dry-run only (no account, H10)"
	deployTargetSkel   = "deploy target: dry-run only (a Cloudflare token is set without an account id)"
)

var uploadSize = regexp.MustCompile(`Total Upload:\s*([^\n]+)`)

type DeploySpec struct {
	Request        string
	Lane           string
	RepoDir        string
	Commit         string
	Adapter        string
	Image          string
	CommandTimeout time.Duration
}

type DeployResult struct {
	Verdict  record.Verdict
	Commit   string
	Sandbox  string
	Command  CommandResult
	Upload   string
	Decision record.Ref
	Report   record.Ref
}

func DeployDryRun(home record.Home, spec DeploySpec) (DeployResult, error) {
	s, err := newSession(home, spec.Request, spec.Lane, "deploy-dry-run", spec.Adapter, spec.Image, spec.CommandTimeout)
	if err != nil {
		return DeployResult{}, err
	}
	defer s.close()
	b := newBuilder(s, "deploy-dry-run")
	res := DeployResult{}
	finish := func() (DeployResult, error) {
		verdict, ref, err := b.finish(s, "The deployable builds; the merge may go ahead",
			"Fix the build the dry-run names; it is a fix attempt in the lane", "Fix the environment the dry-run names, then rerun it")
		res.Verdict, res.Report = verdict, ref
		return res, err
	}

	ref := spec.Commit
	if ref == "" {
		ref = project.StagingBranchOf(spec.RepoDir)
	}
	if res.Commit, err = gitio.Exec.RevParse(spec.RepoDir, ref); err != nil {
		b.block("deploy.commit", "cannot resolve %q in %s: %v", ref, spec.RepoDir, err)
		return finish()
	}
	prod, ok, err := checkConfig(b, spec.RepoDir, res.Commit)
	if err != nil {
		return res, err
	} else if !ok {
		return finish()
	}
	dir, remove, err := s.checkout(spec.RepoDir, "deploy-dry-run", res.Commit)
	if err != nil {
		b.block("deploy.checkout", "%v", err)
		return finish()
	}
	defer remove()
	b.did("Checked out %.12s", res.Commit)
	res.Sandbox = s.adapter

	tc, problem, err := s.probe(dir, prod)
	if err != nil {
		return res, err
	}
	if problem != "" {
		b.block("deploy.toolchain", "%s", problem)
		return finish()
	}
	b.done("Toolchain: %s", tc)

	if _, err := os.Stat(filepath.Join(dir, "node_modules")); os.IsNotExist(err) {
		install, err := s.installWithCache(dir, prod.Commands.Install, func() (ran, error) {
			return s.install(dir, prod.Commands.Install, 0)
		})
		if err != nil {
			return res, err
		}
		cmdStr := strings.Join(prod.Commands.Install, " ")
		if !reportInstall(b, install, "deploy.install",
			fmt.Sprintf("Reused prepared dependencies for `%s` from cache", cmdStr),
			fmt.Sprintf("Ran `%s` %s: the tree had no node_modules", cmdStr, s.where()), false) {
			return finish()
		}
	}

	if res.Decision, err = recordTarget(s, b); err != nil {
		return res, err
	}

	run, err := s.caged("deploy-dry-run", dir, prod.Commands.DeployDryRun)
	if err != nil {
		return res, err
	}
	res.Command = commandResult(run)
	b.did("Ran `%s` in the %s cage", strings.Join(prod.Commands.DeployDryRun, " "), s.adapter)
	if !run.ok() {
		b.finding(record.Blocking, "deploy.dry-run", "%s", run.failure())
		return finish()
	}
	if m := uploadSize.FindStringSubmatch(run.Obs.Stdout + run.Obs.Stderr); m != nil {
		res.Upload = strings.TrimSpace(m[1])
		b.done("The deployable builds; wrangler reports Total Upload %s", res.Upload)
	} else {
		b.done("The deploy dry-run exited 0 in %.1fs", run.Obs.DurationS)
	}
	if AccountFromEnv(os.Getenv).Connected() {
		b.notDone("Nothing was uploaded: staging only builds the deployable; the release's production step deploys it")
	} else {
		b.notDone("Nothing was uploaded: no hosting account is connected, so the deploy stops at the dry-run")
	}
	tree, err := gitio.Exec.RevParse(spec.RepoDir, res.Commit+"^{tree}")
	if err != nil {
		return res, err
	}
	built := filepath.Join(dir, "dist")
	if _, err := os.Stat(built); err != nil {
		b.notDone("The dry-run left no dist/ to keep, so tree %.12s cannot be promoted", tree)
		return finish()
	}
	if _, err := KeepArtifact(s.home, Artifact{Project: prod.Name, Tree: tree, Commit: res.Commit, Request: spec.Request,
		At: float64(time.Now().UnixMilli()) / 1000}, built); err != nil {
		return res, err
	}
	b.done("Kept the deployable of tree %.12s for promotion to production", tree)
	return finish()
}

func recordTarget(s *session, b *builder) (record.Ref, error) {
	choice := DeployTargetDryRun
	reason := "No Cloudflare account or API token exists on this host (decision H10), so wrangler builds the deployable and stops before upload."
	if acct := AccountFromEnv(os.Getenv); acct.Connected() {
		choice = "deploy target: " + acct.Names() + " for production; this staging step stays a dry run"
		reason = "A hosting account is connected: the release's production step deploys there after the release gate. Staging never uploads."
	} else if os.Getenv("CLOUDFLARE_API_TOKEN") != "" {
		choice = deployTargetSkel
		reason = "A Cloudflare token is set without CLOUDFLARE_ACCOUNT_ID, so wrangler builds the deployable and stops before upload."
	}
	existing, err := s.home.Decisions(s.request)
	if err != nil {
		return record.Ref{}, err
	}
	if slices.ContainsFunc(existing, func(d record.Decision) bool { return d.Kind == deployTargetKind && d.Choice == choice }) {
		return record.Ref{}, nil
	}
	ref, err := s.home.WriteDecision(record.Decision{
		Request:  s.request,
		Lane:     s.lane,
		Kind:     deployTargetKind,
		Question: "Where does this project deploy?",
		Options:  []string{"Cloudflare Workers: a real deploy to the staging Worker", DeployTargetDryRun},
		Choice:   choice,
		Reason:   reason,
		By:       "factory:" + role,
	})
	if err != nil {
		return ref, err
	}
	b.did("Recorded the decision %q", choice)
	return ref, nil
}

type InstallSpec struct {
	Request string
	Lane    string
	Dir     string
	Command []string
	Image   string
	Timeout time.Duration
}

type InstallResult struct {
	Verdict record.Verdict
	Command CommandResult
	Report  record.Ref
}

func Install(home record.Home, spec InstallSpec) (InstallResult, error) {
	s, err := newSession(home, spec.Request, spec.Lane, "install-deps", "", spec.Image, spec.Timeout)
	if err != nil {
		return InstallResult{}, err
	}
	defer s.close()
	b := newBuilder(s, "install-deps")
	res := InstallResult{}
	finish := func() (InstallResult, error) {
		verdict, ref, err := b.finish(s, "Run the lane's checks", "Fix the dependency files and rerun the install", "Fix the environment or the network, then rerun the install")
		res.Verdict, res.Report = verdict, ref
		return res, err
	}
	argv := spec.Command
	if len(argv) == 0 {
		prod, _, err := project.LoadRepo(spec.Dir)
		if err != nil {
			b.finding(record.Blocking, "config.check", "%v", err)
			return finish()
		}
		argv = prod.Commands.Install
	}
	r, err := s.installWithCache(spec.Dir, argv, func() (ran, error) {
		return s.installWithRetries(spec.Dir, argv, InstallTimeoutRetries, func(r ran) {
			b.did("`%s` timed out after %.0fs; ran it again with twice the time, on the packages it had already downloaded", strings.Join(argv, " "), r.Obs.DurationS)
		})
	})
	if err != nil {
		return res, err
	}
	res.Command = commandResult(r)
	cmdStr := strings.Join(argv, " ")
	reportInstall(b, r, "install",
		fmt.Sprintf("Reused prepared dependencies for `%s` in %s from cache", cmdStr, spec.Dir),
		fmt.Sprintf("Ran `%s` in %s %s", cmdStr, spec.Dir, s.where()), true)
	return finish()
}
