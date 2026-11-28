package contextcreator_test

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
)

// The fixtures are FactoryBench's (internal/contextbench/fixtures/changes in the Factory-Bench repository):
// the same good folder and the same bad variants, so the factory's gates 1 to 3 give the verdicts the bench's do.
const fixtures = "testdata/changes"

type expect struct {
	Gate1         bool `json:"gate1"`
	Gate2         bool `json:"gate2"`
	Gate3         bool `json:"gate3"`
	VagueWarnings int  `json:"vague_warnings"`
}

type variant struct {
	name   string
	folder *change.Folder
	expect expect
}

// loadVariants builds the fixture folders: base/ is a good change folder, and every variants/<name>/ holds
// expect.json, an optional overlay/ (files that replace or add to the base) and an optional delete.txt (one
// base path per line to remove).
func loadVariants(t *testing.T) []variant {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(fixtures, "variants"))
	if err != nil {
		t.Fatal(err)
	}
	var out []variant
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		vdir := filepath.Join(fixtures, "variants", e.Name())
		f, err := change.ReadDir(filepath.Join(fixtures, "base"))
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(vdir, "delete.txt")); err == nil {
			for p := range strings.FieldsSeq(string(b)) {
				delete(f.Files, p)
			}
		}
		if _, err := os.Stat(filepath.Join(vdir, "overlay")); err == nil {
			ov, err := change.ReadDir(filepath.Join(vdir, "overlay"))
			if err != nil {
				t.Fatal(err)
			}
			maps.Copy(f.Files, ov.Files)
		}
		delete(f.Files, ".keep")
		var ex expect
		b, err := os.ReadFile(filepath.Join(vdir, "expect.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &ex); err != nil {
			t.Fatal(err)
		}
		out = append(out, variant{e.Name(), f, ex})
	}
	slices.SortFunc(out, func(a, b variant) int { return cmp.Compare(a.name, b.name) })
	return out
}

func TestGatesOnKnownGoodAndBadFolders(t *testing.T) {
	t.Parallel()
	vs := loadVariants(t)
	if len(vs) < 10 {
		t.Fatalf("only %d fixtures", len(vs))
	}
	for _, v := range vs {
		g := change.Check(v.folder, true)
		got := expect{Gate1: g.Gate1, Gate2: g.Gate2, Gate3: g.Gate3, VagueWarnings: len(g.VagueWarnings)}
		if got != v.expect {
			t.Errorf("%s: got %+v, want %+v\nfailures: %s", v.name, got, v.expect, strings.Join(g.Failures, "\n  "))
		}
		if !g.Passed() && len(g.Failures) == 0 {
			t.Errorf("%s: a failed gate has no message", v.name)
		}
		for _, f := range g.Failures {
			if !strings.HasPrefix(f, "gate ") {
				t.Errorf("%s: failure %q does not name its gate", v.name, f)
			}
		}
	}
}

func TestGate1OnlyAppliesOnAFirstRun(t *testing.T) {
	t.Parallel()
	for _, v := range loadVariants(t) {
		if v.name != "no-project" {
			continue
		}
		if g := change.Check(v.folder, false); !g.Gate1 {
			t.Error("gate 1 must not apply when a project frame exists")
		}
		g := change.Check(v.folder, true)
		if g.Gate1 || len(g.Failures) != 1 || g.Failures[0] != "gate 1: first run but project.md is missing" {
			t.Errorf("gate 1 on a first run without project.md: %+v", g.Failures)
		}
	}
}

func TestVagueWordsAreWarningsOnly(t *testing.T) {
	t.Parallel()
	for _, v := range loadVariants(t) {
		if v.name != "good-vague" {
			continue
		}
		g := change.Check(v.folder, true)
		if !g.Passed() || len(g.VagueWarnings) != 1 || !strings.Contains(g.VagueWarnings[0], "properly") {
			t.Errorf("vague warnings %v, passed %v", g.VagueWarnings, g.Passed())
		}
	}
	for _, w := range []string{"properly", "fast", "quickly", "easily", "etc.", "appropriate", "user-friendly", "supports", "handle"} {
		f := change.New()
		f.Set("specs/a/spec.md", "## ADDED Requirements\n\n### Requirement: R\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** the app is "+w+" here\n")
		if g := change.Check(f, false); len(g.VagueWarnings) != 1 {
			t.Errorf("vague word %q is not caught: %v", w, g.VagueWarnings)
		}
	}
	f := change.New()
	f.Set("specs/a/spec.md", "## ADDED Requirements\n\n### Requirement: R\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** the sender is shown\n")
	if g := change.Check(f, false); len(g.VagueWarnings) != 0 {
		t.Errorf("false positive: %v", g.VagueWarnings)
	}
}

