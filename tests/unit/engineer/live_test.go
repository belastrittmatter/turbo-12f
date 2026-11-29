package engineer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

const (
	depsEnv = "T12_ENGINEER_DEPS"
	liveEnv = "T12_ENGINEER_LIVE"
)

const fixtureBrief = `# Task: slugify

### Requirement: SLUG-1 The system SHALL provide slugify(title) that returns a url slug.

#### Scenario: SLUG-1-S1 plain title
- **GIVEN** the title "Hello World"
- **WHEN** slugify is called
- **THEN** it returns "hello-world"

#### Scenario: SLUG-1-S2 punctuation and spacing
- **GIVEN** the title "  Rye & Sourdough: 100% Fresh!  "
- **WHEN** slugify is called
- **THEN** it returns "rye-sourdough-100-fresh"

The function lives in src/slug.ts as a named export. Put the tests in src/slug.test.ts.
`

type tsFixture struct {
	*world
	commands engineer.Commands
}

func newTSFixture(t *testing.T) *tsFixture {
	t.Helper()
	deps := os.Getenv(depsEnv)
	if deps == "" {
		t.Skipf("%s names a host node_modules with vitest and typescript; unset, so the real-sandbox tests are skipped", depsEnv)
	}
	root := t.TempDir()
	main := filepath.Join(root, "project")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q", "-b", "main")
	write(t, main, "package.json", `{"name":"bakery","private":true,"type":"module","scripts":{"build":"tsc -p tsconfig.json","test":"vitest run"}}`+"\n")
	write(t, main, "tsconfig.json", `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","strict":true,"noEmit":true,"skipLibCheck":true},"include":["src"]}`+"\n")
	write(t, main, ".gitignore", "node_modules\n")
	write(t, main, "src/index.ts", "export const version = \"1.0.0\";\n")
	write(t, main, "src/index.test.ts", "import { expect, test } from \"vitest\";\nimport { version } from \"./index\";\n\ntest(\"version\", () => {\n  expect(version).toBe(\"1.0.0\");\n});\n")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-qm", "base")
	wt := filepath.Join(root, "lane")
	git(t, main, "worktree", "add", "-q", "-b", "lane/slug", wt, "main")
	if err := os.Symlink(deps, filepath.Join(wt, "node_modules")); err != nil {
		t.Fatal(err)
	}
	home := recordtest.New(t)
	req := "r-live-0001"
	if _, err := home.Create(req, map[string]any{"title": "bakery"}); err != nil {
		t.Fatal(err)
	}
	return &tsFixture{world: &world{t: t, Main: main, Worktree: wt, Base: git(t, main, "rev-parse", "main"), Home: home, Request: req},
		commands: engineer.Commands{
			Build:     []string{"npx", "tsc", "-p", "tsconfig.json"},
			Typecheck: []string{"npx", "tsc", "-p", "tsconfig.json"},
			Unit:      []string{"npx", "vitest", "run"},
			UnitFiles: []string{"npx", "vitest", "run", "{files}"},
		}}
}

func (f *tsFixture) input() engineer.Input {
	return engineer.Input{
		Home: f.Home, Request: f.Request, Lane: "slug", Worktree: f.Worktree, BaseCommit: f.Base, Brief: fixtureBrief,
		Harness: "agy", FixAttempts: 2, DiffCapLines: 300, Commands: f.commands,
		TestGlobs: []string{"**/*.test.ts"}, SourceGlobs: []string{"src/**"},
		RequirementIDs: []string{"SLUG-1"}, ScenarioIDs: []string{"SLUG-1-S1", "SLUG-1-S2"},
	}
}

const slugSource = `export function slugify(title: string): string {
  return title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}
`

const slugTestBody = `import { expect, test } from "vitest";
import { slugify } from "./slug";

test("plain title", () => {
  expect(slugify("Hello World")).toBe("hello-world");
});

test("punctuation and spacing", () => {
  expect(slugify("  Rye & Sourdough: 100% Fresh!  ")).toBe("rye-sourdough-100-fresh");
});
`

