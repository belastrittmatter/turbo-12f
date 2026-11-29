package codereview_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

func TestMain(m *testing.M) { os.Exit(privatetmp.Run(m)) }

const req = "r-review"

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newInputWith(t *testing.T, baseFiles, candFiles map[string]string, stack string, planFiles []codereview.PlanFile, testGlobs []string, testCmds [][]string) codereview.Input {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for rel, text := range baseFiles {
		write(t, dir, rel, text)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	for rel, text := range candFiles {
		write(t, dir, rel, text)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	return codereview.Input{Home: home, Request: req, Lane: "lane-1", Worktree: dir, Base: base, Title: "bakery blog",
		Criteria: []string{"R1: the home page lists posts"}, TestCommands: testCmds,
		PlanFiles: planFiles, TestGlobs: testGlobs, Stack: stack}
}

func newInput(t *testing.T, extra map[string]string) codereview.Input {
	t.Helper()
	cand := map[string]string{"src/a.ts": "export const a = 2 + SENTINEL_DIFF_LINE\n"}
	for rel, text := range extra {
		cand[rel] = text
	}
	return newInputWith(t,
		map[string]string{
			"src/a.ts":          "export const a = 1\n",
			"package.json":      `{"dependencies": {"hono": "4"}}`,
			"package-lock.json": `{"packages": {"node_modules/hono": {}}}`,
		},
		cand,
		"Hono / Cloudflare Workers / TypeScript",
		[]codereview.PlanFile{{Path: "src/a.ts", Why: "the list"}},
		[]string{"test/**/*.test.ts"},
		[][]string{{"npx", "vitest", "run"}},
	)
}

type call struct {
	tool string
	args map[string]any
}

func answering(captured *omprpc.Spec, calls ...call) func(omprpc.Spec) omprpc.Outcome {
	return func(spec omprpc.Spec) omprpc.Outcome {
		*captured = spec
		out := omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2}
		for _, c := range calls {
			ok, msg, final := spec.OnCall(c.tool, c.args)
			out.Calls = append(out.Calls, omprpc.Call{Tool: c.tool, Args: c.args, OK: ok, Message: msg})
			if final {
				break
			}
		}
		return out
	}
}

var twoHypotheses = []any{"the list is sorted newest first", "an empty list shows a message"}

func review(verdict string, prior []any, findings ...map[string]any) call {
	list := []any{}
	for _, f := range findings {
		list = append(list, f)
	}
	if prior == nil {
		prior = []any{}
	}
	return call{codereview.ToolName, map[string]any{"hypotheses": twoHypotheses, "prior": prior, "findings": list, "verdict": verdict}}
}

func finding(id, axis, rule, severity string, lines ...int) map[string]any {
	return map[string]any{"id": id, "axis": axis, "rule": rule, "severity": severity, "path": "src/a.ts", "lines": []any{lines[0], lines[1]},
		"what": "The constant a.", "problem": "a(-1) returns -1.", "fix": "Clamp at 0.", "skip": "Lists show negative counts."}
}

func reports(t *testing.T, in codereview.Input) []record.RoleReport {
	t.Helper()
	reps, err := in.Home.Reports(req)
	if err != nil {
		t.Fatal(err)
	}
	return reps
}

func options(session func(omprpc.Spec) omprpc.Outcome) codereview.Options {
	return codereview.Options{Session: session, BunBin: "/usr/bin/bun", Environ: []string{"PATH=/usr/bin", "ANTHROPIC_API_KEY=secret", "KEEP=1"}}
}

func TestSkipWritesAPassReportWithoutASession(t *testing.T) {
	in := newInput(t, nil)
	res, err := codereview.Run(in, codereview.Options{Skip: true, Session: func(omprpc.Spec) omprpc.Outcome {
		t.Error("a session ran although Skip is set")
		return omprpc.Outcome{}
	}})
	if err != nil || res.Verdict != codereview.Approve || !res.Skipped || reports(t, in)[0].Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestAnApprovedReviewOverAgyCarriesThePacksAndTheHypotheses(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	var schema, guard []byte
	run := answering(&spec, review("approve", nil, finding("R9", "standards", "ts-names", record.Note, 1, 1)))
	res, err := codereview.Run(in, options(func(s omprpc.Spec) omprpc.Outcome {
		for i, a := range s.Argv {
			if a == "--json-schema" {
				schema, _ = os.ReadFile(s.Argv[i+1])
			}
		}
		for _, kv := range s.Env {
			if v, ok := strings.CutPrefix(kv, "T12_GUARD_POLICY="); ok {
				guard, _ = os.ReadFile(v)
			}
		}
		return run(s)
	}))
	if err != nil || res.Verdict != codereview.Approve || len(res.Findings) != 1 || len(res.Hypotheses) != 2 {
		t.Fatalf("%v, result %+v", err, res)
	}
	for _, want := range []string{"SENTINEL_DIFF_LINE", "R1: the home page lists posts", "Earlier findings first", `"rule_packs"`, "lean-speculative"} {
		if !strings.Contains(spec.Prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if !strings.Contains(string(schema), `"code_review"`) || !strings.Contains(string(schema), `"sec-raw-html"`) {
		t.Errorf("schema %s", schema)
	}
	var policy map[string]any
	if err := json.Unmarshal(guard, &policy); err != nil || policy["no_tests"] != true {
		t.Errorf("guard policy %s, %v", guard, err)
	}
	rep := reports(t, in)[0]
	if rep.Verdict != record.Pass || rep.Stub || len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, "If we skip it: Lists show negative counts.") ||
		!strings.Contains(strings.Join(rep.Did, " "), "the list is sorted newest first") {
		t.Fatalf("report %+v", rep)
	}
}

func TestTheFactoryRefusesABadAnswerAndTheSessionRetries(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	oneHypothesis := review("approve", nil)
	oneHypothesis.args["hypotheses"] = []any{"only one"}
	res, err := codereview.Run(in, options(answering(&spec,
		oneHypothesis,
		review("changes-requested", nil, finding("S1", "spec", "spec", record.ShouldFix, 1, 1)),
		review("approve", nil, finding("S1", "spec", "spec", record.Blocking, 1, 1)),
		review("changes-requested", nil, finding("S1", "spec", "spec", record.Blocking, 1, 1)),
	)))
	if err != nil || res.Verdict != codereview.ChangesRequested || len(res.Blocking()) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestAChangedFileNoPlanNamesAndAnInventedPackageBlockWhateverTheReviewerSays(t *testing.T) {
	in := newInput(t, map[string]string{
		"b.ts":                   "export const b = 1\n",
		"test/a.test.ts":         "test('a', () => {})\n",
		"e2e/steps/home.ts":      "export {}\n",
		"package.json":           `{"dependencies": {"hono": "4", "left-padz": "1"}}`,
		"e2e/features/x.feature": "Feature: x\n",
	})
	in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: "package.json"})
	var spec omprpc.Spec
	res, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, f := range res.Blocking() {
		rules = append(rules, f.Rule+" "+f.Path)
	}
	if res.Verdict != codereview.ChangesRequested || strings.Join(rules, ",") != "invented-dependency package.json" {
		t.Fatalf("blocking %v, verdict %s", rules, res.Verdict)
	}
	var notes []string
	for _, f := range res.Findings {
		if f.Severity == record.Note {
			notes = append(notes, f.Rule+" "+f.Path)
		}
	}
	if strings.Join(notes, ",") != "unrequested b.ts" {
		t.Fatalf("expected unrequested b.ts as note, got %v", notes)
	}
	if !strings.Contains(spec.Prompt, "unrequested b.ts") {
		t.Error("the reviewer is not told what the scripts found")
	}
}

func TestUnplannedFileAloneAllowsApprovalUnlessReviewerBlocksIt(t *testing.T) {
	t.Parallel()
	in := newInput(t, map[string]string{"b.ts": "export const b = 1\n"})
	var spec omprpc.Spec

	res, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != codereview.Approve || len(res.Blocking()) != 0 {
		t.Fatalf("expected approval with no blocking findings, got verdict=%s blocking=%+v", res.Verdict, res.Blocking())
	}
	if len(res.Findings) != 1 || res.Findings[0].Rule != "unrequested" || res.Findings[0].Severity != record.Note || res.Findings[0].Path != "b.ts" {
		t.Fatalf("expected 1 note unrequested finding for b.ts, got %+v", res.Findings)
	}

	res2, err := codereview.Run(in, options(answering(&spec,
		review("changes-requested", nil, finding("U1", "standards", "unrequested", record.Blocking, 1, 1)),
	)))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Verdict != codereview.ChangesRequested || len(res2.Blocking()) != 1 || res2.Blocking()[0].Rule != "unrequested" {
		t.Fatalf("expected blocking unrequested finding when reviewer blocks, got verdict=%s blocking=%+v", res2.Verdict, res2.Blocking())
	}
}

func TestAReReviewChecksTheEarlierFindingsFirst(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	if _, err := codereview.Run(in, options(answering(&spec, review("changes-requested", nil, finding("B1", "standards", "ts-null-path", record.Blocking, 1, 1))))); err != nil {
		t.Fatal(err)
	}
	fixed := []any{map[string]any{"id": "B1", "status": "fixed", "evidence": "a.ts:1 clamps"}}
	notFixed := []any{map[string]any{"id": "B1", "status": "not-fixed", "evidence": "a.ts:1"}}
	res, err := codereview.Run(in, options(answering(&spec,
		review("approve", nil),
		review("approve", notFixed),
		review("approve", fixed),
	)))
	if err != nil || res.Verdict != codereview.Approve || len(res.Prior) != 1 || res.Prior[0].Status != "fixed" {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(spec.Prompt, `"prior_findings":[{"finding"`) {
		t.Errorf("the re-review prompt lacks the earlier finding")
	}
}

func TestAReReviewDoesNotCarryTheScriptFindingsOfTheEarlierReview(t *testing.T) {
	t.Parallel()
	in := newInput(t, map[string]string{
		"b.ts":         "export const b = 1\n",
		"package.json": `{"dependencies": {"hono": "4", "left-padz": "1"}}`,
	})
	in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: "package.json"})
	var spec omprpc.Spec
	if res, err := codereview.Run(in, options(answering(&spec, review("approve", nil)))); err != nil || res.Verdict != codereview.ChangesRequested {
		t.Fatalf("first review: %v %+v", err, res)
	}
	res, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
	if err != nil || len(res.Prior) != 0 || !strings.Contains(spec.Prompt, `"prior_findings":[]`) {
		t.Fatalf("the script finding came back as a prior finding to answer: %v %+v\n%s", err, res.Prior, spec.Prompt)
	}
}

func TestFindingsOfOneRuleOnOverlappingLinesAreOne(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	res, err := codereview.Run(in, options(answering(&spec, review("changes-requested", nil,
		finding("D1", "standards", "ts-async", record.Blocking, 1, 3),
		finding("D2", "standards", "ts-async", record.Blocking, 2, 4),
		finding("D3", "standards", "ts-async", record.Blocking, 9, 9)))))
	if err != nil || len(res.Findings) != 2 || res.Findings[0].ID != "D1" || res.Findings[1].ID != "D3" {
		t.Fatalf("%v %+v", err, res.Findings)
	}
}

func TestASessionThatEndsWithoutAnAnswerIsABlockedReportAndAnError(t *testing.T) {
	for _, status := range []string{omprpc.StatusTimeout, omprpc.StatusRateLimited, omprpc.StatusNoCall} {
		in := newInput(t, nil)
		res, err := codereview.Run(in, options(func(omprpc.Spec) omprpc.Outcome {
			return omprpc.Outcome{Status: status, Detail: "gave up"}
		}))
		if err == nil || res.Verdict != "" || res.RateLimited != (status == omprpc.StatusRateLimited) {
			t.Fatalf("%s: err %v, result %+v", status, err, res)
		}
		rep := reports(t, in)[0]
		if rep.Verdict != record.Blocked || len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, "gave up") {
			t.Fatalf("%s: report %+v", status, rep)
		}
	}
}

