package rollup_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestModelsAreGroupedPerRoleAndOverallWithTheirSums(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Blog"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, r := range []record.RoleReport{
		{Role: "engineer", Cost: record.Cost{Harness: "omp", Model: "m-a", Thinking: "high", Tokens: 100, USD: 1, Seconds: 10}},
		{Role: "engineer", Cost: record.Cost{Harness: "omp", Model: "m-a", Thinking: "high", Tokens: 50, USD: 0.5, Seconds: 5}},
		{Role: "engineer", Cost: record.Cost{Harness: "omp", Model: "m-a", Thinking: "low", Tokens: 7, USD: 0.1, Seconds: 1}},
		{Role: "code-review", Cost: record.Cost{Harness: "omp", Model: "m-a", Thinking: "high", Tokens: 20, USD: 0.2, Seconds: 2}},
		{Role: "qc", Cost: record.Cost{Seconds: 3}},
	} {
		r.Request, r.Step, r.Verdict, r.Did, r.Started, r.Ended, r.Next = "r-1", r.Role, record.Pass, []string{"x"}, now, now, "Merge"
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	p, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	var eng rollup.RoleCost
	for _, r := range p.Roles {
		if r.Role == "engineer" {
			eng = r
		}
	}
	if len(eng.Models) != 2 || eng.Models[0].Thinking != "high" || eng.Models[0].Runs != 2 || eng.Models[0].Tokens != 150 || eng.Models[0].USD != 1.5 || eng.Models[0].Seconds != 15 ||
		eng.Models[1].Thinking != "low" || eng.Models[1].Runs != 1 {
		t.Errorf("engineer models %+v", eng.Models)
	}
	if len(p.Models) != 3 {
		t.Fatalf("overall models %+v", p.Models)
	}
	notRecorded, high := p.Models[0], p.Models[1]
	if notRecorded.Model != "" || notRecorded.Runs != 1 || notRecorded.Seconds != 3 {
		t.Errorf("reports without a model group under an empty model: %+v", notRecorded)
	}
	if high.Model != "m-a" || high.Thinking != "high" || high.Runs != 3 || high.Tokens != 170 {
		t.Errorf("overall high %+v", high)
	}
}

func TestLegacyCombinedAgyModelsMergeWithNormalizedReports(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Blog"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, r := range []record.RoleReport{
		{Role: "engineer", Cost: record.Cost{Harness: "agy", Model: "gemini-4-neon-medium", Thinking: "", Tokens: 100, Seconds: 10}},
		{Role: "code-review", Cost: record.Cost{Harness: "agy", Model: "gemini-4-neon-medium", Thinking: "medium", Tokens: 50, Seconds: 5}},
		{Role: "analyzer", Cost: record.Cost{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium", Tokens: 25, Seconds: 2}},
		{Role: "strategist", Cost: record.Cost{Harness: "omp", Model: "gpt-oss-120b-medium", Thinking: "high", Tokens: 10, Seconds: 1}},
	} {
		r.Request, r.Step, r.Verdict, r.Did, r.Started, r.Ended, r.Next = "r-1", r.Role, record.Pass, []string{"x"}, now, now, "Merge"
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	p, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Models) != 2 {
		t.Fatalf("overall models = %+v, want 2 merged entries", p.Models)
	}
	agy := p.Models[0]
	if agy.Harness != "agy" || agy.Model != "gemini-4-neon" || agy.Thinking != "medium" || agy.Runs != 3 || agy.Tokens != 175 {
		t.Errorf("merged agy model = %+v", agy)
	}
	omp := p.Models[1]
	if omp.Harness != "omp" || omp.Model != "gpt-oss-120b-medium" || omp.Thinking != "high" {
		t.Errorf("non-agy model must stay unchanged: %+v", omp)
	}

	if docs, err := h.DB.ListDocs(context.Background(), project.ProposalKind, ""); err != nil {
		t.Fatal(err)
	} else {
		for _, d := range docs {
			if err := h.DB.DeleteDoc(context.Background(), project.ProposalKind, d.Key); err != nil {
				t.Fatal(err)
			}
		}
	}
	brief, err := rollup.BriefOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(brief.Models, []string{"gemini-4-neon", "gpt-oss-120b-medium"}) || !strings.Contains(brief.Authorship, "using gemini-4-neon, gpt-oss-120b-medium") {
		t.Errorf("brief models/authorship = %+v %q", brief.Models, brief.Authorship)
	}
	graph, err := rollup.GraphOf(h, "r-1", false)
	if err != nil {
		t.Fatal(err)
	}
	var stageModels []string
	for _, s := range graph.Pre {
		if s.Model != "" {
			stageModels = append(stageModels, s.ID+":"+s.Model)
		}
	}
	if len(stageModels) == 0 || slices.Contains(stageModels, "analyze:gemini-4-neon-medium") {
		t.Errorf("unexpected graph stage models: %v", stageModels)
	}
}
