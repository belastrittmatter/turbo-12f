package release_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

func TestTheReleaseMeasuresLaneWorkFromStagingAsItStoodBeforeTheFirstLaneMerge(t *testing.T) {
	repo := t.TempDir()
	commit := func(file string) string {
		if err := os.WriteFile(filepath.Join(repo, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-qm", file)
		return git(t, repo, "rev-parse", "HEAD")
	}
	git(t, repo, "init", "-q", "-b", "main")
	live := commit("bootstrap")
	setup := commit("operator-setup")
	lane := commit("lane-work")
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if start, err := release.LaneWorkStart(h, repo, live, lane); err != nil || start != live {
		t.Fatalf("with no lane merged the start is %q, %v; want the live commit", start, err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Tasks"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: record.EvMerged, Detail: map[string]any{"commit": lane, "previous": setup}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": lane}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	if start, err := release.LaneWorkStart(h, repo, live, lane); err != nil || start != setup {
		t.Fatalf("start %q, %v; want staging before the first lane merge %q", start, err, setup)
	}
}

func TestAFactoryFileCountsAsJudgedOnlyWhileNoCommitChangedItAfterTheLastLaneMerge(t *testing.T) {
	repo := t.TempDir()
	write := func(content string) string {
		if err := os.WriteFile(filepath.Join(repo, "capture.ts"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-qm", content)
		return git(t, repo, "rev-parse", "HEAD")
	}
	git(t, repo, "init", "-q", "-b", "main")
	live := write("starter")
	lane := write("the factory's version when the lane ran")
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Tasks"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": lane}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok, err := release.LaneJudged(h, repo, live, lane, "capture.ts"); err != nil || !ok || got != "the factory's version when the lane ran" {
		t.Fatalf("unchanged since the lane merge: %q %v %v", got, ok, err)
	}
	edited := write("edited outside a lane")
	if _, ok, err := release.LaneJudged(h, repo, live, edited, "capture.ts"); err != nil || ok {
		t.Fatalf("a file changed after the last lane merge counted as judged: %v %v", ok, err)
	}
}

func TestTheBisectNamesTheFirstMergeThatShowsTheProblem(t *testing.T) {
	merges := []release.Merge{{Lane: "t1", Commit: "a"}, {Lane: "t2", Commit: "b"}, {Lane: "t3", Commit: "c"}, {Lane: "t4", Commit: "d"}, {Lane: "t5", Commit: "e"}}
	broken := map[string]bool{"c": true, "d": true, "e": true}
	replayed := 0
	got, decided, err := release.Bisect(merges, func(commit string) (bool, error) { replayed++; return broken[commit], nil })
	if err != nil || !decided || got.Lane != "t3" {
		t.Fatalf("culprit %+v decided %v err %v", got, decided, err)
	}
	if replayed > 4 {
		t.Errorf("replayed %d commits for 5 merges", replayed)
	}
	got, decided, err = release.Bisect(merges, func(string) (bool, error) { return false, nil })
	if err != nil || decided || got.Lane != "t5" {
		t.Fatalf("a problem no merge shows: culprit %+v decided %v err %v", got, decided, err)
	}
}

func TestAFixLaneIsAPartOfTheCulpritThatSpendsOneToken(t *testing.T) {
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Comments"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Comment form", "type": "feature",
			"criteria": []any{"COMM-REQ-003"}, "parent": ""}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": "abc"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	m := release.Merge{Request: req, Lane: "t1", Commit: "abc"}
	p := served.Proof{ID: "explorer-5601a9f4", Title: "Back then a new comment is refused as a duplicate"}
	lane, err := release.AddFixLane(h, m, p, "the finding, with its recipe", 2)
	if err != nil || lane != "t1-rf1" {
		t.Fatalf("fix lane %q, %v", lane, err)
	}
	events, _ := h.Events(req)
	added, back := events[len(events)-2], events[len(events)-1]
	if added.Type != orchestrator.EvTaskAdded || added.Detail["parent"] != "t1" || added.Detail["fixes"] != p.ID ||
		back.Type != orchestrator.EvSendBack || back.Step != orchestrator.Analyze || back.Detail["kind"] != "retry-token" ||
		!strings.Contains(back.Detail["resume"].(string), "the finding, with its recipe") {
		t.Fatalf("recorded:\n%+v\n%+v", added, back)
	}
	if again, err := release.AddFixLane(h, m, p, "the finding", 2); err != nil || again != "" {
		t.Fatalf("a second lane for the same finding: %q %v", again, err)
	}
	other := served.Proof{ID: "explorer-5b71ce2c", Title: "the comments URL is a 404"}
	paused, err := release.AddFixLane(h, m, other, "the finding", 1)
	if !errors.Is(err, release.ErrNoToken) || paused != "t1-rf2" {
		t.Fatalf("a request with its one token spent: %q %v", paused, err)
	}
	events, _ = h.Events(req)
	if last := events[len(events)-1]; last.Lane != paused || last.Type != record.EvProblem || !strings.Contains(last.Detail["reason"].(string), "retry tokens are used up") {
		t.Fatalf("no Problem recorded for the paused fix part: %+v", last)
	}
	if again, err := release.AddFixLane(h, m, other, "the finding", 1); err != nil || again != "" {
		t.Fatalf("the paused part was added twice: %q %v", again, err)
	}
}
