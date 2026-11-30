package kanban

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestLoadIssueTemplateAndRenderTaskIssue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := LoadIssueTemplate(dir); !strings.Contains(got, "{{acceptance_criteria}}") {
		t.Fatalf("expected default template, got:\n%s", got)
	}
	tmplDir := filepath.Join(dir, ".t12")
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := "CUSTOM {{title}}\nSprint={{sprint}}\n{{acceptance_criteria}}"
	if err := os.WriteFile(filepath.Join(tmplDir, "issue-template.md"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadIssueTemplate(dir); got != custom {
		t.Fatalf("custom template = %q, want %q", got, custom)
	}

	change := &spec.Change{
		Capabilities: []spec.Capability{{
			Name:  "auth",
			Story: "As a user, I want email login.",
			Requirements: []spec.Requirement{{
				ID: "AUTH-REQ-001", Title: "Login", Text: "The app SHALL authenticate users.",
				Scenarios: []spec.Scenario{{ID: "AUTH-REQ-001-S1", Name: "Valid login succeeds"}},
			}},
		}},
	}
	task := strategist.Task{
		ID:           "t1",
		Type:         "feature",
		Title:        "feature: auth",
		Capabilities: []string{"auth"},
		Criteria:     []string{"AUTH-REQ-001", "AUTH-REQ-001-S1"},
		Sprint:       2,
		Notes:        "Keep auth isolated.",
	}
	title, body := RenderTaskIssue(DefaultIssueTemplate, "r-1", task, change, 7)
	if title != "[t1] feature: auth" {
		t.Fatalf("title = %q", title)
	}
	for _, want := range []string{
		"As a user, I want email login.",
		"- [ ] **AUTH-REQ-001 Login**: The app SHALL authenticate users.",
		"- [ ] `AUTH-REQ-001-S1` Valid login succeeds",
		"Sprint 2",
		"**Plan Issue:** #7",
		"<!-- t12-kanban request:r-1 lane:t1 -->",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
}

func TestDeriveLaneStatusAndMergeLabels(t *testing.T) {
	t.Parallel()
	events := []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
	}
	if got := DeriveLaneStatus("t1", events); got != StatusInProgress {
		t.Fatalf("status = %q, want %q", got, StatusInProgress)
	}
	events = append(events, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QC})
	if got := DeriveLaneStatus("t1", events); got != StatusInQC {
		t.Fatalf("status = %q, want %q", got, StatusInQC)
	}
	events = append(events, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.CodeReview})
	if got := DeriveLaneStatus("t1", events); got != StatusInReview {
		t.Fatalf("status = %q, want %q", got, StatusInReview)
	}
	events = append(events, record.Event{Lane: "t1", Type: record.EvQuestion})
	if got := DeriveLaneStatus("t1", events); got != StatusBlocked {
		t.Fatalf("status = %q, want %q", got, StatusBlocked)
	}
	events = append(events, record.Event{Lane: "t1", Type: record.EvAnswer})
	if got := DeriveLaneStatus("t1", events); got != StatusInProgress {
		t.Fatalf("status = %q, want %q", got, StatusInProgress)
	}
	events = append(events, record.Event{Lane: "t1", Type: record.EvMerged})
	if got := DeriveLaneStatus("t1", events); got != StatusDone {
		t.Fatalf("status = %q, want %q", got, StatusDone)
	}

	labels := MergeLabels([]string{"priority:p1", "status:in-progress"}, "feature", StatusInReview)
	want := []string{"priority:p1", LabelFactory, "feature", "status:in-review"}
	if !slices.Equal(labels, want) {
		t.Fatalf("MergeLabels = %v, want %v", labels, want)
	}
	if again := MergeLabels(labels, "feature", StatusDone); !slices.Equal(again, []string{"priority:p1", LabelFactory, "feature", StatusDone}) {
		t.Fatalf("MergeLabels on its own output = %v", again)
	}
}

func TestEnsureRequestMarkerAddsItOnce(t *testing.T) {
	t.Parallel()
	body := EnsureRequestMarker("Plan text", "r-1")
	if !strings.HasSuffix(body, "<!-- t12-kanban request:r-1 -->") {
		t.Fatalf("body = %q", body)
	}
	if again := EnsureRequestMarker(body, "r-1"); again != body {
		t.Fatalf("marker added twice: %q", again)
	}
	if lane := EnsureRequestMarker("x\n\n"+LaneMarker("r-1", "t1"), "r-1"); strings.Count(lane, "t12-kanban") != 1 {
		t.Fatalf("a lane marker already ties the issue to its request: %q", lane)
	}
}

func TestRenderLanePRAndProgressReport(t *testing.T) {
	t.Parallel()
	task := strategist.Task{ID: "t1", Type: "feature", Title: "feature: auth", Criteria: []string{"AUTH-REQ-001"}, Sprint: 1}
	reports := []record.RoleReport{
		{Lane: "t1", Role: "qc", Step: orchestrator.QC, Verdict: record.Pass},
		{Lane: "t1", Role: "code-review", Step: orchestrator.CodeReview, Verdict: record.Pass, Findings: []record.Finding{{ID: "n1", Severity: record.Note}}},
	}
	title, body := RenderLanePR("r-1", task, nil, 15, reports, true)
	if title != "[t1] feature: auth" || !strings.Contains(body, "Closes #15") || !strings.Contains(body, "- [x] `AUTH-REQ-001`") || !strings.Contains(body, "| `qc` | pass | 0 |") {
		t.Fatalf("unexpected PR render:\ntitle=%s\n%s", title, body)
	}

	rep := BuildProgressReport("acme/shop", []ghapi.BoardIssue{
		{Number: 1, Title: "[Plan] Shop", State: "open", Labels: []string{"plan"}},
		{Number: 2, Title: "[t1] Auth", State: "closed", Milestone: "Sprint 1", Labels: []string{"feature", StatusDone}},
		{Number: 3, Title: "[t2] Cart", State: "open", Milestone: "Sprint 2", Labels: []string{"feature", StatusBlocked}, URL: "https://github.com/acme/shop/issues/3"},
		{Number: 4, Title: "[Need Decision] Tax", State: "open", Labels: []string{"need-decision"}, URL: "https://github.com/acme/shop/issues/4"},
	}, []ghapi.PullRequest{
		{Number: 10, Title: "[t1] Auth", State: "closed", Merged: true, Head: "t12/r-1/t1", Base: "staging"},
		{Number: 11, Title: "[t2] Cart", State: "open", Draft: true, Head: "t12/r-1/t2", Base: "staging"},
	})
	if rep.TotalTasks != 2 || rep.Done != 1 || rep.Blocked != 1 || rep.MergedPRs != 1 || rep.OpenPRs != 1 || len(rep.Sprints) != 2 || len(rep.Blockers) != 2 {
		t.Fatalf("unexpected ProgressReport: %+v", rep)
	}
	md := rep.RenderMarkdown()
	for _, want := range []string{"# GitHub Progress Report: acme/shop", "| Sprint 1 | 1 / 1 |", "| Sprint 2 | 0 / 1 |", "#3 [t2] Cart", "PR #10 [merged]"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}
