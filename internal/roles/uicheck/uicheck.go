package uicheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Input struct {
	Home           record.Home
	Request, Lane  string
	Worktree, Base string
	Shots          []qc.Shot
	Predicted      []string
	Support        map[string]string
	E2E            []string
	Image          string
	Adapter        string
	Exec           func(runner.Spec) (runner.Observation, error)
}

type Result struct {
	Verdict  record.Verdict
	Findings []record.Finding
	Report   record.Ref
}

func Run(in Input) (Result, error) {
	started := time.Now()
	rep := record.RoleReport{Role: "ui-check", Request: in.Request, Lane: in.Lane, Step: "ui-check", Started: started,
		NotDone: []string{"A diff image and region compare (odiff, looks-same); masks with the ui-mask approval; before and after pairs at sign-off (D37)."},
		Next:    "Code review"}
	if len(in.Shots) == 0 {
		rep.Verdict, rep.Ended = record.Pass, time.Now()
		rep.Did = []string{"Nothing to compare: QC E2E took no shot (no scenario of this lane names a screen)."}
		ref, err := in.Home.WriteReport(rep)
		return Result{Verdict: record.Pass, Report: ref}, err
	}
	base, cached, err := baseline(in)
	if err != nil {
		rep.Verdict, rep.Ended = record.Blocked, time.Now()
		rep.Did = []string{"Tried to render the baseline of " + short(in.Base) + "."}
		rep.NotDone = append(rep.NotDone, "The baseline render: "+err.Error())
		rep.Next = "Fix the render (a missing baseline is never 'no difference'), then run again."
		f := record.Finding{ID: "ui-baseline", Severity: record.Blocking, Rule: "ui-baseline", Message: "the baseline render failed: " + err.Error()}
		rep.Findings = []record.Finding{f}
		ref, werr := in.Home.WriteReport(rep)
		if werr != nil {
			return Result{}, werr
		}
		return Result{Verdict: record.Blocked, Findings: rep.Findings, Report: ref}, nil
	}
	how := "Rendered"
	if cached {
		how = "Reused"
	}
	rep.Did = append(rep.Did, fmt.Sprintf("%s the baseline of %s: %d shots.", how, short(in.Base), len(base.Shots)))

	var findings []record.Finding
	counts := map[string]int{}
	var diffSum float64
	diffN := 0
	for _, s := range in.Shots {
		b, ok := base.byKey(s.Shot)
		unchanged := ok && b.SHA256 == s.SHA256
		findings = append(findings, layoutFindings(s, unchanged, counts)...)
		findings = append(findings, axeFindings(s)...)
		switch {
		case !ok:
			counts["new"]++
			findings = append(findings, record.Finding{ID: id("ui-new", s.File), Severity: record.Note, Rule: "ui-new", Path: s.Ref.Path,
				Message: fmt.Sprintf("new screen shot: %s at %s after %q (%s)", s.Screen, s.Viewport, s.Step, s.Scenario)})
		case b.SHA256 == s.SHA256:
			counts["same"]++
			if !slices.Contains(in.Predicted, s.Screen) {
				diffN++
			}
		default:
			before, err := in.Home.Evidence(in.Request, in.Lane, "ui-check", "before-"+filepath.Base(s.File), b.data)
			if err != nil {
				return Result{}, err
			}
			if slices.Contains(in.Predicted, s.Screen) {
				counts["predicted"]++
				findings = append(findings, record.Finding{ID: id("ui-predicted", s.File), Severity: record.Note, Rule: "ui-predicted", Path: s.Ref.Path,
					Message: fmt.Sprintf("%s at %s changed, as the plan predicted: before %s, after %s", s.Screen, s.Viewport, before.Path, s.Ref.Path)})
				continue
			}
			counts["unpredicted"]++
			if shot, err := in.Home.ReadBlob(in.Request, s.Ref); err == nil {
				if ratio, err := metrics.PixelDiffRatio(b.data, shot); err == nil {
					diffSum += ratio
					diffN++
				}
			}
			findings = append(findings, record.Finding{ID: id("ui-unpredicted", s.File), Severity: record.Blocking, Rule: "ui-unpredicted", Path: s.Ref.Path, Screen: s.Screen,
				Message: fmt.Sprintf("%s at %s after %q (%s) looks different from staging, and the plan did not predict it: before %s, after %s. "+
					"Either the change is wanted (the plan names the screen) or it is a side effect to undo.", s.Screen, s.Viewport, s.Step, s.Scenario, before.Path, s.Ref.Path)})
		}
	}
	rep.Did = append(rep.Did, fmt.Sprintf("Compared %d candidate shots byte for byte: %d unchanged, %d changed as predicted, %d changed unpredicted, %d new; %d with no stylesheet, %d wider than the screen.",
		len(in.Shots), counts["same"], counts["predicted"], counts["unpredicted"], counts["new"], counts["unstyled"], counts["overflow"]))
	recordStats(in, counts, diffSum, diffN)
	res := Result{Verdict: record.Pass, Findings: findings}
	switch {
	case counts["unpredicted"] > 0 || counts["unstyled"] > 0:
		res.Verdict = record.Fail
		rep.Next = "The Analyzer decides: predict the screen in the plan, or have the Engineer undo the side effect or style the screen."
	default:
		rep.Done = append(rep.Done, "No unpredicted screen difference and no unstyled screen")
	}
	rep.Verdict, rep.Findings, rep.Ended = res.Verdict, findings, time.Now()
	res.Report, err = in.Home.WriteReport(rep)
	return res, err
}

