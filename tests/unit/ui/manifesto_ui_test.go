package ui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestUIEndpointsExposeAuthorshipReviewFocusAndOutcomesWithoutWriting(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	now := time.Now().UTC()
	if _, err := a.home.WriteReport(record.RoleReport{
		Request: bakeryReq, Lane: "t1", Role: "deslop", Step: "deslop", Verdict: record.Pass,
		Did:     []string{"Ran deslop"},
		NotDone: []string{"The five-minute agent pass did not run: no session was configured (Manifesto #15)."},
		Next:    "Code review",
		Started: now.Add(-time.Minute), Ended: now,
		Cost: record.Cost{Model: "gemini-4-neon-medium", Tokens: 200, Seconds: 4},
	}); err != nil {
		t.Fatal(err)
	}

	ov := decode[struct {
		Authorship string
		Warnings   []string
		Outcomes   struct {
			CriteriaMet, CriteriaTotal, AdvisorySlopCount int
		}
		AdvisorySlop []any
	}](t, a.get("/api/r/"+bakeryReq+"/overview", op))
	if !strings.Contains(ov.Authorship, "gemini-4-neon-medium") || len(ov.Warnings) == 0 || ov.AdvisorySlop == nil {
		t.Fatalf("overview missing manifesto authorship/warnings/advisorySlop: %+v", ov)
	}

	rel := decode[struct {
		Review *struct {
			Authorship string
			Warnings   []string
			Gates      []struct{ Name, Status string }
			Focus      struct {
				SlopTotal int
				Slop      []any
			}
		}
	}](t, a.get("/api/r/"+bakeryReq+"/release", op))
	if rel.Review == nil || !strings.Contains(rel.Review.Authorship, "gemini-4-neon-medium") || len(rel.Review.Warnings) == 0 {
		t.Fatalf("release missing structured review brief: %+v", rel)
	}

	prod := decode[struct {
		Released, TasksTotal, CriteriaTotal, AdvisorySlop int
	}](t, a.get("/api/p/bakery-blog", op))
	if prod.AdvisorySlop != 0 {
		t.Fatalf("expected clean advisory slop count on baseline project, got %+v", prod)
	}

	if _, err := os.Stat(filepath.Join(a.home.Dir, "proposals")); !os.IsNotExist(err) {
		t.Fatalf("overview/release/project reads must not create proposals dir: %v", err)
	}
}
