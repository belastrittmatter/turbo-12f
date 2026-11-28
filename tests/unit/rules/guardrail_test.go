package rules_test

import (
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

func TestCLIRulesListsAndApprovesGuardrailProposals(t *testing.T) {
	t.Parallel()
	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	name := deslop.GuardrailName("recurring", "DS-A3-swallowed-error")
	if err := deslop.SaveGuardrailProposal(home, name, deslop.GuardrailProposal{
		Name:      name,
		Kind:      "guardrail-slop",
		Rule:      "DS-A3-swallowed-error",
		Action:    deslop.ActionPromote,
		Manifesto: []string{"#21", "#6"},
		Hits:      4,
		Runs:      3,
		Propose:   "Promote DS-A3-swallowed-error to blocking",
		Status:    deslop.StatusProposed,
		Written:   time.Now().UTC(),
		Evidence:  []string{"r-1", "r-2", "r-3"},
	}); err != nil {
		t.Fatal(err)
	}

	code, listOut := run(t, "rules", "list", "--home", home.Dir)
	if code != 0 || !strings.Contains(listOut, name) || !strings.Contains(listOut, "DS-A3-swallowed-error") {
		t.Fatalf("rules list: code=%d out=%s", code, listOut)
	}

	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	code, appOut := run(t, "rules", "approve", "--home", home.Dir, "--proposal", name, "--by", me.Username, "--why", "recurring across 3 runs")
	if code != 0 || !strings.Contains(appOut, "approved") {
		t.Fatalf("rules approve: code=%d out=%s", code, appOut)
	}

	eff, errs := deslop.EffectiveStatuses(home)
	if len(errs) != 0 || eff["DS-A3-swallowed-error"] != "blocking" {
		t.Fatalf("expected DS-A3-swallowed-error promoted to blocking, got eff=%v errs=%v", eff, errs)
	}
}

func TestCLIRulesJudgeRecordsStats(t *testing.T) {
	t.Parallel()
	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if code, out := run(t, "rules", "judge", "--home", home.Dir, "--rule", "DS-A3-swallowed-error", "--verdict", "confirm"); code != 0 || !strings.Contains(out, "confirm") {
		t.Fatalf("judge confirm: code=%d out=%s", code, out)
	}
	if code, out := run(t, "rules", "judge", "--home", home.Dir, "--rule", "DS-A3-swallowed-error", "--verdict", "dismiss"); code != 0 || !strings.Contains(out, "dismiss") {
		t.Fatalf("judge dismiss: code=%d out=%s", code, out)
	}
	if code, _ := run(t, "rules", "judge", "--home", home.Dir, "--rule", "DS-A3-swallowed-error", "--verdict", "bogus"); code == 0 {
		t.Fatal("invalid verdict must fail")
	}
	stats, err := deslop.LoadStats(home)
	if err != nil || stats["DS-A3-swallowed-error"].Kept != 1 || stats["DS-A3-swallowed-error"].Dismissed != 1 {
		t.Fatalf("stats = %+v, err = %v", stats, err)
	}
}
