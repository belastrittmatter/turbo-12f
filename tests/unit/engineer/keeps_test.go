package engineer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func passingE2E(w *world) func(runner.Spec) (runner.Observation, error) {
	return func(spec runner.Spec) (runner.Observation, error) {
		if spec.Argv[0] != "e2e" {
			return w.exec(spec)
		}
		var specs []string
		_ = filepath.WalkDir(filepath.Join(spec.Dir, "e2e"), func(p string, d os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(p, ".feature") {
				id := strings.TrimSuffix(filepath.Base(p), ".feature")
				specs = append(specs, `{"title":"`+id+` scenario","ok":true,"tests":[]}`)
			}
			return nil
		})
		report := `{"suites":[{"file":"e2e","specs":[` + strings.Join(specs, ",") + `],"suites":[]}]}`
		if err := os.MkdirAll(filepath.Join(spec.Dir, "reports", "e2e"), 0o755); err != nil {
			return runner.Observation{}, err
		}
		return runner.Observation{Argv: spec.Argv, Sandbox: "none"}, os.WriteFile(filepath.Join(spec.Dir, "reports", "e2e", "results.json"), []byte(report), 0o644)
	}
}

func TestAScenarioThatKeepsExistingBehaviorMayPassOnBase(t *testing.T) {
	w := newWorld(t)
	in := w.input(session(w, map[string]string{
		"src/slug.ts":                        "export const slugify = (s: string) => s;\n",
		"src/slug.test.ts":                   slugTest,
		"e2e/features/fix/CB-SC-001.feature": "Feature: fix\n",
		"e2e/features/fix/CB-SC-002.feature": "Feature: keep\n",
	}, "src/slug.test.ts"), session(w, nil, "src/slug.test.ts"), session(w, nil, "src/slug.test.ts"))
	in.Exec = passingE2E(w)
	in.Commands.E2E = []string{"e2e"}
	in.Keeps = []string{"CB-SC-002"}
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range res.Findings {
		ids = append(ids, f.ID)
	}
	all := strings.Join(ids, " ")
	if !strings.Contains(all, "fails-on-base:e2e/features/fix/CB-SC-001.feature") || strings.Contains(all, "CB-SC-002") {
		t.Fatalf("findings %v: only the scenario that does not keep existing behavior is refused", ids)
	}
}

func TestATaskOfGuardsMayAddUnitTestsThatPassOnBase(t *testing.T) {
	kept := spec.Capability{Name: "keep", Requirements: []spec.Requirement{{ID: "CB-REQ-004", Keeps: true, Scenarios: []spec.Scenario{{ID: "CB-SC-004"}}}}}
	quality := spec.Capability{Name: spec.QualityCapability, Requirements: []spec.Requirement{{ID: "QUAL-REQ-001", Scenarios: []spec.Scenario{{ID: "QUAL-SC-001"}}}}}
	added := spec.Capability{Name: "tasks", Requirements: []spec.Requirement{{ID: "CB-REQ-006", Scenarios: []spec.Scenario{{ID: "CB-SC-006"}}}}}
	for name, c := range map[string]struct {
		caps    []spec.Capability
		refused bool
	}{
		"only kept":                  {[]spec.Capability{kept}, false},
		"only quality thresholds":    {[]spec.Capability{quality}, false},
		"kept and one new behavior":  {[]spec.Capability{kept, added}, true},
		"quality and a new behavior": {[]spec.Capability{quality, added}, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			files := map[string]string{"src/guard.test.ts": "export const kept = true;\n"}
			in := w.input(session(w, files, "src/guard.test.ts"), session(w, nil, "src/guard.test.ts"), session(w, nil, "src/guard.test.ts"))
			change := spec.Change{Capabilities: c.caps}
			in.Keeps, in.GuardsOnly = spec.GuardScenarios(change), spec.GuardsOnly(change)
			res, err := engineer.Run(in)
			if err != nil {
				t.Fatal(err)
			}
			if refused := res.Verdict != record.Pass; refused != c.refused {
				t.Fatalf("verdict %s, findings %+v: a test that passes on base is refused only when the task adds behavior", res.Verdict, res.Findings)
			}
		})
	}
}
