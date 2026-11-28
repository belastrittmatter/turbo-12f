// Package wizard holds the integration tests of t12-wizard: one real boundary each, the
// go tool and real processes.
package wizard_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/wizard"
)

const module = "github.com/huyle-gradion/turbo-12f"

// TestTheWizardImportsOnlyTheStandardLibraryAndTheFactoryItself replaces the Python test that
// parsed the script's imports: `go list -deps` shows the standard library and this module's
// internal packages, nothing else. Today it shows no internal package either: the wizard
// stays small, and its starter profile is checked against internal/profile by the unit tier.
func TestTheWizardImportsOnlyTheStandardLibraryAndTheFactoryItself(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("go", "list", "-buildvcs=false", "-deps", "-f", "{{.ImportPath}} {{.Standard}}", "./cmd/t12-wizard")
	cmd.Dir = filepath.Join("..", "..", "..")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var std int
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, isStd, _ := strings.Cut(line, " ")
		switch {
		case isStd == "true":
			std++
		case strings.HasPrefix(path, module+"/internal/"):
		case path == module+"/cmd/t12-wizard":
		default:
			t.Errorf("the wizard depends on %s", path)
		}
	}
	if std == 0 {
		t.Fatal("go list showed no package: the check looks at nothing")
	}
}

func TestOSExecRunsARealProgramAndReportsItsExitStatusAndOutput(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir()) // pwd prints the real path; /var is a symlink on macOS
	if err != nil {
		t.Fatal(err)
	}
	run := func(c wizard.Cmd) wizard.Result {
		t.Helper()
		r, err := wizard.OSExec{}.Run(c)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := run(wizard.Cmd{Argv: []string{"sh", "-c", `printf 'out:%s' "$T12_X"; printf 'err' >&2; pwd; exit 3`}, Dir: dir, Env: map[string]string{"T12_X": "1"}})
	if r.Code != 3 || r.Stdout != "out:1"+dir+"\n" || r.Stderr != "err" {
		t.Fatalf("result = %+v", r)
	}
	if r := run(wizard.Cmd{Argv: []string{"true"}}); r.Code != 0 {
		t.Fatalf("true: %+v", r)
	}
	if _, err := (wizard.OSExec{}).Run(wizard.Cmd{Argv: []string{"t12-no-such-program"}}); err == nil {
		t.Fatal("a program that does not exist must be an error, not an exit status")
	}
}
