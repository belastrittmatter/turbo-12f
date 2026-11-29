package deslop_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func TestEveryPackRuleMapsToKnownManifestoPrinciplesAndChecksNonCodeArtifacts(t *testing.T) {
	t.Parallel()
	for _, stack := range []string{"typescript", "go", "python", "rust"} {
		pack, err := deslop.LoadPack(stack)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range pack.Rules {
			if len(r.Manifesto) == 0 {
				t.Errorf("%s/%s has no manifesto tags", stack, r.ID)
			}
			for _, id := range r.Manifesto {
				if _, ok := manifesto.Lookup(id); !ok {
					t.Errorf("%s/%s references unknown manifesto id %q", stack, r.ID, id)
				}
			}
		}
	}

	hits, err := deslop.CheckProse("openspec/changes/blog/proposal.md", "It is important to note that this section describes a seamless workflow.\n")
	if err != nil {
		t.Fatal(err)
	}
	var hitRules []string
	for _, h := range hits {
		hitRules = append(hitRules, h.Rule)
	}
	if !slices.Contains(hitRules, "DS-F19-narration-filler") || !slices.Contains(hitRules, "DS-F20-prose-words") {
		t.Fatalf("expected non-code narration and promo slop hits, got %+v", hits)
	}

	cleanHits, err := deslop.CheckProse("README.md", "Send a POST request to publish a post.\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(cleanHits) != 0 {
		t.Fatalf("clean domain prose produced false hits: %+v", cleanHits)
	}
}