func TestRequirementsAreNumberedAcrossSpecsAndNestedCapabilitiesCount(t *testing.T) {
	t.Parallel()
	f := change.New()
	spec := func(names ...string) string {
		s := "## ADDED Requirements\n\n"
		for _, n := range names {
			s += "### Requirement: " + n + "\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** b\n\n"
		}
		return s
	}
	f.Set("specs/b/spec.md", spec("B1"))
	f.Set("specs/a/spec.md", spec("A1", "A2"))
	f.Set("specs/a/notes.md", spec("ignored"))
	f.Set("specs/sinks/margince/spec.md", spec("M1"))
	reqs := f.Requirements()
	if len(reqs) != 4 || reqs[0].Name != "A1" || reqs[1].ID != "R2" || reqs[2].Name != "B1" || reqs[3].Capability != "sinks/margince" || reqs[3].ID != "R4" {
		t.Errorf("%+v", reqs)
	}
	if !strings.Contains(change.Index(reqs), "R3: specs/b/spec.md :: ADDED :: B1") {
		t.Errorf("index:\n%s", change.Index(reqs))
	}
}

func TestEveryFailureOfAFolderIsListedAtOnce(t *testing.T) {
	t.Parallel()
	f := change.New()
	f.Set("proposal.md", "## Why\nx\n")
	f.Set("specs/a/spec.md", "### Requirement: Loose\nThe app does x.\n\n## ADDED Requirements\n\n### Requirement: Thin\nSomething.\n")
	g := change.Check(f, true)
	want := []string{"gate 1: project.md is missing", "required file map.md is missing", "required file decisions.md is missing",
		"requirement R1 (specs/a/spec.md, \"Loose\") is outside", "requirement R2 (specs/a/spec.md, \"Thin\") has neither SHALL nor MUST",
		"R2 (specs/a/spec.md, \"Thin\") has no **Scope fence:**", "R2 (specs/a/spec.md, \"Thin\") has no #### Scenario:"}
	text := strings.Join(g.Failures, "\n")
	for _, w := range want {
		if !strings.Contains(strings.ReplaceAll(text, "first run but ", ""), w) {
			t.Errorf("failures lack %q:\n%s", w, text)
		}
	}
}