func layoutFindings(s qc.Shot, unchanged bool, counts map[string]int) []record.Finding {
	var out []record.Finding
	where := fmt.Sprintf("%s at %s after %q (%s)", s.Screen, s.Viewport, s.Step, s.Scenario)
	if s.Unstyled {
		severity := record.Blocking
		if unchanged {
			severity = record.ShouldFix
		} else {
			counts["unstyled"]++
		}
		out = append(out, record.Finding{ID: id("ui-unstyled", s.File), Severity: severity, Rule: "ui-unstyled", Path: s.Ref.Path,
			Message: where + " has no stylesheet: it renders as bare HTML. Render it through the shared layout so it gets the project's styles."})
	}
	if s.Overflow {
		counts["overflow"]++
		out = append(out, record.Finding{ID: id("ui-overflow", s.File), Severity: record.ShouldFix, Rule: "ui-overflow", Path: s.Ref.Path,
			Message: where + " is wider than the screen, so a person has to scroll sideways."})
	}
	return out
}

func id(prefix, file string) string { return prefix + "-" + store.SHA256([]byte(file))[:8] }

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

type baseShot struct {
	e2e.Shot
	data []byte
}

type baselineSet struct {
	Shots []baseShot
}

func key(s e2e.Shot) string {
	return filepath.Base(s.File)
}

func (b baselineSet) byKey(s e2e.Shot) (baseShot, bool) {
	for _, x := range b.Shots {
		if key(x.Shot) == key(s) {
			return x, true
		}
	}
	return baseShot{}, false
}

func BaselineDir(home string, baseTree string, env ...string) string {
	return filepath.Join(home, "ui-baselines", store.SHA256([]byte(baseTree + "\n" + strings.Join(env, "\n")))[:24])
}

func baseline(in Input) (baselineSet, bool, error) {
	tree, err := gitio.Run(in.Worktree, "rev-parse", in.Base+"^{tree}")
	if err != nil {
		return baselineSet{}, false, err
	}
	lock, err := os.ReadFile(filepath.Join(in.Worktree, "package-lock.json"))
	if err != nil && !os.IsNotExist(err) {
		return baselineSet{}, false, err
	}
	dir := BaselineDir(in.Home.Dir, tree, in.Image, in.Support[e2e.CapturePath], strings.Join(in.E2E, " "), store.SHA256(lock))
	if set, err := loadBaseline(dir); err == nil {
		return set, true, nil
	}
	var set baselineSet
	cached := false
	err = in.Home.LockWait("ui-baseline-"+filepath.Base(dir), func() error {
		var err error
		if set, err = loadBaseline(dir); err == nil {
			cached = true
			return nil
		}
		if err := render(in, dir); err != nil {
			return err
		}
		set, err = loadBaseline(dir)
		return err
	})
	return set, cached, err
}

