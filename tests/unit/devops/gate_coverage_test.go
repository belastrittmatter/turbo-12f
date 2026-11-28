package devops_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func needLandlockPython(t *testing.T) {
	t.Helper()
	if !sandbox.LandlockAvailable() && testing.Short() {
		t.Skip("requires Landlock in -short mode")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not on PATH")
	}
}

func gateRepo(t *testing.T, cmds product.Commands) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
	} {
		if _, err := gitio.Run(dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	prod := product.Product{
		Schema:   product.SchemaVersion,
		Name:     "app",
		Type:     "web-app",
		Stack:    "Python",
		Branches: product.Branches{Main: "main", Staging: "staging"},
		Delivery: product.Delivery{Target: product.DeliveryTargets[0]},
		Commands: cmds,
		Globs:    product.Globs{Source: []string{"**/*.py"}, Test: []string{"**/test_*.py"}},
	}
	if err := os.WriteFile(filepath.Join(dir, "app.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := product.Write(dir, prod, product.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "init"},
		{"branch", "staging"},
	} {
		if _, err := gitio.Run(dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

func TestProjectGateTracksCheckCoverageAndFlagsNoopUnit(t *testing.T) {
	needLandlockPython(t)
	home, req := newHome(t)
	dir := gateRepo(t, product.Commands{
		Install:      []string{"python3", "-c", "pass"},
		Build:        []string{"python3", "-c", "pass"},
		Lint:         []string{"sh", "-c", ":"},
		Typecheck:    []string{"python3", "-c", "pass"},
		Unit:         []string{"true"},
		UnitFiles:    []string{"python3", "-c", "pass", product.FilesPlaceholder},
		DeployDryRun: []string{"python3", "-c", "pass"},
	})

	gate, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if gate.Verdict != record.Pass {
		t.Fatalf("expected non-blocking pass verdict, got %s", gate.Verdict)
	}

	gotCov := map[string]record.CheckCoverage{}
	for _, c := range gate.Commands {
		gotCov[c.Name] = c.Coverage
	}
	wantCov := map[string]record.CheckCoverage{
		"install":   record.CoverageRan,
		"build":     record.CoverageRan,
		"lint":      record.CoverageNoopTrue,
		"typecheck": record.CoverageRan,
		"unit":      record.CoverageNoopTrue,
	}
	for k, want := range wantCov {
		if gotCov[k] != want {
			t.Errorf("command %s coverage = %q, want %q", k, gotCov[k], want)
		}
	}

	rep := lastReport(t, home, req, "project-gate")
	if len(rep.Checks) != 4 {
		t.Fatalf("expected 4 gate checks in report, got %+v", rep.Checks)
	}
	if !slices.Contains(rep.Done, "Green on base: build, typecheck") {
		t.Fatalf("expected only real ran checks in Done, got %v", rep.Done)
	}
	for _, bad := range []string{"lint", "unit"} {
		for _, d := range rep.Done {
			if strings.Contains(d, bad) {
				t.Errorf("noop check %q must not appear in Done: %v", bad, rep.Done)
			}
		}
	}
	notDoneJoined := strings.Join(rep.NotDone, "\n")
	if !strings.Contains(notDoneJoined, "Project gate unit check is a no-op") || !strings.Contains(notDoneJoined, "lint") {
		t.Fatalf("expected noop warnings for unit and lint in NotDone, got %v", rep.NotDone)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].Severity != record.Note || rep.Findings[0].Rule != "project-gate-noop-unit" {
		t.Fatalf("expected single Note finding project-gate-noop-unit, got %+v", rep.Findings)
	}

	events, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	var evCov map[string]any
	for _, ev := range events {
		if ev.Type == record.EvRoleReport && ev.Step == "project-gate" {
			evCov, _ = ev.Detail["check_coverage"].(map[string]any)
		}
	}
	if evCov["unit"] != string(record.CoverageNoopTrue) || evCov["lint"] != string(record.CoverageNoopTrue) || evCov["build"] != string(record.CoverageRan) {
		t.Fatalf("unexpected project-gate event check_coverage: %+v", evCov)
	}
	verifyRecord(t, home, req)
}

func TestProjectGateWithAllRealChecksHasZeroFindingsAndFullGreen(t *testing.T) {
	needLandlockPython(t)
	home, req := newHome(t)
	dir := gateRepo(t, product.Commands{
		Install:      []string{"python3", "-c", "pass"},
		Build:        []string{"python3", "-c", "pass"},
		Lint:         []string{"python3", "-c", "pass"},
		Typecheck:    []string{"python3", "-c", "pass"},
		Unit:         []string{"python3", "-c", "pass"},
		UnitFiles:    []string{"python3", "-c", "pass", product.FilesPlaceholder},
		DeployDryRun: []string{"python3", "-c", "pass"},
	})

	gate, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if gate.Verdict != record.Pass {
		t.Fatalf("verdict = %s, want pass", gate.Verdict)
	}
	rep := lastReport(t, home, req, "project-gate")
	if len(rep.Findings) != 0 {
		t.Fatalf("expected zero findings, got %+v", rep.Findings)
	}
	if !slices.Contains(rep.Done, "Green on base: build, lint, typecheck, unit") {
		t.Fatalf("expected full Green on base, got %v", rep.Done)
	}
	for _, c := range rep.Checks {
		if c.Coverage != record.CoverageRan {
			t.Errorf("check %s coverage = %q, want ran", c.Name, c.Coverage)
		}
	}
}
