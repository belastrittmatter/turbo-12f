package release_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

func TestASplitSevereBugLaneCountsAsMergedOnlyOnceEveryPartHas(t *testing.T) {
	_, h, tree := inRelease(t)
	if err := release.LedgerOf(h, "bakery-blog").SignOff(release.SignOff{Request: req, Tree: tree, By: "lan"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "bug: split-emoji-loss", "type": "bug", "severity": "sev-1", "parent": ""}},
		{Lane: "t2-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "part one", "parent": "t2"}},
		{Lane: "t2-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "part two", "parent": "t2"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	merge := func(lane string) {
		t.Helper()
		if _, err := h.Append(req, record.Event{Lane: lane, Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "split-emoji-loss") {
		t.Fatalf("gate with no part merged: %d\n%s", code, out)
	}
	merge("t2-1")
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "split-emoji-loss") {
		t.Fatalf("gate with one of two parts merged: %d\n%s", code, out)
	}
	merge("t2-2")
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code != 0 {
		t.Fatalf("gate once every part merged: %d\n%s", code, out)
	}
}

func TestAScreenChangeReportedByALaneThatNeverMergedDoesNotLapseSignOffs(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const repo = "/p/bakery"
	mergedLane(t, h, "r-settings", repo, "settings")
	if _, err := h.Create("r-rejected", map[string]any{"title": "rejected"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "rejected"}},
	} {
		if _, err := h.Append("r-rejected", ev); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now()
	if _, err := h.WriteReport(record.RoleReport{Role: "ui-check", Request: "r-rejected", Lane: "t1", Step: "ui-check", Verdict: record.Fail,
		Findings: []record.Finding{{ID: "ui-unpredicted-1", Severity: record.Blocking, Rule: "ui-unpredicted", Screen: "settings", Message: "settings changed"}},
		Did:      []string{"Compared the shots."}, Next: "Fix it", Started: at.Add(-time.Minute), Ended: at}); err != nil {
		t.Fatal(err)
	}
	_, changes, err := release.CarriedBy(h, repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("changes %+v: a lane that never merged never reached staging", changes)
	}
}

func TestAFixLaneForTheSameFindingIsAddedAgainOnceTheEarlierOneMerged(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Comments"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Comment form", "type": "feature", "criteria": []any{"COMM-REQ-003"}, "parent": ""}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": "abc"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	m := release.Merge{Request: req, Lane: "t1", Commit: "abc"}
	p := served.Proof{ID: "explorer-5601a9f4", Title: "a new comment is refused as a duplicate"}
	first, err := release.AddFixLane(h, m, p, "the finding", 3)
	if err != nil || first != "t1-rf1" {
		t.Fatalf("first fix lane %q, %v", first, err)
	}
	if _, err := h.Append(req, record.Event{Lane: first, Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	again, err := release.AddFixLane(h, m, p, "the finding", 3)
	if err != nil || again != "t1-rf2" {
		t.Fatalf("a finding that survived its merged fix lane got %q, %v", again, err)
	}
}
