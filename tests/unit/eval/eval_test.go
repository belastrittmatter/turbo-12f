package eval_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/eval"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestEmbeddedFixturesCoverAllRolesAndPassOffline(t *testing.T) {
	t.Parallel()
	cases, err := eval.EmbeddedFixtures()
	if err != nil {
		t.Fatalf("EmbeddedFixtures: %v", err)
	}
	if len(cases) < 8 {
		t.Fatalf("got %d embedded fixtures, want >= 8", len(cases))
	}
	seenRoles := map[eval.Role]bool{}
	for _, c := range cases {
		seenRoles[c.Role] = true
	}
	for _, role := range eval.AllRoles {
		if !seenRoles[role] {
			t.Errorf("embedded fixtures missing role %q", role)
		}
	}

	summary, err := eval.RunSuite(cases, eval.RunConfig{
		DB:      dbtest.New(t),
		Session: eval.OfflineSession(cases),
	})
	if err != nil {
		t.Fatalf("RunSuite: %v", err)
	}
	if summary.Total != len(cases) || summary.Passed != len(cases) || summary.Failed != 0 {
		for _, r := range summary.Results {
			if !r.Passed {
				t.Logf("FAILED %s (%s): failures=%v outcome=%+v traj=%+v", r.CaseID, r.Role, r.Failures, r.Outcome, r.Trajectory)
			}
		}
		t.Fatalf("summary = %+v, want all %d passed", summary, len(cases))
	}
	if summary.MeanRecall != 1.0 || summary.MeanPrecision != 1.0 || summary.FirstAttemptRate != 1.0 {
		t.Fatalf("metrics = (recall=%.2f precision=%.2f first=%.2f), want 1/1/1",
			summary.MeanRecall, summary.MeanPrecision, summary.FirstAttemptRate)
	}
}

func TestFilterCasesFailsFastOnEmptyMatch(t *testing.T) {
	t.Parallel()
	cases, err := eval.EmbeddedFixtures()
	if err != nil {
		t.Fatalf("EmbeddedFixtures: %v", err)
	}
	if _, err := eval.FilterCases(cases, nil, []string{"does-not-exist"}); !errors.Is(err, eval.ErrEmptySuite) {
		t.Fatalf("err = %v, want ErrEmptySuite", err)
	}
	if _, err := eval.FilterCases(cases, []eval.Role{eval.Role("unknown-role")}, nil); err == nil {
		t.Fatal("expected error for unknown role")
	}
	filtered, err := eval.FilterCases(cases, []eval.Role{eval.RoleCodeReview}, nil)
	if err != nil {
		t.Fatalf("FilterCases: %v", err)
	}
	if len(filtered) != 2 {
		t.Fatalf("got %d code-review cases, want 2", len(filtered))
	}
	byID, err := eval.FilterCases(cases, nil, []string{"strategist-repeat-finding"})
	if err != nil {
		t.Fatalf("FilterCases by id: %v", err)
	}
	if len(byID) != 1 || byID[0].Role != eval.RoleStrategist {
		t.Fatalf("got %+v, want single strategist case", byID)
	}
}

func TestAttemptOneToolRejectionFailsGrading(t *testing.T) {
	t.Parallel()
	cases, err := eval.EmbeddedFixtures()
	if err != nil {
		t.Fatalf("EmbeddedFixtures: %v", err)
	}
	filtered, err := eval.FilterCases(cases, nil, []string{"code-review-clean-posts"})
	if err != nil {
		t.Fatalf("FilterCases: %v", err)
	}

	var calls atomic.Int32
	tr := eval.RunCase(filtered[0], eval.RunConfig{
		DB: dbtest.New(t),
		Session: func(sp omprpc.Spec) omprpc.Outcome {
			if calls.Add(1) == 1 {
				ok, _, _ := sp.OnCall(codereview.ToolName, map[string]any{
					"hypotheses": []any{"only-one-hypothesis"},
					"prior":      []any{},
					"findings":   []any{},
					"verdict":    string(codereview.Approve),
				})
				if ok {
					t.Error("expected attempt 1 schema check to reject")
				}
			}
			ok, msg, _ := sp.OnCall(codereview.ToolName, map[string]any{
				"hypotheses": []any{"Diff edits planned files cleanly", "Tests cover ordered output"},
				"prior":      []any{},
				"findings":   []any{},
				"verdict":    string(codereview.Approve),
			})
			if !ok {
				return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
			}
			return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2}
		},
	})
	if tr.Passed {
		t.Fatalf("expected failure on attempt-1 rejection, got pass: %+v", tr)
	}
	if tr.Trajectory.Rejections != 1 || tr.Trajectory.FirstAttemptValid || tr.Trajectory.Attempts != 2 {
		t.Fatalf("trajectory = %+v, want attempts=2 rejections=1 first_attempt=false", tr.Trajectory)
	}
	if !strings.Contains(strings.Join(tr.Failures, "\n"), "attempt-1 finish-tool compliance failed") {
		t.Fatalf("failures = %v, want attempt-1 compliance message", tr.Failures)
	}
}

