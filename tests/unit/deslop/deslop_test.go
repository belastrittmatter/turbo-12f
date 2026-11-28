package deslop_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

func run(p deslop.Pack, files map[string]string) []deslop.Hit {
	var added []deslop.Added
	for path, text := range files {
		for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
			added = append(added, deslop.Added{Path: path, Line: i + 1, Text: line})
		}
	}
	return p.Check(added, files)
}

func TestEveryRuleCatchesItsFixturesAndOnlyThem(t *testing.T) {
	for _, stack := range []string{"typescript", "go", "python", "rust"} {
		t.Run(stack, func(t *testing.T) {
			p, err := deslop.LoadPack(stack)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range p.Rules {
				hitBy := func(files map[string]string) bool {
					return slices.ContainsFunc(run(p, files), func(h deslop.Hit) bool { return h.Rule == r.ID })
				}
				for i, f := range r.Fixtures.MustCatch {
					if !hitBy(f) {
						t.Errorf("%s misses must-catch fixture %d: %v", r.ID, i+1, f)
					}
				}
				for i, f := range r.Fixtures.MustNotCatch {
					if hitBy(f) {
						t.Errorf("%s fires on must-not-catch fixture %d: %v", r.ID, i+1, f)
					}
				}
				if r.Status != "advisory" || r.FindingSeverity() != record.ShouldFix {
					t.Errorf("%s: every rule starts advisory, so its hits are should-fix", r.ID)
				}
			}
		})
	}
}