func TestValidateFilesRefusesUnsafeAndInconsistentPaths(t *testing.T) {
	t.Parallel()
	file := func(p string) change.File { return change.File{Path: p, Content: "x"} }
	for name, c := range map[string]struct {
		files []change.File
		want  string
	}{
		"absolute":        {[]change.File{file("/etc/passwd")}, "must be relative"},
		"parent":          {[]change.File{file("../x.md")}, "stay inside the folder"},
		"inside parent":   {[]change.File{file("a/../../x.md")}, "must be clean"},
		"backslash":       {[]change.File{file(`a\b.md`)}, "forward slashes"},
		"empty":           {[]change.File{file("")}, "empty path"},
		"twice":           {[]change.File{file("a.md"), file("a.md")}, `"a.md" appears twice`},
		"file and folder": {[]change.File{file("specs"), file("specs/a/spec.md")}, `"specs" is a file and also the folder of "specs/a/spec.md"`},
	} {
		if err := change.ValidateFiles(c.files); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if err := change.ValidateFiles([]change.File{file("proposal.md"), file("specs/a/spec.md")}); err != nil {
		t.Errorf("a good folder: %v", err)
	}
}

func TestAFolderRendersAndRoundTripsThroughADirectory(t *testing.T) {
	t.Parallel()
	f := change.New()
	f.Set("proposal.md", "## Why\nx\n")
	f.Set("specs/a/spec.md", "spec\n")
	f.Set("blob.bin", "a\x00b")
	dir := t.TempDir()
	if err := f.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	back, err := change.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(back.Paths(), ",") != "blob.bin,proposal.md,specs/a/spec.md" || back.Files["specs/a/spec.md"] != "spec\n" {
		t.Errorf("round trip: %v", back.Paths())
	}
	r := f.Render()
	if !strings.Contains(r, "=== proposal.md ===\n## Why\nx\n") || !strings.Contains(r, "(binary file, 3 bytes)") {
		t.Errorf("render:\n%s", r)
	}
}

func baseFolder(t *testing.T) *change.Folder {
	t.Helper()
	f, err := change.ReadDir(filepath.Join(fixtures, "base"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCriteriaAreOneGivenWhenThenSentencePerScenario(t *testing.T) {
	t.Parallel()
	f := change.New()
	f.Set("specs/a/spec.md", `## ADDED Requirements

### Requirement: Unticking stops messages
The app SHALL stop.
**Scope fence:** x

#### Scenario: with a given
- **GIVEN** the chat "Sales" is ticked.
- **WHEN** the user unticks it
- **THEN** 3 messages are never sent
- **AND** sent ones stay

#### Scenario: no given
- **WHEN** the user ticks again
- **THEN** messages flow  again

## REMOVED Requirements

### Requirement: Send everything
**Reason:** r
**Migration:** m
**Effect on existing data:** Messages already sent stay in the CRM.
`)
	got := change.Criteria(f.Requirements())
	want := []string{
		`Given the chat "Sales" is ticked, when the user unticks it, then 3 messages are never sent, and sent ones stay`,
		`Given the requirement "Unticking stops messages", when the user ticks again, then messages flow again`,
		`Given the requirement "Send everything" is removed, when existing data from before the removal is used, then Messages already sent stay in the CRM`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("criteria:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	skip := change.SkipSpecsCriteria("cc-1", "## What Changes\n- Upgrade the library.\n- Rename the module.\n")
	if len(skip) != 2 || skip[0] != `Given the change "cc-1", when it is built, then Upgrade the library` {
		t.Errorf("skip_specs criteria: %q", skip)
	}
	if got := change.SkipSpecsCriteria("cc-1", ""); len(got) != 1 || !strings.Contains(got[0], "tests pass") {
		t.Errorf("skip_specs with no What Changes: %q", got)
	}
}

func TestCapabilitiesComeFromTheProposalInOrder(t *testing.T) {
	t.Parallel()
	proposal := "## Why\nx\n\n## Capabilities\n- chat-picker: untick\n* `outbox` (modified): count\n- sinks/margince: more\n- Not a name: skipped\n- chat-picker: again\n  - nested-bullet: skipped\n\n## Impact\ny\n"
	if got := strings.Join(change.Capabilities(proposal), ","); got != "chat-picker,outbox,sinks/margince" {
		t.Errorf("capabilities %s", got)
	}
	if got := change.CapabilityLine(proposal, "chat-picker"); got != "untick" {
		t.Errorf("line %q", got)
	}
	if change.Capabilities("## Why\nx\n") != nil {
		t.Error("capabilities of a proposal with no section")
	}
}

const living = `# chat-picker

Intro.

## Requirements

### Requirement: First one
The app SHALL do one.

#### Scenario: s
- **WHEN** a
- **THEN** b

### Requirement: Second one
The app SHALL do two.

#### Scenario: s
- **WHEN** c
- **THEN** d

## Notes

Keep this.
`

func delta(t *testing.T, text string) []change.Requirement {
	t.Helper()
	f := change.New()
	f.Set("specs/chat-picker/spec.md", text)
	return f.Requirements()
}

func TestFoldAddsModifiesAndRemovesRequirements(t *testing.T) {
	t.Parallel()
	d := delta(t, `## ADDED Requirements

### Requirement: Third one
The app SHALL do three.

#### Scenario: s
- **WHEN** e
- **THEN** f

## MODIFIED Requirements

### Requirement: first  ONE
The app SHALL do one, differently.

#### Scenario: s2
- **WHEN** g
- **THEN** h

## REMOVED Requirements

### Requirement: Second one
**Reason:** r
**Migration:** m
**Effect on existing data:** none
`)
	got, err := change.Fold(living, "chat-picker", d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# chat-picker\n\nIntro.\n\n## Requirements\n", "### Requirement: first  ONE\nThe app SHALL do one, differently.",
		"#### Scenario: s2", "### Requirement: Third one\nThe app SHALL do three.", "## Notes\n\nKeep this.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("folded spec lacks %q:\n%s", want, got)
		}
	}
	for _, gone := range []string{"The app SHALL do one.\n", "Second one", "do two"} {
		if strings.Contains(got, gone) {
			t.Errorf("folded spec still has %q:\n%s", gone, got)
		}
	}
	if strings.Index(got, "Third one") > strings.Index(got, "## Notes") {
		t.Errorf("an ADDED requirement landed after the next section:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n") || strings.Contains(got, "\n\n\n") {
		t.Errorf("spacing:\n%q", got)
	}
}

func TestFoldCreatesANewLivingSpec(t *testing.T) {
	t.Parallel()
	d := delta(t, "## ADDED Requirements\n\n### Requirement: Only\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** b\n")
	got, err := change.Fold("", "chat-picker", d)
	if err != nil {
		t.Fatal(err)
	}
	want := "# chat-picker\n\n## Requirements\n\n### Requirement: Only\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** b\n"
	if got != want {
		t.Errorf("new spec:\n%q\nwant\n%q", got, want)
	}
	again, err := change.Fold(got, "chat-picker", delta(t, "## MODIFIED Requirements\n\n### Requirement: Only\nThe app SHALL y.\n"))
	if err != nil || !strings.Contains(again, "SHALL y.") || strings.Contains(again, "SHALL x.") {
		t.Errorf("modify after create: %v\n%s", err, again)
	}
}

func TestFoldRefusesANameThatIsNotThereOrIsThereAlready(t *testing.T) {
	t.Parallel()
	d := delta(t, `## MODIFIED Requirements

### Requirement: Missing one
The app SHALL x.

## REMOVED Requirements

### Requirement: Also missing
**Reason:** r
**Migration:** m
**Effect on existing data:** none

## ADDED Requirements

### Requirement: First one
The app SHALL x.
`)
	_, err := change.Fold(living, "chat-picker", d)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{`REMOVED requirement "Also missing" is not in the living spec of chat-picker`,
		`MODIFIED requirement "Missing one" is not in the living spec of chat-picker`, `ADDED requirement "First one" is already in the living spec`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if _, err := change.Fold("", "new-cap", delta(t, "## REMOVED Requirements\n\n### Requirement: X\n**Reason:** r\n")); err == nil {
		t.Error("a REMOVED requirement of a new spec")
	}
}

func TestTheBaseFixtureFoldsIntoANewSpec(t *testing.T) {
	t.Parallel()
	reqs := baseFolder(t).Requirements()
	got, err := change.Fold("", "relay", []change.Requirement{reqs[0]})
	if err != nil || !strings.Contains(got, "### Requirement: Unticking a chat stops new messages") || !strings.Contains(got, "- **AND** messages from that chat already in the CRM stay there") {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestFoldKeepsAHeadingThatIsNoRequirementWhereItIsWhenTheRequirementBeforeItGoes(t *testing.T) {
	t.Parallel()
	spec := "# chat-picker\n\n## Requirements\n\n### Requirement: First one\nThe app SHALL do one.\n\n### Requirement: Second one\nThe app SHALL do two.\n\n" +
		"#### Scenario: s\n- **WHEN** c\n- **THEN** d\n\n### Notes\n\nKeep this.\n\n### Requirement: Third one\nThe app SHALL do three.\n"
	d := delta(t, "## REMOVED Requirements\n\n### Requirement: Second one\n**Reason:** r\n**Migration:** m\n**Effect on existing data:** none\n\n"+
		"## MODIFIED Requirements\n\n### Requirement: Third one\nThe app SHALL do three, differently.\n")
	got, err := change.Fold(spec, "chat-picker", d)
	if err != nil {
		t.Fatal(err)
	}
	want := "# chat-picker\n\n## Requirements\n\n### Requirement: First one\nThe app SHALL do one.\n\n### Notes\n\nKeep this.\n\n" +
		"### Requirement: Third one\nThe app SHALL do three, differently.\n"
	if got != want {
		t.Errorf("folded spec:\n%q\nwant\n%q", got, want)
	}
	// The same goes for the last requirement: a MODIFIED one keeps the heading after it.
	got, err = change.Fold(spec, "chat-picker", delta(t, "## MODIFIED Requirements\n\n### Requirement: Second one\nThe app SHALL do two, differently.\n"))
	if err != nil || !strings.Contains(got, "### Notes\n\nKeep this.") || strings.Contains(got, "#### Scenario: s\n- **WHEN** c") {
		t.Errorf("modify before a heading: %v\n%s", err, got)
	}
}

func TestFoldRefusesTheSameRequirementTwiceInOneSectionOfADelta(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"modified": "## MODIFIED Requirements\n\n### Requirement: First one\nThe app SHALL a.\n\n### Requirement: first  one\nThe app SHALL b.\n",
		"added":    "## ADDED Requirements\n\n### Requirement: Fourth\nThe app SHALL a.\n\n### Requirement: Fourth\nThe app SHALL b.\n",
	} {
		_, err := change.Fold(living, "chat-picker", delta(t, text))
		if err == nil || !strings.Contains(err.Error(), "appears twice in the delta") || strings.Contains(err.Error(), "already in the living spec") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
