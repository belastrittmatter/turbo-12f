package rolecontext_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestConfirmPrintsExplicitWarningWhenProjectGateUsesNoopUnit(t *testing.T) {
	if !sandbox.LandlockAvailable() && testing.Short() {
		t.Skip("requires Landlock in -short mode")
	}
	if os.Getenv("T12_TOOLCHAIN_DIRS") == "" && sandbox.LandlockAvailable() {
		if _, err := exec.LookPath("node"); err != nil {
			t.Skip("node not on host; skipping Landlock ProjectGate test")
		}
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not on PATH")
	}
	repo := filepath.Join(t.TempDir(), "py-app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "app.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prod := project.Project{
		Schema:   project.SchemaVersion,
		Name:     "py-app",
		Type:     "web-app",
		Stack:    "Python",
		Branches: project.Branches{Main: "main", Staging: "staging"},
		Delivery: project.Delivery{Target: project.DeliveryTargets[0]},
		Commands: project.Commands{
			Install:      []string{"python3", "-c", "pass"},
			Build:        []string{"python3", "-c", "pass"},
			Lint:         []string{"sh", "-c", ":"},
			Typecheck:    []string{"python3", "-c", "pass"},
			Unit:         []string{"true"},
			UnitFiles:    []string{"python3", "-c", "pass", project.FilesPlaceholder},
			DeployDryRun: []string{"python3", "-c", "pass"},
		},
		Globs: project.Globs{Source: []string{"**/*.py"}, Test: []string{"**/test_*.py"}},
	}
	if err := project.Write(repo, prod, project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	for _, gargs := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "init"},
	} {
		if _, err := gitio.Run(repo, gargs...); err != nil {
			t.Fatalf("git %v: %v", gargs, err)
		}
	}
	if _, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "py-app", Repository: "acme/py-app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}

	turnPayload := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal":         map[string]any{"text": "Add CLI greeting", "quote": "Add CLI greeting"},
			"users":        map[string]any{"text": "Operators", "quote": "Operators"},
			"pages":        map[string]any{"text": "Keep CLI flags", "quote": "Keep CLI flags"},
			"core_journey": map[string]any{"text": "Run hello command", "quote": "Run hello command"},
			"look":         map[string]any{"text": "Plain text output", "quote": "Plain text output"},
			"out_of_scope": map[string]any{"text": "No web server", "quote": "No web server"},
		}
		m["questions"] = []any{}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "cli-greeting"
		ch["title"] = "CLI greeting"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
		reqs[0].(map[string]any)["keeps"] = true
	})

	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{turnPayload}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	res, err := rolecontext.Start(h, "r-confirm-cov-1", "Add CLI greeting for Operators. Keep CLI flags, run hello command, plain text output, no web server.", opts)
	if err != nil || !res.Ready {
		t.Fatalf("Start: err=%v res=%+v", err, res)
	}

	var stdout, stderr bytes.Buffer
	deps := cli.Real()
	deps.DB = h.DB
	code := cli.Main([]string{"confirm", "--home", h.Dir, "--request", "r-confirm-cov-1", "--acceptor", "Alice"}, &stdout, &stderr, deps)
	if code != 0 {
		t.Fatalf("confirm failed code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "warning: project gate unit check is a no-op") {
		t.Fatalf("expected explicit noop unit warning on stderr, got %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "lint") || !strings.Contains(stderr.String(), "unit") {
		t.Fatalf("expected noop steps listed in stderr warning, got %q", stderr.String())
	}
}
