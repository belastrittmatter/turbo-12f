package rolecontext_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestJudgeChangeRefusesInvalidToolCalls(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	if _, err := h.Create("r-judge-invalid", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	change := spec.Change{
		ID:    "bakery-posts",
		Title: "Bakery posts",
		Why:   "Customers read bakery news",
		Capabilities: []spec.Capability{{
			Name:  "posts",
			Story: "As a customer, I want to read posts, so that I see updates.",
			Requirements: []spec.Requirement{{
				ID:       "BLOG-REQ-001",
				Title:    "List posts",
				Text:     "The blog SHALL list the newest posts.",
				Priority: spec.Must,
				Source:   spec.Said,
				Scenarios: []spec.Scenario{{
					ID:    "BLOG-SC-001",
					Name:  "Home page",
					Given: []string{"two posts exist"},
					When:  []string{"a visitor opens /"},
					Then:  []string{"both posts are listed"},
				}},
			}},
		}},
		Glossary: []spec.Term{{Term: "post", Meaning: "an article"}},
	}

	f := &fakeHarness{t: t}
	opts := f.opts("omp")
	opts.Session = func(sp omprpc.Spec) omprpc.Outcome {
		tool, goodArgs := f.gateAnswer(sp.Prompt)
		if tool != rolecontext.JudgeToolName {
			t.Fatalf("unexpected tool prompt %q", tool)
		}
		withFirst := func(first, setOverride map[string]any) map[string]any {
			reqs := slices.Clone(goodArgs["requirements"].([]any))
			if first != nil {
				reqs[0] = first
			}
			out := map[string]any{"requirements": reqs}
			if setOverride != nil {
				out["set"] = setOverride
			} else if s, ok := goodArgs["set"]; ok {
				out["set"] = s
			}
			return out
		}
		type rejectCase struct {
			call string
			args map[string]any
			want string
		}
		cases := []rejectCase{
			{"other", map[string]any{}, "the only tool is"},
			{tool, map[string]any{
				"requirements": []any{map[string]any{"id": "UNKNOWN", "verdict": "pass"}},
				"set":          map[string]any{"verdict": "pass"},
			}, "unknown id"},
			{tool, map[string]any{
				"requirements": []any{
					map[string]any{"id": "BLOG-REQ-001", "verdict": "pass"},
					map[string]any{"id": "BLOG-REQ-001", "verdict": "pass"},
				},
				"set": map[string]any{"verdict": "pass"},
			}, "appears 2 times"},
			{tool, withFirst(map[string]any{"id": "BLOG-REQ-001", "verdict": "fail"}, nil), "name the characteristic and give the reason"},
			{tool, withFirst(nil, map[string]any{"verdict": "fail", "reason": "   "}), "the set fails: give the reason"},
		}
		for _, bad := range cases {
			ok, msg, final := sp.OnCall(bad.call, bad.args)
			if ok || final || !strings.Contains(msg, bad.want) {
				t.Errorf("%s invalid call (%+v) = (ok=%v final=%v msg=%q), want refusal containing %q", bad.call, bad.args, ok, final, msg, bad.want)
			}
		}
		return f.session(sp)
	}
	res, err := rolecontext.JudgeChange(h, "r-judge-invalid", change, "", opts)
	if err != nil || !res.Passed {
		t.Fatalf("JudgeChange after retries = (%+v, %v)", res, err)
	}
}

func TestJudgeChangeRecordsSessionAndRoleReport(t *testing.T) {
	change := spec.Change{
		ID:    "bakery-posts",
		Title: "Bakery posts",
		Why:   "Customers read bakery news",
		Capabilities: []spec.Capability{{
			Name:  "posts",
			Story: "As a customer, I want to read posts, so that I see updates.",
			Requirements: []spec.Requirement{{
				ID:       "BLOG-REQ-001",
				Title:    "List posts",
				Text:     "The blog SHALL list the newest posts.",
				Priority: spec.Must,
				Source:   spec.Said,
				Scenarios: []spec.Scenario{{
					ID:    "BLOG-SC-001",
					Name:  "Home page",
					Given: []string{"two posts exist"},
					When:  []string{"a visitor opens /"},
					Then:  []string{"both posts are listed"},
				}},
			}},
		}},
		Glossary: []spec.Term{{Term: "post", Meaning: "an article"}},
	}

	t.Run("fail", func(t *testing.T) {
		h := newHome(t)
		if _, err := h.Create("r-judge-fail", map[string]any{"title": "t"}); err != nil {
			t.Fatal(err)
		}
		f := &fakeHarness{t: t, judgeFails: 1}
		res, err := rolecontext.JudgeChange(h, "r-judge-fail", change, "living spec text", f.opts("omp"))
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed || len(res.Findings) != 1 || !strings.Contains(res.Findings[0], "BLOG-REQ-001 is not unambiguous") {
			t.Fatalf("unexpected judge fail result: %+v", res)
		}
		if res.Cost.Tokens != 15 || res.Outcome.Status != omprpc.StatusAccepted {
			t.Fatalf("cost/outcome = %+v / %+v", res.Cost, res.Outcome)
		}
		reports, err := h.Reports("r-judge-fail")
		if err != nil || len(reports) != 1 || reports[0].Verdict != record.Fail || reports[0].Step != "spec-judge" {
			t.Fatalf("reports = %+v, err = %v", reports, err)
		}
		sessions, err := h.Sessions("r-judge-fail")
		if err != nil || len(sessions) != 1 {
			t.Fatalf("sessions = %+v, err = %v", sessions, err)
		}
		if problems := h.Verify("r-judge-fail"); len(problems) != 0 {
			t.Fatalf("verify problems = %v", problems)
		}
	})

	t.Run("pass", func(t *testing.T) {
		h := newHome(t)
		if _, err := h.Create("r-judge-pass", map[string]any{"title": "t"}); err != nil {
			t.Fatal(err)
		}
		f := &fakeHarness{t: t}
		res, err := rolecontext.JudgeChange(h, "r-judge-pass", change, "", f.opts("omp"))
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed || len(res.Findings) != 0 {
			t.Fatalf("unexpected judge pass result: %+v", res)
		}
		reports, err := h.Reports("r-judge-pass")
		if err != nil || len(reports) != 1 || reports[0].Verdict != record.Pass {
			t.Fatalf("reports = %+v, err = %v", reports, err)
		}
	})

	t.Run("blocked", func(t *testing.T) {
		h := newHome(t)
		if _, err := h.Create("r-judge-blocked", map[string]any{"title": "t"}); err != nil {
			t.Fatal(err)
		}
		f := &fakeHarness{t: t, gateFailWith: "judge crashed"}
		res, err := rolecontext.JudgeChange(h, "r-judge-blocked", change, "", f.opts("omp"))
		if err == nil || res.Passed {
			t.Fatalf("expected error on blocked judge, got res=%+v err=%v", res, err)
		}
		reports, err := h.Reports("r-judge-blocked")
		if err != nil || len(reports) != 1 || reports[0].Verdict != record.Blocked {
			t.Fatalf("reports = %+v, err = %v", reports, err)
		}
	})
}