func TestResolveStackNormalizesProductProse(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"": "typescript",
		"React with Optics components (Base UI) and Tailwind CSS, built by Vite; a Hono API on Cloudflare Workers, posts in D1, TypeScript strict, Vitest": "typescript",
		"Go":            "go",
		"Golang":        "go",
		"Python":        "python",
		"Django / Fast": "python",
		"Rust":          "rust",
		"Ruby / Jekyll": "typescript",
	}
	for raw, want := range cases {
		if got := deslop.ResolveStack(raw); got != want {
			t.Errorf("ResolveStack(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPromotionAndDemotionFollowTheThresholds(t *testing.T) {
	advisory, blocking := deslop.Rule{ID: "DS-A3-x", Status: "advisory"}, deslop.Rule{ID: "DS-A3-x", Status: "blocking"}
	for name, c := range map[string]struct {
		rule deslop.Rule
		s    deslop.Stats
		want bool
	}{
		"20 hits, 80% kept":     {advisory, deslop.Stats{Hits: 20, Kept: 8, Dismissed: 2}, true},
		"19 hits":               {advisory, deslop.Stats{Hits: 19, Kept: 19}, false},
		"20 hits, 70% kept":     {advisory, deslop.Stats{Hits: 20, Kept: 7, Dismissed: 3}, false},
		"30% of 10 dismissed":   {blocking, deslop.Stats{Hits: 10, Kept: 7, Dismissed: 3}, true},
		"25% of 12 dismissed":   {blocking, deslop.Stats{Hits: 12, Kept: 9, Dismissed: 3}, false},
		"3 of 9 is too few yet": {blocking, deslop.Stats{Hits: 9, Kept: 6, Dismissed: 3}, false},
	} {
		if got := deslop.Proposal(c.rule, c.s) != ""; got != c.want {
			t.Errorf("%s: proposal %t, want %t", name, got, c.want)
		}
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestARunReportsAdvisoryFindingsAndFixesDocDashesOnTheLane(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	write := func(rel, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Blog\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	write("README.md", "# Blog\nPosts load fast — even on phones.\n")
	write("src/save.ts", "export async function save() {\n  try { await put() } catch (e) {}\n}\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Base: base})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || len(res.Fixed) != 1 || res.Commit == "" {
		t.Fatalf("result %+v", res)
	}
	if readme, _ := os.ReadFile(filepath.Join(dir, "README.md")); !strings.Contains(string(readme), "Posts load fast, even on phones.") {
		t.Fatalf("README after the fix: %q", readme)
	}
	if head := git(t, dir, "rev-parse", "lane"); head != res.Commit || git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("the lane is at %s, want the fix %s, clean", head, res.Commit)
	}
	var rules []string
	for _, f := range res.Findings {
		rules = append(rules, f.Rule+"/"+f.Severity)
	}
	if !slices.Contains(rules, "DS-A3-swallowed-error/"+record.ShouldFix) {
		t.Fatalf("findings %v", rules)
	}
	stats, err := deslop.LoadStats(home)
	if err != nil || stats["DS-A3-swallowed-error"].Hits != 1 || stats["DS-F20-prose-words"].Hits != 1 {
		t.Fatalf("stats %+v %v", stats, err)
	}
	if _, err := deslop.Run(deslop.Input{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Base: base}); err != nil {
		t.Fatal(err)
	}
	if stats, err := deslop.LoadStats(home); err != nil || stats["DS-A3-swallowed-error"].Hits != 1 {
		t.Fatalf("a rerun of the same lane counted the same hit again: %+v %v", stats, err)
	}
}

func TestTheAgentPassJudgesTestLiteralsAndAddsShouldFixFindings(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	for rel, text := range map[string]string{
		"src/special.ts":       "export function isSpecial(t: string) {\n  if (t === 'Rye bread day') return true\n  return false\n}\n",
		"test/special.test.ts": "expect(isSpecial('Rye bread day')).toBe(true)\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var prompt string
	var refusals []string
	session := func(s omprpc.Spec) omprpc.Outcome {
		prompt = s.Prompt
		literal := regexp.MustCompile(`"id":"(ds-ds-b6-test-literal-[0-9a-f]+)"`).FindStringSubmatch(s.Prompt)
		if literal == nil {
			t.Fatalf("the prompt has no DS-B6 hit:\n%s", s.Prompt)
		}
		finding := map[string]any{"pattern": "over-built", "path": "src/special.ts", "lines": []any{1, 4},
			"what": "isSpecial wraps one comparison", "why": "a function for one literal check", "fix": "inline the check"}
		if ok, msg, _ := s.OnCall(deslop.AgentTool, map[string]any{"findings": []any{finding}, "literals": []any{}}); ok {
			t.Fatal("an answer without a verdict on the DS-B6 hit was accepted")
		} else {
			refusals = append(refusals, msg)
		}
		s.OnCall(deslop.AgentTool, map[string]any{"findings": []any{finding},
			"literals": []any{map[string]any{"id": literal[1], "verdict": "dismiss", "reason": "Rye bread day is the spec's own special day"}}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2}
	}
	res, err := deslop.Run(deslop.Input{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Base: base,
		Agent: &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"}})
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, f := range res.Findings {
		rules = append(rules, f.Rule+"/"+f.Severity)
	}
	if slices.Contains(rules, "DS-B6-test-literal/"+record.ShouldFix) || !slices.Contains(rules, "DS-agent-over-built/"+record.ShouldFix) {
		t.Fatalf("findings %v: the dismissed literal goes, the agent's finding is should-fix", rules)
	}
	if len(refusals) != 1 || !strings.Contains(refusals[0], "confirm or dismiss every DS-B6 hit") || !strings.Contains(prompt, "fake-success") {
		t.Fatalf("refusals %v", refusals)
	}
	if stats, _ := deslop.LoadStats(home); stats["DS-B6-test-literal"].Dismissed != 1 {
		t.Fatalf("stats %+v", stats)
	}
	reports, err := home.Reports("r-1")
	if err != nil || len(reports) == 0 {
		t.Fatalf("reports %v", err)
	}
	manifest := reports[len(reports)-1].Context
	if len(manifest) != 4 || manifest[0].Name != "deslop prompt" || manifest[0].SHA256 != record.ContextOf("", []byte(prompt)).SHA256 ||
		manifest[1].Name != deslop.AgentTool+" schema" || manifest[1].Bytes == 0 ||
		manifest[2].Name != "skill principle-subtract-before-you-add" || manifest[3].Name != "skill principle-laziness-protocol" {
		t.Fatalf("the report's context manifest does not name what the session was given: %+v", manifest)
	}
}

func TestACloneInTwoOtherFilesIsOneStableHitCountedOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	body := "const a = 1\nconst b = 2\nconst c = a + b\nconst d = c * 2\nconst e = d - a\n"
	write := func(rel, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/b.ts", body)
	write("src/c.ts", body)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	write("src/a.ts", body)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var first record.Finding
	for i := range 20 {
		res, err := deslop.Run(deslop.Input{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Base: base})
		if err != nil {
			t.Fatal(err)
		}
		var clones []record.Finding
		for _, f := range res.Findings {
			if f.Rule == "DS-D13-new-clone" {
				clones = append(clones, f)
			}
		}
		if len(clones) != 1 {
			t.Fatalf("run %d: clone findings %+v", i, clones)
		}
		if i == 0 {
			first = clones[0]
		} else if clones[0] != first {
			t.Fatalf("run %d: the clone finding changed between runs: %+v then %+v", i, first, clones[0])
		}
	}
	if !strings.Contains(first.Message, "also in src/b.ts") {
		t.Errorf("the clone should name the first other file in path order: %s", first.Message)
	}
	if stats, err := deslop.LoadStats(home); err != nil || stats["DS-D13-new-clone"].Hits != 1 {
		t.Fatalf("the same clone was counted again: %+v %v", stats, err)
	}
}

func TestMultiStackDeslopRunAndVerdictsAcrossAllScriptedRules(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	write := func(rel, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app/test_service.py", "assert special('Rye bread day')\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")
	write("app/service.py", "def run(title):\n    if title == 'Rye bread day':\n        return True\n    try:\n        save()\n    except Exception: pass\n")
	write("app/test_helpers.py", "def test_helper():\n    except Exception: pass\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-py", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	session := func(s omprpc.Spec) omprpc.Outcome {
		lit := regexp.MustCompile(`"id":"(ds-ds-b6-test-literal-[0-9a-f]+)"`).FindStringSubmatch(s.Prompt)
		swallowed := regexp.MustCompile(`"id":"(ds-ds-a3-swallowed-error-[0-9a-f]+)"`).FindStringSubmatch(s.Prompt)
		if lit == nil || swallowed == nil {
			t.Fatalf("missing expected hits in prompt:\n%s", s.Prompt)
		}
		s.OnCall(deslop.AgentTool, map[string]any{
			"findings": []any{},
			"verdicts": []any{
				map[string]any{"id": lit[1], "verdict": "dismiss", "reason": "domain value"},
				map[string]any{"id": swallowed[1], "verdict": "confirm", "reason": "swallows save error"},
			},
		})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	res, err := deslop.Run(deslop.Input{
		Home: home, Request: "r-py", Lane: "t1", Worktree: dir, Base: base,
		Stack: "Python", SourceGlobs: []string{"app/**/*.py"}, TestGlobs: []string{"app/test_*.py"},
		Agent: &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 1 || res.Findings[0].Rule != "DS-A3-swallowed-error" || res.Findings[0].Path != "app/service.py" {
		t.Fatalf("findings = %+v", res.Findings)
	}
	stats, err := deslop.LoadStats(home)
	if err != nil || stats["DS-B6-test-literal"].Dismissed != 1 || stats["DS-A3-swallowed-error"].Kept != 1 {
		t.Fatalf("stats = %+v, err=%v", stats, err)
	}
}
