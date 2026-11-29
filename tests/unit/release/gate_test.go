package release_test

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

const tree = "0123456789abcdef0123456789abcdef01234567"

func gate(t *testing.T, in release.GateInput) release.GateResult {
	t.Helper()
	g, err := release.Gate(in)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func has(reasons []string, part string) bool {
	for _, r := range reasons {
		if strings.Contains(r, part) {
			return true
		}
	}
	return false
}

func TestTheReleaseGateIsGreenOnlyWhenEveryConditionHolds(t *testing.T) {
	l := release.LedgerOf(recordtest.New(t), "bakery-blog")
	carried := []release.Carried{{Request: "r-a", Scenarios: []string{"BLOG-SC-001"}}, {Request: "r-b", Scenarios: []string{"BLOG-SC-009"}}}
	in := release.GateInput{Ledger: l, Tree: tree, Carried: carried}

	if g := gate(t, in); g.Green || !has(g.Reasons, "have not run") {
		t.Fatalf("no checks: %+v", g)
	}
	if err := l.SaveChecks(release.Checks{Tree: tree, Checks: []release.Check{{Name: "full E2E", Verdict: string(record.Pass)},
		{Name: "red team", Verdict: string(record.Pass)}}}); err != nil {
		t.Fatal(err)
	}
	if g := gate(t, in); g.Green || !has(g.Reasons, "r-a is not signed off") || g.States["r-b"] != "waiting for sign-off" {
		t.Fatalf("unsigned: %+v", g)
	}
	if err := l.SignOff(release.SignOff{Request: "r-a", Tree: tree, By: "lan@example.com", At: float64(time.Now().UnixMilli()) / 1000}); err != nil {
		t.Fatal(err)
	}
	now := float64(time.Now().UnixMilli()) / 1000
	if err := l.Hold(release.Hold{Request: "r-b", By: "lan@example.com", Why: "comments wait for spring", At: now}); err != nil {
		t.Fatal(err)
	}
	g := gate(t, in)
	if g.Green || g.States["r-a"] != "signed off by lan@example.com" || g.States["r-b"] != "held back" || !has(g.Reasons, "r-b is held back: only a later sign-off clears it") || has(g.Reasons, "revert") {
		t.Fatalf("a held request keeps the gate red: %+v", g)
	}
	if err := l.SignOff(release.SignOff{Request: "r-b", Tree: tree, By: "lan@example.com", At: now + 1}); err != nil {
		t.Fatal(err)
	}
	if g = gate(t, in); !g.Green || g.States["r-b"] != "signed off by lan@example.com" {
		t.Fatalf("a sign-off after the hold replaces it: %+v", g)
	}
	if g := gate(t, release.GateInput{Ledger: l, Tree: tree, Carried: carried, OpenSevere: []string{"Sev-2: comments vanish"}}); g.Green {
		t.Fatalf("an open Sev-2: %+v", g)
	}
	changed := []release.Carried{{Request: "r-a", Scenarios: []string{"BLOG-SC-001"}, Screens: []string{"home"}}}
	later, earlier := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name   string
		change release.ScreenChange
		lapsed bool
	}{
		{"a later change of its own screen", release.ScreenChange{Screen: "home", At: later}, true},
		{"a later change of a screen of the project it does not carry", release.ScreenChange{Screen: "settings", At: later}, false},
		{"a later change of a screen nobody named", release.ScreenChange{At: later}, true},
		{"a change of its screen before the sign-off", release.ScreenChange{Screen: "home", At: earlier}, false},
	} {
		g := gate(t, release.GateInput{Ledger: l, Tree: tree, Carried: changed, ScreenChanges: []release.ScreenChange{tc.change}})
		if lapsed := g.States["r-a"] == "sign-off lapsed: a screen changed"; lapsed != tc.lapsed {
			t.Errorf("%s: lapsed %v, want %v: %+v", tc.name, lapsed, tc.lapsed, g)
		}
	}

	next := "fedcba9876543210fedcba9876543210fedcba98"
	if err := l.SaveChecks(release.Checks{Tree: next, Checks: []release.Check{{Name: "full E2E", Verdict: string(record.Fail), Findings: 1,
		Failed: []string{"BLOG-SC-001"}}}}); err != nil {
		t.Fatal(err)
	}
	g = gate(t, release.GateInput{Ledger: l, Tree: next, Carried: carried})
	if g.Green || g.States["r-a"] != "sign-off lapsed: a scenario fails" || !has(g.Reasons, "release checks failed") {
		t.Fatalf("a newer tree where r-a's scenario fails: %+v", g)
	}
}
