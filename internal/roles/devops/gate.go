package devops

import (
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
)

type GateSpec struct {
	Request        string
	Lane           string
	RepoDir        string
	Base           string
	Adapter        string
	Image          string
	CommandTimeout time.Duration
}

type CommandResult struct {
	Name      string               `json:"name"`
	Argv      []string             `json:"argv"`
	ExitCode  int                  `json:"exit_code"`
	TimedOut  bool                 `json:"timed_out"`
	DurationS float64              `json:"duration_s"`
	Sandbox   string               `json:"sandbox"`
	Coverage  record.CheckCoverage `json:"coverage,omitempty"`
	Evidence  record.Ref           `json:"evidence"`
}

type GateResult struct {
	Verdict   record.Verdict
	Commit    string
	Sandbox   string
	Toolchain Toolchain
	Commands  []CommandResult
	Checks    []record.CheckResult
	Findings  []record.Finding
	Report    record.Ref
}

func commandResult(r ran) CommandResult {
	return CommandResult{Name: r.Name, Argv: r.Obs.Argv, ExitCode: r.Obs.ExitCode, TimedOut: r.Obs.TimedOut,
		DurationS: r.Obs.DurationS, Sandbox: r.Obs.Sandbox, Coverage: product.CommandCoverage(r.Obs.Argv), Evidence: r.Ref}
}