func loadBaseline(dir string) (baselineSet, error) {
	index, err := os.ReadFile(filepath.Join(dir, "shots.jsonl"))
	if err != nil {
		return baselineSet{}, err
	}
	var set baselineSet
	sc := bufio.NewScanner(bytes.NewReader(index))
	for sc.Scan() {
		var s e2e.Shot
		if json.Unmarshal(sc.Bytes(), &s) != nil || s.File == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.Base(s.File)))
		if err != nil || store.SHA256(data) != s.SHA256 {
			return baselineSet{}, fmt.Errorf("baseline %s: %s is missing or changed", dir, s.File)
		}
		set.Shots = append(set.Shots, baseShot{Shot: s, data: data})
	}
	return set, nil
}

func render(in Input, dir string) error {
	scratch, err := sandbox.MountScratch(in.Home.Dir, "ui-base-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	checkout := filepath.Join(scratch, "base")
	remove, err := gitio.Exec.DetachedCheckout(in.Worktree, checkout, in.Base)
	if err != nil {
		return err
	}
	defer remove()
	for rel, text := range in.Support {
		p := filepath.Join(checkout, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
	}
	var readOnly []string
	if resolvedModules, err := filepath.EvalSymlinks(filepath.Join(in.Worktree, "node_modules")); err == nil {
		if err := sandbox.LinkNodeModules(resolvedModules, filepath.Join(checkout, "node_modules")); err != nil {
			return err
		}
		readOnly = []string{resolvedModules}
	} else if !os.IsNotExist(err) {
		return err
	}
	taskID := "ui-base-" + in.Request + "-" + in.Lane
	env, err := sandbox.VerificationEnv(in.Home.Dir, taskID)
	if err != nil {
		return err
	}
	defer sandbox.RemoveTempDir(in.Home.Dir, taskID)
	exec := in.Exec
	if exec == nil {
		exec = runner.Run
	}
	obs, err := exec(runner.Spec{Argv: in.E2E, Dir: checkout, Env: env, Timeout: 15 * time.Minute,
		Sandbox: &runner.Sandbox{Worktree: checkout, VerifyHome: env["HOME"], TempDir: env["TMPDIR"], Adapter: in.Adapter, Image: in.Image,
			ReadOnly: readOnly}})
	if err != nil {
		return err
	}
	shots := filepath.Join(checkout, filepath.FromSlash(e2e.ShotsDir))
	index, err := os.ReadFile(filepath.Join(shots, "shots.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			index = nil
		} else {
			return err
		}
	}
	if len(index) == 0 && obs.ExitCode != 0 {
		return fmt.Errorf("the E2E run on the base failed with no shot (exit %d): %s", obs.ExitCode, tail(obs.Stdout+obs.Stderr, 600))
	}
	tmp := dir + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := store.MkdirPrivate(tmp); err != nil {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(index))
	var kept bytes.Buffer
	for sc.Scan() {
		var s e2e.Shot
		if json.Unmarshal(sc.Bytes(), &s) != nil || s.File == "" || !s.Stable {
			continue
		}
		data, err := os.ReadFile(filepath.Join(shots, filepath.Base(s.File)))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, filepath.Base(s.File)), data, 0o600); err != nil {
			return err
		}
		kept.Write(sc.Bytes())
		kept.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(tmp, "shots.jsonl"), kept.Bytes(), 0o600); err != nil {
		return err
	}
	_ = os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