func TestFreshBaselineHasZeroFindingsAndNoFalseProposals(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "posts.ts"), []byte("export function countPosts(items: string[]) { return items.length }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.ts"), []byte("import { countPosts } from './posts'\nvoid countPosts(['a'])\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "clean")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-fresh", map[string]any{"title": "clean"}); err != nil {
		t.Fatal(err)
	}
	acceptClean := func(s omprpc.Spec) omprpc.Outcome {
		s.OnCall(deslop.AgentTool, map[string]any{"findings": []any{}, "literals": []any{}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-fresh", Lane: "t1", Worktree: dir, Base: base,
		Agent: &readonlysession.Options{Session: acceptClean, BunBin: "/usr/bin/bun"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || len(res.Findings) != 0 || len(res.Proposals) != 0 || len(res.ProposalErrors) != 0 {
		t.Fatalf("expected clean baseline, got %+v", res)
	}
	props, errs, err := deslop.GuardrailProposals(home)
	if err != nil || len(errs) != 0 || len(props) != 0 {
		t.Fatalf("expected no guardrail proposals on fresh project, got props=%+v errs=%v err=%v", props, errs, err)
	}
}

func TestAgentSessionFailureAndCorruptProposalAreExplicitlyRecorded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "work.ts"), []byte("// workaround for broken state\nexport const ok = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-fail", map[string]any{"title": "fail"}); err != nil {
		t.Fatal(err)
	}
	propDir := filepath.Join(home.Dir, "proposals")
	if err := os.MkdirAll(propDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(propDir, "guardrail-broken.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	brokenHarness := readonlysession.Options{Harness: "missing-harness-bin", Session: func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: "error", Detail: errors.New("harness crashed").Error()}
	}, BunBin: "/usr/bin/bun"}
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-fail", Lane: "t1", Worktree: dir, Base: base, Agent: &brokenHarness})
	if err != nil {
		t.Fatal(err)
	}
	if res.AgentStatus != "failed" || len(res.ProposalErrors) == 0 {
		t.Fatalf("expected agent failed status and proposal parse error recorded, got %+v", res)
	}
	if len(res.Findings) == 0 || !strings.Contains(res.Findings[0].Message, "Manifesto #6") {
		t.Fatalf("expected DS-A4 finding tagged with Manifesto #6, got %+v", res.Findings)
	}
	reports, err := home.Reports("r-fail")
	if err != nil || len(reports) == 0 {
		t.Fatalf("reports %v", err)
	}
	notDone := strings.Join(reports[len(reports)-1].NotDone, "\n")
	if !strings.Contains(notDone, "five-minute agent pass failed to run") || !strings.Contains(notDone, "Guardrail proposal record problem") {
		t.Fatalf("expected explicit failed agent pass and proposal errors in report NotDone, got:\n%s", notDone)
	}
}

func TestRecurringSlopGeneratesProposalStaysAdvisoryAndPromotesOnApproval(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "bad.ts"), []byte("export async function loadRows(db: any) {\n  return db.all().catch(() => [])\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.ts"), []byte("import { loadRows } from './bad'\nvoid loadRows\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		reqID := "r-rec-" + string(rune('0'+i))
		if _, err := home.Create(reqID, map[string]any{"title": "req"}); err != nil {
			t.Fatal(err)
		}
		res, err := deslop.Run(deslop.Input{Home: home, Request: reqID, Lane: "t1", Worktree: dir, Base: base})
		if err != nil {
			t.Fatal(err)
		}
		if res.Verdict != record.Pass {
			t.Fatalf("run %d must remain advisory/non-blocking before operator approval, got %s", i, res.Verdict)
		}
	}

	props, errs, err := deslop.GuardrailProposals(home)
	if err != nil || len(errs) != 0 || len(props) != 1 {
		t.Fatalf("expected 1 recurring guardrail proposal, got props=%+v errs=%v err=%v", props, errs, err)
	}
	var propName string
	for k, p := range props {
		propName = k
		if p.Status != deslop.StatusProposed || !slices.Contains(p.Manifesto, "#21") {
			t.Fatalf("unexpected guardrail proposal %+v", p)
		}
	}

	if _, err := home.Create("r-rec-4", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	stillAdvisory, err := deslop.Run(deslop.Input{Home: home, Request: "r-rec-4", Lane: "t1", Worktree: dir, Base: base})
	if err != nil || stillAdvisory.Verdict != record.Pass {
		t.Fatalf("unapproved proposal must stay non-blocking, got verdict=%s err=%v", stillAdvisory.Verdict, err)
	}

	if _, err := deslop.DecideGuardrail(home, propName, true, "operator", "recurring empty catch across 3 runs"); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-rec-5", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	nowBlocking, err := deslop.Run(deslop.Input{Home: home, Request: "r-rec-5", Lane: "t1", Worktree: dir, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	if nowBlocking.Verdict != record.Fail || nowBlocking.Findings[0].Severity != record.Blocking {
		t.Fatalf("promoted guardrail must block future hits, got %+v", nowBlocking)
	}
}

