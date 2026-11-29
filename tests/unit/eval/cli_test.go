package eval_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/eval"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
)

func runCLI(deps cli.Deps, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Main(args, &stdout, &stderr, deps)
	return code, stdout.String(), stderr.String()
}

// realDeps is the real machine on a test schema of its own.
func realDeps(t *testing.T) cli.Deps {
	t.Helper()
	d := cli.Real()
	d.DB = dbtest.New(t)
	return d
}

func TestCLIEvalRunOfflineAndFailures(t *testing.T) {
	t.Parallel()
	deps := realDeps(t)

	code, stdout, stderr := runCLI(deps, "eval", "run", "--offline", "--json")
	if code != 0 {
		t.Fatalf("eval run --offline exited %d: stderr=%s\nstdout=%s", code, stderr, stdout)
	}
	var sum eval.SuiteSummary
	if err := json.Unmarshal([]byte(stdout), &sum); err != nil {
		t.Fatalf("decode SuiteSummary: %v\nstdout=%s", err, stdout)
	}
	if sum.Total < 8 || sum.Failed != 0 || sum.Passed != sum.Total {
		t.Fatalf("summary = %+v, want all passed", sum)
	}

	code, stdout, stderr = runCLI(deps, "eval", "run", "--role", "code-review", "--offline")
	if code != 0 || !strings.Contains(stdout, "2/2 passed") {
		t.Fatalf("role filter exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, _, stderr = runCLI(deps, "eval", "run", "--case", "no-such-case", "--offline")
	if code == 0 || !strings.Contains(stderr, "no cases matched filter") {
		t.Fatalf("empty filter exit=%d stderr=%q, want non-zero ErrEmptySuite", code, stderr)
	}

	failDeps := deps
	failDeps.EvalSession = func(sp omprpc.Spec) omprpc.Outcome {
		ok, msg, _ := sp.OnCall(codereview.ToolName, map[string]any{
			"hypotheses": []any{"H1", "H2"},
			"prior":      []any{},
			"findings":   []any{},
			"verdict":    string(codereview.Approve),
		})
		if !ok {
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	code, stdout, _ = runCLI(failDeps, "eval", "run", "--case", "code-review-host-header-rss", "--json")
	if code != 1 {
		t.Fatalf("failing eval case exit=%d, want 1\nstdout=%s", code, stdout)
	}
}

func TestCLIEvalSeamsAndCapture(t *testing.T) {
	t.Parallel()
	ch := twoReqChange()
	h, req, _, _ := setupSeamHomeWithSpec(t, ch)
	deps := cli.Real()
	deps.DB = h.DB
	_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
		"id": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2"},
	}})
	_, _ = h.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
		"id": "t2", "criteria": []string{"REQ-2", "SCN-3"},
	}})

	code, stdout, stderr := runCLI(deps, "eval", "seams", "--home", h.Dir, "--request", req, "--json")
	if code != 0 {
		t.Fatalf("eval seams clean exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	var sr eval.SeamReport
	if err := json.Unmarshal([]byte(stdout), &sr); err != nil {
		t.Fatalf("decode SeamReport: %v", err)
	}
	if !sr.Passed || len(sr.Issues) != 0 {
		t.Fatalf("SeamReport = %+v, want passed", sr)
	}

	if _, err := h.WriteReport(record.RoleReport{
		Role: "code-review", Request: req, Lane: "t1", Step: "code-review", Verdict: record.Pass,
		Did: []string{"Checked /Users/alice/dev/repo cleanly (Bearer secretToken12345)"}, Next: "Merge",
		Started: time.Now(), Ended: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "captured")
	code, stdout, stderr = runCLI(deps, "eval", "capture",
		"--home", h.Dir, "--request", req, "--lane", "t1", "--role", "code-review",
		"--out", outDir, "--id", "cli-captured-cr")
	if code != 0 {
		t.Fatalf("eval capture exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "cli-captured-cr.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secretToken12345") || strings.Contains(string(raw), "/Users/alice") {
		t.Fatalf("captured fixture leaked secret/path:\n%s", raw)
	}

	_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
		"from": "code-review", "to": orchestrator.Engineer, "kind": "retry-token", "hash": "bad",
	}})
	code, stdout, _ = runCLI(deps, "eval", "seams", "--home", h.Dir, "--request", req, "--json")
	if code != 1 {
		t.Fatalf("eval seams broken exit=%d, want 1\nstdout=%s", code, stdout)
	}
	code, stdout, _ = runCLI(deps, "eval", "seams", "--home", h.Dir, "--request", "does-not-exist", "--json")
	if code != 1 || !strings.Contains(stdout, "request-not-found") {
		t.Fatalf("eval seams missing request exit=%d stdout=%s, want exit 1 request-not-found", code, stdout)
	}
}