func TestOmpHarnessMountsTheCodeReviewHostToolAndACostCap(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	opt := options(answering(&spec, review("approve", nil)))
	opt.Harness, opt.Model = "omp", "some-model"
	res, err := codereview.Run(in, opt)
	if err != nil || res.Verdict != codereview.Approve {
		t.Fatalf("%v %+v", err, res)
	}
	if len(spec.HostTools) != 1 || spec.HostTools[0]["name"] != codereview.ToolName {
		t.Errorf("host tools %v", spec.HostTools)
	}
	if spec.MaxCost == nil || *spec.MaxCost != codereview.DefaultMaxCostUSD {
		t.Errorf("cost cap %v", spec.MaxCost)
	}
}

func TestRunNeedsItsInputs(t *testing.T) {
	in := newInput(t, nil)
	in.Base = ""
	if _, err := codereview.Run(in, codereview.Options{}); err == nil {
		t.Error("no base: want an error")
	}
	if _, err := codereview.Run(codereview.Input{}, codereview.Options{Skip: true}); err == nil {
		t.Error("no home: want an error")
	}
	in = newInput(t, nil)
	if _, err := codereview.Run(in, codereview.Options{Harness: "other", Session: func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{} }}); err == nil {
		t.Error("unknown harness: want an error")
	}
}

