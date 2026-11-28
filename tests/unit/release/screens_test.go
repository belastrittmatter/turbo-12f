package release_test

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func mergedLane(t *testing.T, h record.Home, id, repo string, screens ...string) {
	t.Helper()
	if _, err := h.Create(id, map[string]any{"title": id}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"screens": append([]string{}, screens...), "criteria": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := h.Blob(id, "plans/t1.json", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": id}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator", "plan": ref.Path, "plan_sha256": ref.SHA256}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := h.Append(id, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func TestALaterUnpredictedScreenChangeLapsesOnlyTheSignOffsThatCarryThatScreen(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const repo = "/p/bakery"
	mergedLane(t, h, "r-home", repo, "home")
	mergedLane(t, h, "r-settings", repo, "settings")
	mergedLane(t, h, "r-nav", repo)
	mergedLane(t, h, "r-elsewhere", "/p/florist", "settings")

	changedAt := time.Now()
	if _, err := h.WriteReport(record.RoleReport{Role: "ui-check", Request: "r-nav", Lane: "t1", Step: "ui-check", Verdict: record.Fail,
		Findings: []record.Finding{{ID: "ui-unpredicted-1", Severity: record.Blocking, Rule: "ui-unpredicted", Screen: "settings", Message: "settings changed"}},
		Did:      []string{"Compared the shots."}, Next: "Fix it", Started: changedAt.Add(-time.Minute), Ended: changedAt}); err != nil {
		t.Fatal(err)
	}

	carried, changes, err := release.CarriedBy(h, repo)
	if err != nil {
		t.Fatal(err)
	}
	screens := map[string][]string{}
	for _, c := range carried {
		screens[c.Request] = c.Screens
	}
	if len(carried) != 3 || len(screens["r-home"]) != 1 || screens["r-home"][0] != "home" || len(screens["r-settings"]) != 1 || len(screens["r-nav"]) != 0 {
		t.Fatalf("carried %+v: want the product's three requests with the screens their plans name", carried)
	}
	if len(changes) != 1 || changes[0].Screen != "settings" || changes[0].At.Sub(changedAt).Abs() > time.Second {
		t.Fatalf("changes %+v: want the one unpredicted change of settings, at its report's end", changes)
	}

	l := release.Ledger{Dir: t.TempDir()}
	if err := l.SaveChecks(release.Checks{Tree: tree, Checks: []release.Check{{Name: "full E2E", Verdict: string(record.Pass)}}}); err != nil {
		t.Fatal(err)
	}
	signed := float64(changedAt.Add(-time.Hour).UnixMilli()) / 1000
	for _, c := range carried {
		if err := l.SignOff(release.SignOff{Request: c.Request, Tree: tree, By: "lan@example.com", At: signed}); err != nil {
			t.Fatal(err)
		}
	}
	g := gate(t, release.GateInput{Ledger: l, Tree: tree, Carried: carried, ScreenChanges: changes})
	if g.States["r-settings"] != "sign-off lapsed: a screen changed" || g.States["r-home"] != "signed off by lan@example.com" || g.States["r-nav"] != "signed off by lan@example.com" {
		t.Fatalf("states %v: only the request that carries settings lapses", g.States)
	}
}