func ProjectGate(home record.Home, spec GateSpec) (GateResult, error) {
	s := newHostSession(home, spec.Request, spec.Lane, "project-gate", spec.CommandTimeout)
	defer s.close()
	if err := s.startStep(); err != nil {
		return GateResult{}, err
	}
	b := newBuilder(s, "project-gate")
	res := GateResult{}
	finish := func() (GateResult, error) {
		res.Checks = b.r.Checks
		res.Findings = b.r.Findings
		verdict, ref, err := b.finish(s, "The Orchestrator may start lanes from "+res.Commit,
			"Fix what is red on the base commit, then rerun the project gate", "Fix the environment the gate names, then rerun the project gate")
		res.Verdict, res.Report = verdict, ref
		return res, err
	}

	progress("project-gate: checking product config and skills...")
	base := spec.Base
	if base == "" {
		base = product.StagingBranchOf(spec.RepoDir)
	}
	var err error
	if res.Commit, err = gitio.Exec.RevParse(spec.RepoDir, base); err != nil {
		b.block("project-gate.base", "cannot resolve base %q in %s: %v", base, spec.RepoDir, err)
		return finish()
	}
	b.did("Resolved base %s to %.12s", base, res.Commit)

	prod, ok, err := checkConfig(b, spec.RepoDir, res.Commit)
	if err != nil {
		return res, err
	}
	if !ok {
		return finish()
	}
	b.done("%s and %s are valid", product.ProductPath, product.PreferencesPath)
	skills, err := skillmap.Load()
	if err != nil {
		return res, err
	}
	for _, problem := range skills.Check() {
		b.finding(record.Blocking, "project-gate.skills", "%s", problem)
	}
	if len(b.r.Findings) == 0 {
		b.done("every role's skills resolve and match their pinned hashes (%d skills)", len(skills.Skills))
	}
	for _, branch := range []string{prod.Branches.Staging, prod.Branches.Main} {
		if !gitio.Exec.BranchExists(spec.RepoDir, branch) {
			b.finding(record.Blocking, "project-gate.branch", "branch %s does not exist", branch)
		}
	}
	if len(b.r.Findings) > 0 {
		return finish()
	}
	progress("project-gate: preparing sandbox and checking out base commit...")
	if err := s.initSandbox(spec.Adapter, spec.Image); err != nil {
		return res, err
	}

	dir, remove, err := s.checkout(spec.RepoDir, "project-gate", res.Commit)
	if err != nil {
		b.block("project-gate.checkout", "%v", err)
		return finish()
	}
	defer remove()
	res.Sandbox = s.adapter

	progress("project-gate: probing toolchain...")
	tc, problem, err := s.probe(dir, prod)
	if err != nil {
		return res, err
	}
	res.Toolchain = tc
	if problem != "" {
		b.block("project-gate.toolchain", "%s", problem)
		return finish()
	}
	b.did("Probed the toolchain on the host and in the %s cage", s.adapter)
	b.done("Toolchain: %s", tc)

	cmdStr := strings.Join(prod.Commands.Install, " ")
	progress("project-gate: installing dependencies (%s)...", cmdStr)
	install, err := s.installWithCache(dir, prod.Commands.Install, func() (ran, error) {
		return s.install(dir, prod.Commands.Install, 0)
	})
	if err != nil {
		return res, err
	}
	res.Commands = append(res.Commands, commandResult(install))
	if !reportInstall(b, install, "project-gate.install",
		fmt.Sprintf("Reused prepared dependencies for `%s` from cache", cmdStr),
		fmt.Sprintf("Ran `%s` %s, the only step with network", cmdStr, s.where()), true) {
		return finish()
	}
	if install.Cached {
		progress("project-gate: reused cached dependencies")
	} else {
		progress("project-gate: dependencies ready")
	}

	var green, otherNoop, unitNoopArgv []string
	for _, c := range prod.Commands.GateCommands() {
		progress("project-gate: running %s (%s)...", c.Name, strings.Join(c.Argv, " "))
		r, err := s.caged(c.Name, dir, c.Argv)
		if err != nil {
			return res, err
		}
		cr := commandResult(r)
		res.Commands = append(res.Commands, cr)
		checkStatus := "passed"
		checkDetail := ""
		switch {
		case !r.ok():
			checkStatus = "failed"
			checkDetail = r.failure()
			progress("project-gate: %s failed", c.Name)
			b.finding(record.Blocking, "project-gate."+c.Name, "%s is red on the base commit: %s", c.Name, r.failure())
		case cr.Coverage == record.CoverageNoopTrue:
			progress("project-gate: %s passed (%.1fs)", c.Name, r.Obs.DurationS)
			checkDetail = fmt.Sprintf("command is a no-op (%s)", strings.Join(c.Argv, " "))
			if c.Name == "unit" {
				unitNoopArgv = c.Argv
				b.finding(record.Note, "project-gate-noop-unit", "Project gate unit check is a no-op (%s): no unit tests ran on the base commit.", strings.Join(c.Argv, " "))
			} else {
				otherNoop = append(otherNoop, c.Name)
			}
		default:
			progress("project-gate: %s passed (%.1fs)", c.Name, r.Obs.DurationS)
			green = append(green, c.Name)
		}
		b.r.Checks = append(b.r.Checks, record.CheckResult{
			Name:     c.Name,
			Status:   checkStatus,
			Coverage: cr.Coverage,
			Detail:   checkDetail,
		})
	}
	b.did("Ran %s in the %s cage on %.12s", strings.Join(commandNames(prod.Commands.GateCommands()), ", "), s.adapter, res.Commit)
	if len(green) > 0 {
		b.done("Green on base: %s", strings.Join(green, ", "))
	}
	if len(unitNoopArgv) > 0 {
		b.notDone("Project gate unit check is a no-op (%s): no unit tests ran on the base commit.", strings.Join(unitNoopArgv, " "))
	}
	if len(otherNoop) > 0 {
		b.notDone("Project gate check(s) on base use no-op commands (not verified): %s.", strings.Join(otherNoop, ", "))
	}
	b.notDone("The deploy dry-run is its own step; the unit_files command only runs on a lane's changed tests")
	return finish()
}

func commandNames(cmds []product.Named) []string {
	names := make([]string, len(cmds))
	for i, c := range cmds {
		names[i] = c.Name
	}
	return names
}

func checkConfig(b *builder, repoDir, commit string) (product.Product, bool, error) {
	productData, err := gitio.Exec.FileAt(repoDir, commit, product.ProductPath)
	if err != nil {
		return product.Product{}, false, err
	}
	prefsData, err := gitio.Exec.FileAt(repoDir, commit, product.PreferencesPath)
	if err != nil {
		return product.Product{}, false, err
	}
	if productData == nil {
		b.finding(record.Blocking, "config.product-missing", "%s is missing at %.12s", product.ProductPath, commit)
		return product.Product{}, false, nil
	}
	cfg, problems := product.Parse(productData, prefsData)
	for i, p := range problems {
		b.finding(record.Blocking, fmt.Sprintf("config.check.%d", i+1), "%s", p)
	}
	if len(problems) > 0 {
		b.did("Checked the config files at %.12s: %d problems", commit, len(problems))
		return cfg.Product, false, nil
	}
	b.did("Checked the config files at %.12s", commit)
	return cfg.Product, true, nil
}