func TestMissingMustCatchAndFalsePositiveMustNotCatch(t *testing.T) {
	t.Parallel()
	cases, err := eval.EmbeddedFixtures()
	if err != nil {
		t.Fatalf("EmbeddedFixtures: %v", err)
	}

	crCase, err := eval.FilterCases(cases, nil, []string{"code-review-host-header-rss"})
	if err != nil {
		t.Fatalf("FilterCases: %v", err)
	}
	crRes := eval.RunCase(crCase[0], eval.RunConfig{
		DB: dbtest.New(t),
		Session: func(sp omprpc.Spec) omprpc.Outcome {
			ok, msg, _ := sp.OnCall(codereview.ToolName, map[string]any{
				"hypotheses": []any{"RSS links match origin requirement", "Feed returns valid XML"},
				"prior":      []any{},
				"findings":   []any{},
				"verdict":    string(codereview.Approve),
			})
			if !ok {
				return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
			}
			return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
		},
	})
	if crRes.Passed || crRes.Recall != 0 {
		t.Fatalf("crRes = %+v, want fail with recall 0", crRes)
	}
	joined := strings.Join(crRes.Failures, "\n")
	if !strings.Contains(joined, "verdict mismatch") || !strings.Contains(joined, "missing must_catch") {
		t.Fatalf("failures = %v, want verdict mismatch and missing must_catch details", crRes.Failures)
	}

	rtCase, err := eval.FilterCases(cases, nil, []string{"red-team-author-name-fp"})
	if err != nil {
		t.Fatalf("FilterCases: %v", err)
	}
	rtRes := eval.RunCase(rtCase[0], eval.RunConfig{
		DB: dbtest.New(t),
		Session: func(sp omprpc.Spec) omprpc.Outcome {
			ok, msg, _ := sp.OnCall(redteam.AttackerTool, map[string]any{
				"findings": []any{map[string]any{
					"title":  "missing author name length limit",
					"risk":   "input",
					"rule":   "BLOG-REQ-COMMENTS",
					"recipe": `curl -s "$APP/comments"`,
					"expect": "AUTHOR_LEN_FP",
					"impact": "Allows arbitrary author length",
				}},
				"checked": []any{"POST /comments"},
			})
			if !ok {
				return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
			}
			return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
		},
		Exec: func(s runner.Spec) (runner.Observation, error) {
			if len(s.Argv) >= 3 && strings.Contains(s.Argv[2], "t12-recipe-0") {
				return runner.Observation{Stdout: "=== t12-recipe-0\nAUTHOR_LEN_FP\n=== t12-recipe-end-0\n"}, nil
			}
			return runner.Observation{}, nil
		},
	})
	if rtRes.Passed || rtRes.Precision != 0 {
		t.Fatalf("rtRes = %+v, want fail with precision 0 on false positive", rtRes)
	}
	if !strings.Contains(strings.Join(rtRes.Failures, "\n"), "false positive matched must_not_catch") {
		t.Fatalf("failures = %v, want false positive must_not_catch detail", rtRes.Failures)
	}
}