func TestApprovedPromotionBlocksShouldFixRulesAndSyncGuardrailsUsesEffectiveStatus(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "work.ts"), []byte("// workaround for type check\nexport const ok = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	promoteName := deslop.GuardrailName(deslop.ActionPromote, "DS-A4-additive-workaround")
	t1 := time.Now().UTC().Add(-time.Hour)
	if err := deslop.SaveGuardrailProposal(home, promoteName, deslop.GuardrailProposal{
		Name: promoteName, Kind: "guardrail-slop", Rule: "DS-A4-additive-workaround", Action: deslop.ActionPromote,
		Manifesto: []string{"#21", "#6"}, Hits: 20, Runs: 3, Propose: "Promote DS-A4",
		Status: deslop.StatusProposed, Written: t1, Evidence: []string{"r-1", "r-2", "r-3"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := deslop.DecideGuardrail(home, promoteName, true, "operator", "block workarounds"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJSON(filepath.Join(home.Dir, "deslop", "stats.json"), map[string]deslop.Stats{
		"DS-A4-additive-workaround": {Hits: 20, Kept: 18, Dismissed: 2, Requests: []string{"r-1", "r-2", "r-3"}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := home.Create("r-promote-sf", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-promote-sf", Lane: "t1", Worktree: dir, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || len(res.Findings) == 0 || res.Findings[0].Severity != record.Blocking {
		t.Fatalf("promoted should-fix rule must block, got verdict=%s findings=%+v", res.Verdict, res.Findings)
	}
	if len(res.Proposals) != 0 {
		t.Fatalf("already-promoted rule must not emit duplicate promotion proposals, got %+v", res.Proposals)
	}

	if err := store.SaveJSON(filepath.Join(home.Dir, "deslop", "stats.json"), map[string]deslop.Stats{
		"DS-A4-additive-workaround": {Hits: 25, Kept: 6, Dismissed: 6, Requests: []string{"r-1", "r-2", "r-3"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-demote-sf", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	demoteRes, err := deslop.Run(deslop.Input{Home: home, Request: "r-demote-sf", Lane: "t1", Worktree: dir, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	if len(demoteRes.Proposals) != 1 || demoteRes.Proposals[0].Action != deslop.ActionDemote {
		t.Fatalf("expected demotion proposal for promoted blocking rule with >25%% dismissed, got %+v", demoteRes.Proposals)
	}
	if _, err := deslop.DecideGuardrail(home, demoteRes.Proposals[0].Name, true, "operator", "too many false positives"); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-after-demote", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	afterDemote, err := deslop.Run(deslop.Input{Home: home, Request: "r-after-demote", Lane: "t1", Worktree: dir, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	if afterDemote.Verdict != record.Pass || len(afterDemote.Findings) == 0 || afterDemote.Findings[0].Severity != record.ShouldFix {
		t.Fatalf("demoted rule must return to advisory should-fix, got verdict=%s findings=%+v", afterDemote.Verdict, afterDemote.Findings)
	}
}

func TestDismissedTestLiteralsDoNotAccumulateHitsOrTriggerGuardrailProposals(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	if err := os.MkdirAll(filepath.Join(dir, "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test", "special.test.ts"), []byte("expect('Rye bread day').toBeTruthy()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")

	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "special.ts"), []byte("export function isSpecial(title: string) {\n  return title === 'Rye bread day'\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.ts"), []byte("import { isSpecial } from './special'\nvoid isSpecial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dismissSession := func(s omprpc.Spec) omprpc.Outcome {
		m := regexp.MustCompile(`"id":"(ds-ds-b6-test-literal-[0-9a-f]+)"`).FindStringSubmatch(s.Prompt)
		if m == nil {
			t.Fatalf("missing DS-B6 hit id in prompt:\n%s", s.Prompt)
		}
		s.OnCall(deslop.AgentTool, map[string]any{
			"findings": []any{},
			"literals": []any{map[string]any{"id": m[1], "verdict": "dismiss", "reason": "domain literal"}},
		})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	for _, reqID := range []string{"r-lit-1", "r-lit-2", "r-lit-3"} {
		if _, err := home.Create(reqID, map[string]any{"title": "req"}); err != nil {
			t.Fatal(err)
		}
		res, err := deslop.Run(deslop.Input{
			Home: home, Request: reqID, Lane: "t1", Worktree: dir, Base: base,
			Agent: &readonlysession.Options{Session: dismissSession, BunBin: "/usr/bin/bun"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Findings) != 0 {
			t.Fatalf("expected dismissed literal removed from findings, got %+v", res.Findings)
		}
	}

	stats, err := deslop.LoadStats(home)
	if err != nil {
		t.Fatal(err)
	}
	litStats := stats["DS-B6-test-literal"]
	if litStats.Hits != 0 || len(litStats.Requests) != 0 || litStats.Dismissed != 3 {
		t.Fatalf("expected 0 hits, 0 requests, 3 dismissed for DS-B6-test-literal, got %+v", litStats)
	}
	if props, errs, err := deslop.GuardrailProposals(home); err != nil || len(errs) != 0 || len(props) != 0 {
		t.Fatalf("dismissed literals must not create guardrail proposals, got props=%+v errs=%v err=%v", props, errs, err)
	}
}

func TestApprovedAddGuardBlocksAgentPatternPreventsDuplicatesAndSurfacesEscapedGuardrail(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.ts"), []byte("export const a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agentGuard := deslop.GuardrailName(deslop.ActionAddGuard, "DS-agent-over-built")
	if err := deslop.SaveGuardrailProposal(home, agentGuard, deslop.GuardrailProposal{
		Name: agentGuard, Kind: "guardrail-slop", Rule: "DS-agent-over-built", Action: deslop.ActionAddGuard,
		Manifesto: []string{"#21", "#5"}, Hits: 3, Runs: 3, Propose: "Block over-built wrappers",
		Status: deslop.StatusProposed, Written: time.Now().UTC().Add(-time.Hour), Evidence: []string{"r-1", "r-2", "r-3"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := deslop.DecideGuardrail(home, agentGuard, true, "operator", "enforce over-built guard"); err != nil {
		t.Fatal(err)
	}
	escGuard := deslop.GuardrailName("escaped", "missing-validation")
	if err := deslop.SaveGuardrailProposal(home, escGuard, deslop.GuardrailProposal{
		Name: escGuard, Kind: "guardrail-escaped-defect", Rule: "escaped:missing-validation", Action: deslop.ActionAddGuard,
		Manifesto: []string{"#21", "#6"}, Hits: 2, Runs: 2, Propose: "Check input validation boundaries",
		Status: deslop.StatusProposed, Written: time.Now().UTC(), Evidence: []string{"r-1", "r-2"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := deslop.DecideGuardrail(home, escGuard, true, "operator", "watch input bounds"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJSON(filepath.Join(home.Dir, "deslop", "stats.json"), map[string]deslop.Stats{
		"DS-agent-over-built": {Hits: 3, Requests: []string{"r-1", "r-2", "r-3"}},
	}); err != nil {
		t.Fatal(err)
	}

	eff, errs := deslop.EffectiveStatuses(home)
	if len(errs) != 0 || eff["DS-agent-over-built"] != "blocking" || eff["escaped:missing-validation"] != "blocking" {
		t.Fatalf("effective = %v, errs = %v", eff, errs)
	}

	if _, err := home.Create("r-guard", map[string]any{"title": "req"}); err != nil {
		t.Fatal(err)
	}
	var prompt string
	res, err := deslop.Run(deslop.Input{
		Home: home, Request: "r-guard", Lane: "t1", Worktree: dir, Base: base,
		Agent: &readonlysession.Options{
			BunBin: "/usr/bin/bun",
			Session: func(s omprpc.Spec) omprpc.Outcome {
				prompt = s.Prompt
				s.OnCall(deslop.AgentTool, map[string]any{
					"findings": []any{map[string]any{
						"pattern": "over-built", "path": "src/app.ts", "lines": []any{1, 1},
						"what": "extra wrapper", "why": "one-caller abstraction", "fix": "inline",
					}},
				})
				return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail {
		t.Fatalf("approved DS-agent-over-built guardrail must fail verdict, got %s", res.Verdict)
	}
	if len(res.Proposals) != 0 {
		t.Fatalf("already-active ActionAddGuard must not emit duplicate proposal: %+v", res.Proposals)
	}
	if !strings.Contains(prompt, "escaped:missing-validation") {
		t.Fatalf("prompt lacks active escaped guardrail:\n%s", prompt)
	}
	var hasBlockingAgent, hasEscapedNote bool
	for _, f := range res.Findings {
		if f.Rule == "DS-agent-over-built" && f.Severity == record.Blocking {
			hasBlockingAgent = true
		}
		if f.Rule == "escaped:missing-validation" && f.Severity == record.Note {
			hasEscapedNote = true
		}
	}
	if !hasBlockingAgent || !hasEscapedNote {
		t.Fatalf("findings = %+v (want blocking DS-agent-over-built and note escaped:missing-validation)", res.Findings)
	}
	reports, err := home.Reports("r-guard")
	if err != nil || len(reports) == 0 || !strings.Contains(strings.Join(reports[len(reports)-1].NotDone, "\n"), "escaped:missing-validation") {
		t.Fatalf("report NotDone must surface escaped guardrail note: %+v %v", reports, err)
	}
}