func TestEveryRulePackLoadsWithUniqueRuleIDs(t *testing.T) {
	packs, err := codereview.Packs()
	if err != nil || len(packs) < 4 {
		t.Fatalf("%v, %d packs", err, len(packs))
	}
	seen := map[string]string{}
	for _, p := range packs {
		for _, r := range p.Rules {
			if prev, dup := seen[r.ID]; dup || r.Check == "" || (r.Severity != record.Blocking && r.Severity != record.ShouldFix && r.Severity != record.Note) {
				t.Errorf("pack %s rule %+v (also in %s)", p.ID, r, prev)
			}
			seen[r.ID] = p.ID
		}
	}
}

func TestTheReportRecordsTheModelAndTheReasoningTheSessionUsed(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	opt := options(answering(&spec, review("approve", nil)))
	opt.Harness, opt.Model, opt.Thinking = "omp", "some-model", "high"
	if _, err := codereview.Run(in, opt); err != nil {
		t.Fatal(err)
	}
	if c := reports(t, in)[0].Cost; c.Model != "some-model" || c.Thinking != "high" {
		t.Errorf("cost %+v", c)
	}

	inOmpDefault := newInput(t, nil)
	optOmpDefault := options(answering(&spec, review("approve", nil)))
	optOmpDefault.Harness, optOmpDefault.Model = "omp", "some-model"
	if _, err := codereview.Run(inOmpDefault, optOmpDefault); err != nil {
		t.Fatal(err)
	}
	if c := reports(t, inOmpDefault)[0].Cost; c.Model != "some-model" || c.Thinking != "" {
		t.Errorf("omp harness-default cost %+v, want empty thinking", c)
	}

	inAgy := newInput(t, nil)
	if _, err := codereview.Run(inAgy, options(answering(&spec, review("approve", nil)))); err != nil {
		t.Fatal(err)
	}
	if c := reports(t, inAgy)[0].Cost; c.Harness != "agy" || c.Model != "gemini-4-neon" || c.Thinking != "medium" {
		t.Errorf("default agy cost %+v, want gemini-4-neon + medium", c)
	}
}