func TestPerRoleCustomSessionsAndHarnesses(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	cases := []eval.EvalCase{
		{
			ID:    "custom-spec-judge-string",
			Title: "Spec judge accepts raw spec text",
			Role:  eval.RoleSpecJudge,
			Spec:  "GET /health returns HTTP 200 JSON {ok:true}.",
			Expectation: eval.Expectation{
				ExpectedVerdict: string(record.Pass),
			},
		},
		{
			ID:    "custom-deslop",
			Title: "Deslop spots doc narration",
			Role:  eval.RoleDeslop,
			BaseFiles: map[string]string{
				"src/a.ts": "export const x = 1;\n",
			},
			Files: map[string]string{
				"src/b.ts": "// Step 1: define constant\nexport const y = 2;\n",
			},
			Expectation: eval.Expectation{
				ExpectedVerdict: string(record.Pass),
				MustCatch: []eval.FindingMatcher{
					{Rule: "DS-agent-doc-narration", Path: "src/b.ts"},
				},
			},
		},
		{
			ID:        "custom-strategist-engineer",
			Title:     "Strategist routes syntax bug to engineer",
			Role:      eval.RoleStrategist,
			TaskTitle: "Render tag page",
			Step:      "code-review",
			Findings: []record.Finding{
				{ID: "cr-1", Rule: "spec", Severity: record.Blocking, Path: "src/tags.ts", Message: "Missing escape on tag title"},
			},
			Expectation: eval.Expectation{
				ExpectedVerdict: string(record.Pass),
				ExpectedRoute:   strategist.ToEngineer,
				MustCatch: []eval.FindingMatcher{
					{Rule: strategist.ToEngineer, Message: "Escape"},
				},
			},
		},
	}

	for _, harness := range []string{"omp", "agy", "claude"} {
		seenHarness := false
		summary, err := eval.RunSuite(cases, eval.RunConfig{
			DB:       dbtest.New(t),
			Harness:  harness,
			Model:    "test-model",
			Thinking: "low",
			Session: func(sp omprpc.Spec) omprpc.Outcome {
				seenHarness = true
				switch {
				case strings.Contains(sp.Prompt, rolecontext.JudgeToolName):
					ok, msg, _ := sp.OnCall(rolecontext.JudgeToolName, map[string]any{
						"requirements": []any{map[string]any{"id": "EVAL-REQ-001", "verdict": "pass"}},
						"set":          map[string]any{"verdict": "pass"},
					})
					if !ok {
						return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
					}
				case strings.Contains(sp.Prompt, "script_hits"):
					ok, msg, _ := sp.OnCall(deslop.AgentTool, map[string]any{
						"findings": []any{map[string]any{
							"pattern": "doc-narration",
							"path":    "src/b.ts",
							"lines":   []any{1, 2},
							"what":    "Step comment narrates constant definition",
							"why":     "Unnecessary narration comment in src/b.ts",
							"fix":     "Remove the comment",
						}},
						"literals": []any{},
					})
					if !ok {
						return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
					}
				case strings.Contains(sp.Prompt, `"rules"`):
					ok, msg, _ := sp.OnCall(strategist.AgentTool, map[string]any{
						"route":    strategist.ToEngineer,
						"guidance": "Escape tag title in src/tags.ts before returning HTML",
						"reason":   "Targeted fix in one file",
					})
					if !ok {
						return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
					}
				default:
					return omprpc.Outcome{Status: omprpc.StatusNoCall, Detail: "unexpected prompt"}
				}
				return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
			},
		})
		if err != nil {
			t.Fatalf("harness %s RunSuite: %v", harness, err)
		}
		if !seenHarness || summary.Failed != 0 {
			t.Fatalf("harness %s failed: seen=%t summary=%+v", harness, seenHarness, summary)
		}
	}
}

func TestLoadFixturesDirValidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := eval.LoadFixturesDir(dir); err == nil {
		t.Fatal("expected error for empty dir")
	}

	raw, _ := json.Marshal(eval.EvalCase{
		ID:   "dup",
		Role: eval.RoleDeslop,
	})
	if err := os.WriteFile(filepath.Join(dir, "a.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := eval.LoadFixturesDir(dir); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("err = %v, want duplicate fixture id error", err)
	}
	if err := os.Remove(filepath.Join(dir, "b.json")); err != nil {
		t.Fatal(err)
	}
	loaded, err := eval.LoadFixturesDir(dir)
	if err != nil || len(loaded) != 1 || !slices.Equal([]string{loaded[0].ID}, []string{"dup"}) {
		t.Fatalf("loaded = %+v, err = %v", loaded, err)
	}
}
