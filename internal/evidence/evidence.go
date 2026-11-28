// Package evidence writes an artifact with its hash and verifies it later by
// re-reading it. A missing file, a changed byte, a symlink or a path outside
// the state home fails closed.
package evidence

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const Provenance = "observed-helper-execution"

type Ref = map[string]any

func Dir(home, taskID string) string {
	return model.EvidenceDir(home, taskID)
}

// Write stores data as the named evidence file of the task. A name is a file name, or a path in
// a subdirectory (a lane's `unit/`); one that leaves the evidence directory is refused.
func Write(home, taskID, name string, data []byte) (Ref, error) {
	dir := Dir(home, taskID)
	path := filepath.Join(dir, name)
	if rel, err := filepath.Rel(dir, path); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("evidence name %q leaves the evidence directory", name)
	}
	if err := store.MkdirPrivate(dir); err != nil {
		return nil, err
	}
	if err := store.AtomicWrite(path, data, 0o600); err != nil {
		return nil, err
	}
	return Ref{
		"name":       name,
		"path":       path,
		"sha256":     store.SHA256(data),
		"bytes":      len(data),
		"provenance": Provenance,
	}, nil
}

func VerifyRef(home string, ref Ref) error {
	if ref == nil || ref["provenance"] != Provenance {
		return fmt.Errorf("evidence ref missing provenance: %v", ref["name"])
	}
	p, _ := ref["path"].(string)
	path, err := store.EnsureInside(p, home)
	if err != nil {
		return err
	}
	actual, err := store.SHA256File(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("evidence missing: %v (%s)", ref["name"], path)
	}
	if err != nil {
		return err
	}
	if recorded, _ := ref["sha256"].(string); actual != recorded {
		return fmt.Errorf("evidence changed: %v (recorded %.12s, on disk %.12s)", ref["name"], recorded, actual)
	}
	return nil
}

// WriteObservation stores what a command did (argv, exit, duration, output) as evidence.
// The ref carries the observation's numbers, so a later step can read them without the file.
func WriteObservation(home, taskID, name string, obs runner.Observation, deps []string) (Ref, error) {
	var text strings.Builder
	fmt.Fprintf(&text, "$ %s\nexit=%d timed_out=%s duration_s=%s sandbox=%s deps=%s",
		strings.Join(obs.Argv, " "), obs.ExitCode, pyBool(obs.TimedOut),
		pyFloat(obs.DurationS), obs.Sandbox, strings.Join(deps, ","))
	if len(obs.ToolchainDirs) > 0 {
		fmt.Fprintf(&text, " toolchain=%s", strings.Join(obs.ToolchainDirs, ","))
	}
	fmt.Fprintf(&text, "\n--- stdout ---\n%s--- stderr ---\n%s", obs.Stdout, obs.Stderr)
	ref, err := Write(home, taskID, name, []byte(text.String()))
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