func TestPromptCarriesScopeNotesOnlyWhenSet(t *testing.T) {
	in := newInput(t, nil)
	var without omprpc.Spec
	if _, err := codereview.Run(in, options(answering(&without, review("approve", nil)))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(without.Prompt, `"scope_notes"`) {
		t.Fatalf("prompt unexpectedly carried empty scope_notes:\n%s", without.Prompt)
	}

	in2 := newInput(t, nil)
	in2.ScopeNotes = "  Strategist notes: owns schema seam; UI lives in sibling t1-2  "
	var withNotes omprpc.Spec
	if _, err := codereview.Run(in2, options(answering(&withNotes, review("approve", nil)))); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withNotes.Prompt, `"scope_notes":"Strategist notes: owns schema seam; UI lives in sibling t1-2"`) &&
		!strings.Contains(withNotes.Prompt, `"scope_notes": "Strategist notes: owns schema seam; UI lives in sibling t1-2"`) {
		t.Fatalf("prompt lacks trimmed scope_notes:\n%s", withNotes.Prompt)
	}
}

func newRepoInput(t *testing.T, baseFiles, candFiles map[string]string, planned []string) codereview.Input {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for rel, text := range baseFiles {
		write(t, dir, rel, text)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	for rel, text := range candFiles {
		write(t, dir, rel, text)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var plan []codereview.PlanFile
	for _, p := range planned {
		plan = append(plan, codereview.PlanFile{Path: p, Why: "planned"})
	}
	return codereview.Input{
		Home: home, Request: req, Lane: "lane-1", Worktree: dir, Base: base, Title: "multi-stack",
		Criteria: []string{"R1: works"}, PlanFiles: plan, TestGlobs: []string{"tests/**"},
	}
}

func TestMultiLockfileUnrequestedAndInventedDependencies(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		baseFiles    map[string]string
		candFiles    map[string]string
		planned      []string
		wantBlocking []string
	}{
		{
			name: "bun jsonc lockfile allows resolved deps and pairs with package.json",
			baseFiles: map[string]string{
				"package.json": `{"dependencies":{"hono":"4"}}`,
				"bun.lock":     `{"lockfileVersion":1,"packages":{"hono":["hono@4.0.0","",{},""]}}`,
			},
			candFiles: map[string]string{
				"package.json": `{"dependencies":{"hono":"4","@acme/sdk":"1.0"}}`,
				"bun.lock":     "{\n  // trailing commas and comments\n  \"lockfileVersion\": 1,\n  \"packages\": {\n    \"hono\": [\"hono@4.0.0\", \"\", {}, \"\"],\n    \"@acme/sdk\": [\"@acme/sdk@1.0.0\", \"\", {}, \"\"],\n  },\n}\n",
			},
			planned: []string{"package.json"},
		},
		{
			name: "pnpm v9 and yarn berry lockfiles resolve added deps",
			baseFiles: map[string]string{
				"package.json":   `{"dependencies":{}}`,
				"pnpm-lock.yaml": "lockfileVersion: '9.0'\npackages: {}\n",
			},
			candFiles: map[string]string{
				"package.json":   `{"dependencies":{"zod":"3","@scope/ui":"1"}}`,
				"pnpm-lock.yaml": "lockfileVersion: '9.0'\npackages:\n  'zod@3.23.0':\n    resolution: {integrity: sha512-x}\n  '@scope/ui@1.0.0':\n    resolution: {integrity: sha512-y}\n",
			},
			planned: []string{"package.json"},
		},
		{
			name: "yarn berry lockfile resolves added deps",
			baseFiles: map[string]string{
				"package.json": `{"dependencies":{}}`,
				"yarn.lock":    "__metadata:\n  version: 8\n",
			},
			candFiles: map[string]string{
				"package.json": `{"dependencies":{"zod":"3","@babel/core":"7"}}`,
				"yarn.lock":    "__metadata:\n  version: 8\n\n\"zod@npm:^3\":\n  version: 3.23.0\n\n\"@babel/core@npm:^7, @babel/core@npm:^7.1\":\n  version: 7.24.0\n",
			},
			planned: []string{"package.json"},
		},
		{
			name: "go mod ignores local replace and blocks missing from go.sum",
			baseFiles: map[string]string{
				"go.mod": "module example.com/app\n\ngo 1.24\n",
			},
			candFiles: map[string]string{
				"go.mod": "module example.com/app\n\ngo 1.24\n\nrequire (\n\texample.com/real v1.0.0\n\texample.com/local v0.0.0\n\texample.com/fake v0.1.0\n)\n\nreplace example.com/local => ./local\n",
				"go.sum": "example.com/real v1.0.0 h1:abc=\nexample.com/real v1.0.0/go.mod h1:def=\n",
			},
			planned:      []string{"go.mod"},
			wantBlocking: []string{"invented-dependency go.mod"},
		},
		{
			name: "cargo toml checks all dep sections, skips path deps, and pairs Cargo.lock",
			baseFiles: map[string]string{
				"Cargo.toml": "[package]\nname = \"app\"\nversion = \"0.1.0\"\n",
				"Cargo.lock": "version = 3\n",
			},
			candFiles: map[string]string{
				"Cargo.toml": "[package]\nname = \"app\"\nversion = \"0.1.0\"\n\n[dependencies]\nserde = \"1\"\nlocal_lib = { path = \"../local\" }\nrenamed = { package = \"tokio\", version = \"1\" }\n\n[dev-dependencies]\nfake-crate = \"0.1\"\n\n[workspace.dependencies]\ntracing = \"0.1\"\n",
				"Cargo.lock": "version = 3\n\n[[package]]\nname = \"serde\"\nversion = \"1.0.0\"\n\n[[package]]\nname = \"tokio\"\nversion = \"1.0.0\"\n\n[[package]]\nname = \"tracing\"\nversion = \"0.1.0\"\n",
			},
			planned:      []string{"Cargo.toml"},
			wantBlocking: []string{"invented-dependency Cargo.toml"},
		},
		{
			name: "pyproject toml normalizes PEP 503 names against uv.lock",
			baseFiles: map[string]string{
				"pyproject.toml": "[project]\nname = \"app\"\ndependencies = []\n",
				"uv.lock":        "version = 1\n",
			},
			candFiles: map[string]string{
				"pyproject.toml": "[project]\nname = \"app\"\ndependencies = [\"My_Pkg.Core[extra]>=1.0\", \"ghost-pkg>=0.1\"]\n",
				"uv.lock":        "version = 1\n\n[[package]]\nname = \"my-pkg-core\"\nversion = \"1.0.0\"\n",
			},
			planned:      []string{"pyproject.toml"},
			wantBlocking: []string{"invented-dependency pyproject.toml"},
		},
		{
			name: "pyproject toml without any python lockfile does not false-positive",
			baseFiles: map[string]string{
				"pyproject.toml": "[project]\nname = \"app\"\ndependencies = []\n",
			},
			candFiles: map[string]string{
				"pyproject.toml": "[project]\nname = \"app\"\ndependencies = [\"requests>=2.31\"]\n",
			},
			planned: []string{"pyproject.toml"},
		},
		{
			name: "Pipfile.lock pairs with Pipfile in unrequested check",
			baseFiles: map[string]string{
				"Pipfile":      "[[source]]\n",
				"Pipfile.lock": "{}",
			},
			candFiles: map[string]string{
				"Pipfile":      "[[source]]\n[packages]\n",
				"Pipfile.lock": "{\"_meta\":{}}\n",
			},
			planned: []string{"Pipfile"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := newRepoInput(t, tc.baseFiles, tc.candFiles, tc.planned)
			var spec omprpc.Spec
			res, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range res.Blocking() {
				got = append(got, f.Rule+" "+f.Path)
			}
			if strings.Join(got, ",") != strings.Join(tc.wantBlocking, ",") {
				t.Fatalf("blocking = %v, want %v", got, tc.wantBlocking)
			}
		})
	}
}

func TestPacksAndRulesFilterByStack(t *testing.T) {
	t.Parallel()

	captureRun := func(t *testing.T, in codereview.Input) ([]string, []string, []string) {
		t.Helper()
		var spec omprpc.Spec
		var schemaBytes []byte
		run := answering(&spec, review("approve", nil))
		res, err := codereview.Run(in, options(func(s omprpc.Spec) omprpc.Outcome {
			for i, a := range s.Argv {
				if a == "--json-schema" {
					schemaBytes, _ = os.ReadFile(s.Argv[i+1])
				}
			}
			return run(s)
		}))
		if err != nil || res.Verdict != codereview.Approve {
			t.Fatalf("codereview.Run(%q): err=%v res=%+v", in.Stack, err, res)
		}
		const marker = "\n--- context (JSON) ---\n"
		_, rawJSON, ok := strings.Cut(spec.Prompt, marker)
		if !ok {
			t.Fatalf("prompt lacks JSON context marker")
		}
		var ctx struct {
			RulePacks []map[string]any `json:"rule_packs"`
		}
		if err := json.NewDecoder(strings.NewReader(rawJSON)).Decode(&ctx); err != nil {
			t.Fatalf("decode prompt JSON: %v", err)
		}
		var packIDs, promptRuleIDs []string
		for _, p := range ctx.RulePacks {
			if _, leaked := p["stacks"]; leaked {
				t.Errorf("prompt leaked stacks on pack %v", p["id"])
			}
			if _, leaked := p["exclude_stacks"]; leaked {
				t.Errorf("prompt leaked exclude_stacks on pack %v", p["id"])
			}
			if id, _ := p["id"].(string); id != "" {
				packIDs = append(packIDs, id)
			}
			rules, _ := p["rules"].([]any)
			for _, item := range rules {
				r, _ := item.(map[string]any)
				if _, leaked := r["stacks"]; leaked {
					t.Errorf("prompt leaked stacks on rule %v", r["id"])
				}
				if _, leaked := r["exclude_stacks"]; leaked {
					t.Errorf("prompt leaked exclude_stacks on rule %v", r["id"])
				}
				if id, _ := r["id"].(string); id != "" {
					promptRuleIDs = append(promptRuleIDs, id)
				}
			}
		}
		var schemaDoc struct {
			Properties struct {
				Args struct {
					Properties struct {
						Findings struct {
							Items struct {
								Properties struct {
									Rule struct {
										Enum []string `json:"enum"`
									} `json:"rule"`
								} `json:"properties"`
							} `json:"items"`
						} `json:"findings"`
					} `json:"properties"`
				} `json:"args"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(schemaBytes, &schemaDoc); err != nil {
			t.Fatalf("decode schema JSON: %v", err)
		}
		return packIDs, promptRuleIDs, schemaDoc.Properties.Args.Properties.Findings.Items.Properties.Rule.Enum
	}

	assertRules := func(t *testing.T, name string, promptRules, schemaRules, wantIn, wantOut []string) {
		t.Helper()
		for _, id := range wantIn {
			if !slices.Contains(promptRules, id) {
				t.Errorf("%s: prompt rules %v missing %s", name, promptRules, id)
			}
			if !slices.Contains(schemaRules, id) {
				t.Errorf("%s: schema rules %v missing %s", name, schemaRules, id)
			}
		}
		for _, id := range wantOut {
			if slices.Contains(promptRules, id) {
				t.Errorf("%s: prompt rules %v unexpectedly include %s", name, promptRules, id)
			}
			if slices.Contains(schemaRules, id) {
				t.Errorf("%s: schema rules %v unexpectedly include %s", name, schemaRules, id)
			}
		}
	}

	blogCat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("effect typescript", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		in.Stack = "Effect / TypeScript"
		packs, promptRules, schemaRules := captureRun(t, in)
		if !slices.Contains(packs, "typescript") {
			t.Errorf("missing typescript pack in %v", packs)
		}
		assertRules(t, "Effect / TypeScript", promptRules, schemaRules,
			[]string{"ts-async", "lean-forwarder"},
			[]string{"lean-speculative", "lean-state"},
		)
	})

	t.Run("effect cloudflare workers typescript", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		in.Stack = "Effect / Cloudflare Workers / TypeScript"
		_, promptRules, schemaRules := captureRun(t, in)
		assertRules(t, "Effect / Cloudflare Workers / TypeScript", promptRules, schemaRules,
			[]string{"ts-async", "lean-forwarder", "lean-state"},
			[]string{"lean-speculative"},
		)
	})

	t.Run("catalogue web-blog prose stack", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		in.Stack = blogCat.Project.Stack
		_, promptRules, schemaRules := captureRun(t, in)
		assertRules(t, "web-blog prose", promptRules, schemaRules,
			[]string{"ts-async", "lean-speculative", "lean-state"},
			nil,
		)
	})

	t.Run("collision guard avoids web workers and motion effects", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		in.Stack = "Web Workers / motion effects / TypeScript"
		_, promptRules, schemaRules := captureRun(t, in)
		assertRules(t, "collision guard", promptRules, schemaRules,
			[]string{"ts-async", "lean-speculative"},
			[]string{"lean-state"},
		)
	})

	t.Run("go excludes typescript pack and workers rules", func(t *testing.T) {
		t.Parallel()
		in := newInputWith(t,
			map[string]string{"src/main.go": "package main\nfunc main() {}\n"},
			map[string]string{"src/main.go": "package main\nfunc main() { println(1) }\n"},
			"Go",
			[]codereview.PlanFile{{Path: "src/main.go", Why: "entrypoint"}},
			[]string{"**/*_test.go"},
			[][]string{{"go", "test", "./..."}},
		)
		packs, promptRules, schemaRules := captureRun(t, in)
		if slices.Contains(packs, "typescript") {
			t.Errorf("Go: packs unexpectedly include typescript: %v", packs)
		}
		assertRules(t, "Go", promptRules, schemaRules,
			[]string{"lean-speculative", "lean-forwarder"},
			[]string{"ts-async", "ts-null-path", "lean-state"},
		)
	})

	t.Run("plain javascript nodejs keeps typescript pack without workers rule", func(t *testing.T) {
		t.Parallel()
		in := newInputWith(t,
			map[string]string{
				"src/a.js":          "export const a = 1\n",
				"package.json":      `{"dependencies": {"express": "5"}}`,
				"package-lock.json": `{"packages": {"node_modules/express": {}}}`,
			},
			map[string]string{"src/a.js": "export const a = 2\n"},
			"Express / Node.js",
			[]codereview.PlanFile{{Path: "src/a.js", Why: "handler"}},
			[]string{"test/**/*.test.js"},
			[][]string{{"node", "--test"}},
		)
		packs, promptRules, schemaRules := captureRun(t, in)
		if !slices.Contains(packs, "typescript") {
			t.Errorf("Express / Node.js: missing typescript pack in %v", packs)
		}
		assertRules(t, "Express / Node.js", promptRules, schemaRules,
			[]string{"ts-async", "ts-null-path", "ts-migration", "ts-status", "lean-speculative", "lean-forwarder"},
			[]string{"lean-state"},
		)
	})

	t.Run("pre-pr stored stack detects workers from worktree", func(t *testing.T) {
		t.Parallel()
		in := newInputWith(t,
			map[string]string{
				"src/a.ts":          "export const a = 1\n",
				"wrangler.jsonc":    "{}\n",
				"package.json":      `{"dependencies": {"hono": "4"}}`,
				"package-lock.json": `{"packages": {"node_modules/hono": {}}}`,
			},
			map[string]string{"src/a.ts": "export const a = 2\n"},
			"Hono / TypeScript",
			[]codereview.PlanFile{{Path: "src/a.ts", Why: "worker"}},
			[]string{"test/**/*.test.ts"},
			[][]string{{"npx", "vitest", "run"}},
		)
		packs, promptRules, schemaRules := captureRun(t, in)
		if !slices.Contains(packs, "typescript") {
			t.Errorf("pre-PR Workers: missing typescript pack in %v", packs)
		}
		assertRules(t, "pre-PR Workers", promptRules, schemaRules,
			[]string{"ts-async", "lean-speculative", "lean-state"},
			nil,
		)
	})

	t.Run("pre-pr plain js workers repo keeps typescript pack and lean-state", func(t *testing.T) {
		t.Parallel()
		in := newInputWith(t,
			map[string]string{
				"src/a.js":          "export const a = 1\n",
				"package.json":      `{"dependencies": {"hono": "4"}, "devDependencies": {"wrangler": "^4.0.0"}}`,
				"package-lock.json": `{"packages": {"node_modules/hono": {}, "node_modules/wrangler": {}}}`,
			},
			map[string]string{"src/a.js": "export const a = 2\n"},
			"Hono / Node.js",
			[]codereview.PlanFile{{Path: "src/a.js", Why: "worker"}},
			[]string{"test/**/*.test.js"},
			[][]string{{"node", "--test"}},
		)
		packs, promptRules, schemaRules := captureRun(t, in)
		if !slices.Contains(packs, "typescript") {
			t.Errorf("pre-PR JS Workers: missing typescript pack in %v", packs)
		}
		assertRules(t, "pre-PR JS Workers", promptRules, schemaRules,
			[]string{"ts-async", "ts-null-path", "ts-migration", "ts-status", "lean-speculative", "lean-state"},
			nil,
		)
	})

	t.Run("pre-pr stored stack detects effect from package json", func(t *testing.T) {
		t.Parallel()
		in := newInputWith(t,
			map[string]string{
				"src/a.ts":          "export const a = 1\n",
				"package.json":      `{"dependencies": {"effect": "^3.14.0"}}`,
				"package-lock.json": `{"packages": {"node_modules/effect": {}}}`,
			},
			map[string]string{"src/a.ts": "export const a = 2\n"},
			"React / TypeScript",
			[]codereview.PlanFile{{Path: "src/a.ts", Why: "service"}},
			[]string{"test/**/*.test.ts"},
			[][]string{{"npx", "vitest", "run"}},
		)
		_, promptRules, schemaRules := captureRun(t, in)
		assertRules(t, "pre-PR Effect", promptRules, schemaRules,
			[]string{"ts-async", "lean-forwarder"},
			[]string{"lean-speculative", "lean-state"},
		)
	})

	t.Run("empty stack keeps full matching packs for backward compatibility", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		in.Stack = ""
		packs, promptRules, schemaRules := captureRun(t, in)
		if !slices.Contains(packs, "typescript") {
			t.Errorf("empty stack: missing typescript pack in %v", packs)
		}
		assertRules(t, "empty stack", promptRules, schemaRules,
			[]string{"ts-async", "ts-null-path", "ts-migration", "ts-status", "lean-speculative", "lean-forwarder", "lean-state"},
			nil,
		)
	})
}