func scripted(f *tsFixture, files map[string]string) func(omprpc.Spec) omprpc.Outcome {
	return func(spec omprpc.Spec) omprpc.Outcome {
		for rel, text := range files {
			write(f.t, spec.Dir, rel, text)
		}
		return accepted(spec, map[string]any{"summary": "adds slugify", "tests": []any{"src/slug.test.ts"},
			"requirements": []any{"SLUG-1"}, "scenarios": []any{"SLUG-1-S1", "SLUG-1-S2"}})
	}
}

func TestARealCageRunsVitestAndTscAndTellsGoodTestsFromTestsThatPassOnBase(t *testing.T) {
	t.Parallel()
	f := newTSFixture(t)
	in := f.input()
	in.Session = scripted(f, map[string]string{"src/slug.ts": slugSource, "src/slug.test.ts": slugTestBody})
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict %s: %+v", res.Verdict, res.Findings)
	}
	if res.Backend != "landlock" && res.Backend != "docker" {
		t.Fatalf("project commands ran under %q", res.Backend)
	}

	bad := newTSFixture(t)
	badIn := bad.input()
	badIn.FixAttempts = -1
	badIn.Session = scripted(bad, map[string]string{"src/slug.ts": slugSource,
		"src/slug.test.ts": "import { expect, test } from \"vitest\";\n\ntest(\"proves nothing\", () => {\n  expect(1 + 1).toBe(2);\n});\n"})
	res, err = engineer.Run(badIn)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || len(res.Findings) != 1 || res.Findings[0].ID != "engineer:fails-on-base:src/slug.test.ts" {
		t.Fatalf("a test that passes on base must be caught: %s %+v", res.Verdict, res.Findings)
	}
}

func TestARealAgySessionDeliversASlugifyFunctionWithTests(t *testing.T) {
	if os.Getenv(liveEnv) == "" {
		t.Skipf("%s unset: a live agy session costs money", liveEnv)
	}
	f := newTSFixture(t)
	in := f.input()
	if m := os.Getenv("T12_ENGINEER_MODEL"); m != "" {
		in.Model = m
	}
	in.Worktree, in.Image, in.Cage = laneCage(t, f)
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verdict %s, sessions %d, fix attempts %d, diff %d lines, candidate %s, backend %s", res.Verdict, res.Sessions, res.FixAttemptsUsed,
		res.DiffLines, res.Candidate, res.Backend)
	t.Logf("cost %+v", res.Cost)
	for _, ref := range res.Report.Evidence {
		if strings.HasSuffix(ref.Path, "session-1.transcript.jsonl") {
			data, err := f.Home.ReadBlob(f.Request, ref)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("transcript %d bytes, %d frames, %d guard denials", len(data), strings.Count(string(data), "\n"), strings.Count(string(data), `"decision":"deny"`)+strings.Count(string(data), "denied"))
			if out := os.Getenv("T12_ENGINEER_TRANSCRIPT"); out != "" {
				if err := os.WriteFile(out, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	t.Logf("summary: %s", res.Summary)
	for _, finding := range res.Findings {
		t.Logf("finding %s: %s", finding.ID, finding.Message)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict %s: status %q %+v", res.Verdict, res.SessionStatus, res.Findings)
	}
	if !strings.Contains(git(t, f.Worktree, "log", "--format=%s", f.Base+"..HEAD"), "engineer(slug)") {
		t.Fatal("the candidate is not committed on the lane branch")
	}
}

// The default node:26-bookworm image needs a Linux-built T12_ENGINEER_DEPS under docker.
func laneCage(t *testing.T, f *tsFixture) (string, string, *sandbox.Lane) {
	t.Helper()
	image := os.Getenv("T12_ENGINEER_IMAGE")
	if image == "" {
		image = "node:26-bookworm"
	}
	wt, err := filepath.EvalSymlinks(f.Worktree)
	if err != nil {
		t.Fatal(err)
	}
	deps, err := filepath.EvalSymlinks(filepath.Join(wt, "node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	common := git(t, wt, "rev-parse", "--path-format=absolute", "--git-common-dir")
	env, err := sandbox.VerificationEnv(f.Home.Dir, "lane-live")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := sandbox.StartLane(sandbox.LaneSpec{Image: image, Worktree: wt, VerifyHome: env["HOME"], TempDir: env["TMPDIR"],
		Env: env, ReadOnly: []string{common, deps}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lane.Stop() })
	return wt, image, lane
}
