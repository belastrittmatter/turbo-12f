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

func RefPath(scope, name string) string { return path.Join("evidence", scope, name) }

func cleanName(name string) (string, error) {
	clean := path.Clean(filepath.ToSlash(name))
	if name == "" || clean == "." || !filepath.IsLocal(clean) {
		return "", fmt.Errorf("evidence name %q leaves the evidence directory", name)
	}
	return clean, nil
}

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

func pyFloat(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.ContainsAny(s, ".") {
		s += ".0"
	}
	return s
}
