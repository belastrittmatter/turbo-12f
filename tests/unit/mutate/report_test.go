package mutate_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func mutant(file, fn, kind, original string, line int) mutate.Mutant {
	return mutate.Mutant{File: file, Function: fn, Kind: kind, Line: line, Original: original, Mutated: original + "'", LineHash: original}
}

func TestMergeUpdatesAnEntryInsteadOfDuplicatingIt(t *testing.T) {
	t.Parallel()
	r := &mutate.Report{Version: 1, Entries: map[string]*mutate.Entry{}}
	m := mutant("internal/x/x.go", "F", mutate.KindEqToNe, "a == b", 10)
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusSurvived}}, "2026-11-01")
	m.Line = 12 // the code moved
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusSurvived}}, "2026-11-02")
	if len(r.Entries) != 1 {
		t.Fatalf("%d entries after a rerun, want 1", len(r.Entries))
	}
	e := r.Entries[m.Fingerprint()]
	if e.Line != 12 || e.FirstSeen != "2026-11-01" || e.LastRun != "2026-11-02" {
		t.Errorf("entry not updated in place: %+v", e)
	}
}

func TestAMutantKilledOnRerunIsMarkedKilledWithTheDate(t *testing.T) {
	t.Parallel()
	r := &mutate.Report{Version: 1, Entries: map[string]*mutate.Entry{}}
	m := mutant("internal/x/x.go", "F", mutate.KindIfNegate, "if ok {", 3)
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusSurvived}}, "2026-11-01")
	kill := []mutate.Kill{{Test: "tests/unit.TestF"}}
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusKilled, KilledBy: kill}}, "2026-11-05")
	e := r.Entries[m.Fingerprint()]
	if e.Status != mutate.StatusKilled || e.KilledAt != "2026-11-05" {
		t.Fatalf("got %+v", e)
	}
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusKilled, KilledBy: kill}}, "2026-11-09")
	if e.KilledAt != "2026-11-05" {
		t.Errorf("a repeated kill moved killed_at to %s", e.KilledAt)
	}
	r.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusSurvived}}, "2026-11-10")
	if e.Status != mutate.StatusSurvived || e.KilledAt != "" || len(e.KilledBy) != 0 {
		t.Errorf("a regression kept its kill: %+v", e)
	}
}

func TestEntriesOfScannedFilesThatNoRunProducedAreStale(t *testing.T) {
	t.Parallel()
	r := &mutate.Report{Version: 1, Entries: map[string]*mutate.Entry{}}
	gone := mutant("internal/x/x.go", "Old", mutate.KindEqToNe, "a == b", 3)
	kept := mutant("internal/x/x.go", "New", mutate.KindEqToNe, "c == d", 9)
	other := mutant("internal/y/y.go", "G", mutate.KindEqToNe, "e == f", 1)
	r.Merge([]mutate.Result{{Mutant: gone, Status: mutate.StatusSurvived}, {Mutant: other, Status: mutate.StatusSurvived}}, "2026-11-01")
	r.Merge([]mutate.Result{{Mutant: kept, Status: mutate.StatusKilled}}, "2026-11-02")
	r.MarkStale(map[string]bool{"internal/x/x.go": true}, map[string]bool{kept.Fingerprint(): true})
	if !r.Entries[gone.Fingerprint()].Stale {
		t.Error("vanished mutant not stale")
	}
	if r.Entries[kept.Fingerprint()].Stale || r.Entries[other.Fingerprint()].Stale {
		t.Error("live or out-of-scope entry marked stale")
	}
	r.Merge([]mutate.Result{{Mutant: gone, Status: mutate.StatusSurvived}}, "2026-11-03")
	if r.Entries[gone.Fingerprint()].Stale {
		t.Error("a mutant that came back is still stale")
	}
}

func TestScoresCountKilledOverKilledPlusSurvivedAndSkipBuildFailuresAndStale(t *testing.T) {
	t.Parallel()
	r := &mutate.Report{Version: 1, Entries: map[string]*mutate.Entry{}}
	for i, st := range []string{mutate.StatusKilled, mutate.StatusKilled, mutate.StatusKilled, mutate.StatusSurvived, mutate.StatusBuildFailed} {
		r.Merge([]mutate.Result{{Mutant: mutant("internal/x/x.go", "F", mutate.KindEqToNe, string(rune('a'+i)), i+1), Status: st}}, "2026-11-01")
	}
	old := mutant("internal/x/x.go", "F", mutate.KindEqToNe, "old", 9)
	r.Merge([]mutate.Result{{Mutant: old, Status: mutate.StatusSurvived}}, "2026-11-01")
	r.Entries[old.Fingerprint()].Stale = true
	s := r.Scores()["internal/x"]
	if s.Killed != 3 || s.Survived != 1 || s.BuildFailed != 1 || s.Percent() != 75 {
		t.Errorf("got %+v, %.1f%%", s, s.Percent())
	}
	if (mutate.Score{}).Percent() != 100 {
		t.Error("an empty package must not score 0")
	}
	if got := r.Survivors("internal/x"); len(got) != 1 {
		t.Errorf("survivors: %d, want 1", len(got))
	}
}

func TestReportSurvivesASaveAndLoadAndAMissingFileIsEmpty(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "r.json")
	empty, err := mutate.LoadReport(file)
	if err != nil || len(empty.Entries) != 0 {
		t.Fatalf("missing file: %v %v", empty, err)
	}
	m := mutant("internal/x/x.go", "F", mutate.KindEqToNe, "a == b", 3)
	empty.Merge([]mutate.Result{{Mutant: m, Status: mutate.StatusKilled, KilledBy: []mutate.Kill{{Test: "tests/unit.TestF", Msg: "boom"}}}}, "2026-11-01")
	if err := empty.Save(file); err != nil {
		t.Fatal(err)
	}
	back, err := mutate.LoadReport(file)
	if err != nil {
		t.Fatal(err)
	}
	e := back.Entries[m.Fingerprint()]
	if e == nil || e.KilledBy[0].Msg != "boom" || e.KilledAt != "2026-11-01" {
		t.Errorf("round trip lost data: %+v", e)
	}
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mutate.LoadReport(file); err == nil {
		t.Error("a broken report was accepted")
	}
}
