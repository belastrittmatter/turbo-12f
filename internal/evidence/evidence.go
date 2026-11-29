// Package evidence writes an artifact with its hash and verifies it later by re-reading it. Evidence lives in
// the database as files of the run's scope (blobs addressed by sha256); a missing file, a changed hash or a name
// that leaves the evidence folder fails closed.
package evidence

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const Provenance = "observed-helper-execution"

type Ref = map[string]any

// RefPath is the path a ref records for evidence called name of the run called scope: a label for people, not a
// place on disk. The file is found by scope and name.
func RefPath(scope, name string) string { return path.Join("evidence", scope, name) }

func cleanName(name string) (string, error) {
	clean := path.Clean(filepath.ToSlash(name))
	if name == "" || clean == "." || !filepath.IsLocal(clean) {
		return "", fmt.Errorf("evidence name %q leaves the evidence directory", name)
	}
	return clean, nil
}

// Write stores data as the named evidence file of the task. A name is a file name, or a path in
// a subdirectory (a lane's `unit/`); one that leaves the evidence directory is refused.
func Write(h record.Home, taskID, name string, data []byte) (Ref, error) {
	clean, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	sum, err := h.WriteFile(model.RunScope(taskID), clean, data)
	if err != nil {
		return nil, err
	}
	return Ref{
		"name":       name,
		"path":       RefPath(taskID, clean),
		"sha256":     sum,
		"bytes":      len(data),
		"provenance": Provenance,
	}, nil
}

// VerifyRef checks that the evidence the ref names is stored under the run called scope (the task id, or the
// archive name of a superseded run) with the hash the ref recorded.
func VerifyRef(h record.Home, scope string, ref Ref) error {
	if ref == nil || ref["provenance"] != Provenance {
		return fmt.Errorf("evidence ref missing provenance: %v", ref["name"])
	}
	name, _ := ref["name"].(string)
	clean, err := cleanName(name)
	if err != nil {
		return err
	}
	stored, err := h.FileSum(model.RunScope(scope), clean)
	if errors.Is(err, record.ErrNoFile) {
		return fmt.Errorf("evidence missing: %v (%s)", ref["name"], RefPath(scope, clean))
	}
	if err != nil {
		return err
	}
	if recorded, _ := ref["sha256"].(string); stored != recorded {
		return fmt.Errorf("evidence changed: %v (recorded %.12s, stored %.12s)", ref["name"], recorded, stored)
	}
	return nil
}

// Read returns the bytes of the evidence the ref names, after VerifyRef's checks and a re-hash of the bytes.
func Read(h record.Home, scope string, ref Ref) ([]byte, error) {
	if err := VerifyRef(h, scope, ref); err != nil {
		return nil, err
	}
	name, _ := ref["name"].(string)
	clean, _ := cleanName(name)
	data, err := h.ReadFile(model.RunScope(scope), clean)
	if errors.Is(err, record.ErrNoFile) {
		return nil, fmt.Errorf("evidence missing: %v (%s)", ref["name"], RefPath(scope, clean))
	}
	if err != nil {
		return nil, err
	}
	if db.BlobHash(data) != ref["sha256"] {
		return nil, fmt.Errorf("evidence changed: %v", ref["name"])
	}
	return data, nil
}

// WriteObservation stores what a command did (argv, exit, duration, output) as evidence.
// The ref carries the observation's numbers, so a later step can read them without the file.
func WriteObservation(h record.Home, taskID, name string, obs runner.Observation, deps []string) (Ref, error) {
	var text strings.Builder
	fmt.Fprintf(&text, "$ %s\nexit=%d timed_out=%s duration_s=%s sandbox=%s deps=%s",
		strings.Join(obs.Argv, " "), obs.ExitCode, pyBool(obs.TimedOut),
		pyFloat(obs.DurationS), obs.Sandbox, strings.Join(deps, ","))
	if len(obs.ToolchainDirs) > 0 {
		fmt.Fprintf(&text, " toolchain=%s", strings.Join(obs.ToolchainDirs, ","))
	}
	fmt.Fprintf(&text, "\n--- stdout ---\n%s--- stderr ---\n%s", obs.Stdout, obs.Stderr)
	ref, err := Write(h, taskID, name, []byte(text.String()))
	if err != nil {
		return nil, err
	}
	summary := map[string]any{
		"argv": obs.Argv, "exit_code": obs.ExitCode, "timed_out": obs.TimedOut,
		"duration_s": obs.DurationS, "sandbox": obs.Sandbox, "deps": append([]string{}, deps...),
	}
	if len(obs.ToolchainDirs) > 0 {
		summary["toolchain_dirs"] = obs.ToolchainDirs
	}
	ref["observation"] = summary
	return ref, nil
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// pyFloat prints a number as Python's str(float) does: a whole number keeps its ".0".
func pyFloat(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.ContainsAny(s, ".") {
		s += ".0"
	}
	return s
}
