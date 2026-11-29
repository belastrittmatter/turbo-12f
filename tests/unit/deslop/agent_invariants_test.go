package deslop_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

func TestAnAgentSessionThatEndsWithoutAnAnswerIsReportedAndNeverBlocks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "save.ts"), []byte("export async function save() {\n  try { await put() } catch (e) {}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home := recordtest.New(t)
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	silent := func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{Status: "timeout", Turns: 9} }
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Base: base,
		Agent: &readonlysession.Options{Session: silent, BunBin: "/usr/bin/bun"}})
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, f := range res.Findings {
		rules = append(rules, f.Rule+"/"+f.Severity)
	}
	if res.Verdict != record.Pass || !slices.Contains(rules, "DS-A3-swallowed-error/"+record.ShouldFix) {
		t.Fatalf("verdict %s, findings %v", res.Verdict, rules)
	}
	reports, err := home.Reports("r-1")
	if err != nil || len(reports) == 0 {
		t.Fatalf("reports %v", err)
	}
	if notDone := strings.Join(reports[len(reports)-1].NotDone, " "); !strings.Contains(notDone, "ended without an answer (timeout)") {
		t.Fatalf("the report does not say the agent pass went unchecked: %q", notDone)
	}
}
