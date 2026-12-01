package spec_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func bakery() spec.Change {
	return spec.Change{
		ID:      "bakery-blog",
		Title:   "A blog for the bakery",
		Project: "Rosa's Bakery blog",
		Request: "I want a blog for my bakery",
		Why:     "Customers can read news and recipes from the bakery.",
		MustHaves: spec.MustHaves{
			Goal:        spec.MustHave{Text: "A blog for the bakery", Quote: "I want a blog for my bakery"},
			Users:       spec.MustHave{Text: "Customers who read; Rosa who writes", Quote: "customers read it and I write"},
			CoreJourney: spec.MustHave{Text: "Rosa writes a post and customers read it", Quote: "I write a post"},
			OutOfScope:  spec.MustHave{Text: "No shop and no payments", Quote: "no shop"},
			Pages:       spec.MustHave{Text: "Home with the newest posts; one page per post", Quote: "a home page and a page per post"},
			Look:        spec.MustHave{Text: "Warm and calm: cream background, brown accent, 17 px serif body text", Quote: "warm, like a bakery"},
		},
		Capabilities: []spec.Capability{
			{
				Name:  "posts",
				Story: "As a customer, I want to read the bakery's posts, so that I know what is new.",
				Requirements: []spec.Requirement{
					{
						ID: "BLOG-REQ-001", Title: "List posts", Priority: spec.Must, Source: spec.Said, Turn: 1,
						Text: "The blog SHALL list every published post, newest first.",
						Scenarios: []spec.Scenario{{
							ID: "BLOG-SC-001", Name: "Customer sees newest first",
							Given: []string{"3 posts published on 1, 2 and 3 May"},
							When:  []string{"a customer opens the home page"},
							Then:  []string{"the 3 May post is first", "the 1 May post is last"},
						}, {
							ID: "BLOG-SC-002", Name: "No posts yet", Error: true,
							Given: []string{"no post is published"},
							When:  []string{"a customer opens the home page"},
							Then:  []string{"the page says No posts yet"},
						}},
					},
					{
						ID: "BLOG-REQ-002", Title: "Show a feed", Priority: spec.Could, Source: spec.DecidedForYou, Decision: "rss-feed",
						Text: "The blog SHALL offer an RSS feed of the latest 20 posts.",
					},
				},
			},
			{
				Name:  "quality",
				Story: "As a customer, I want pages to open quickly, so that I do not give up.",
				Requirements: []spec.Requirement{{
					ID: "QUAL-REQ-001", Title: "Fast pages", Priority: spec.Should, Source: spec.DecidedForYou, Decision: "rss-feed",
					Text: "Pages SHALL open in at most 800 ms for 95% of visits.",
				}},
			},
		},
		Glossary: []spec.Term{{Term: "post", Meaning: "one article the bakery publishes"},
			{Term: "home page", Meaning: "the page that lists the posts", Screen: "home"}},
		Decisions: []spec.Decision{{
			ID: "rss-feed", Question: "Should there be a feed?", Options: []string{"RSS", "none"}, Choice: "RSS",
			Reason: "Readers can follow the blog in their own app.", Source: spec.DecidedForYou, Changeable: true,
		}},
		Design: "Server-render pages; keep posts in a table.",
	}
}

func rules(ps []spec.Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Rule)
	}
	return out
}

func TestLintAcceptsTheFixture(t *testing.T) {
	if ps := spec.Lint(bakery()); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
}

func TestLintRules(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*spec.Change)
		rule   string
	}{
		{"no shall", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Text = "The blog lists posts." }, spec.RuleShall},
		{"lower case shall", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Text = "The blog shall list posts." }, spec.RuleShall},
		{"bad priority", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Priority = "" }, spec.RulePriority},
		{"bad source", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Source = "guessed" }, spec.RuleSource},
		{"bad id", func(c *spec.Change) { c.Capabilities[0].Requirements[0].ID = "R1" }, spec.RuleID},
		{"duplicate id", func(c *spec.Change) { c.Capabilities[0].Requirements[1].ID = "BLOG-REQ-001" }, spec.RuleDuplicateID},
		{"duplicate scenario id", func(c *spec.Change) {
			c.Capabilities[0].Requirements[1].Scenarios = []spec.Scenario{c.Capabilities[0].Requirements[0].Scenarios[0]}
		}, spec.RuleDuplicateID},
		{"must without scenario", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios = nil }, spec.RuleScenario},
		{"no given", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[0].Given = nil }, spec.RuleGWT},
		{"blank when", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[0].When = []string{" "} }, spec.RuleGWT},
		{"no then", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[0].Then = nil }, spec.RuleGWT},
		{"bad scenario id", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[0].ID = "S1" }, spec.RuleID},
		{"no quality", func(c *spec.Change) { c.Capabilities = c.Capabilities[:1] }, spec.RuleQuality},
		{"unnumbered quality", func(c *spec.Change) {
			c.Capabilities[1].Requirements[0].Text = "Pages SHALL open quickly."
		}, spec.RuleQualityNumber},
		{"no glossary", func(c *spec.Change) { c.Glossary = nil }, spec.RuleGlossary},
		{"unused term", func(c *spec.Change) {
			c.Glossary = append(c.Glossary, spec.Term{Term: "sourdough", Meaning: "a bread"})
		}, spec.RuleGlossaryUsed},
		{"story", func(c *spec.Change) { c.Capabilities[0].Story = "Posts." }, spec.RuleStory},
		{"decided for you without decision", func(c *spec.Change) { c.Capabilities[0].Requirements[1].Decision = "" }, spec.RuleDecision},
		{"decision not decided for you", func(c *spec.Change) { c.Decisions[0].Source = spec.Said }, spec.RuleDecision},
		{"no capability", func(c *spec.Change) { c.Capabilities = nil }, spec.RuleCapability},
		{"bad change id", func(c *spec.Change) { c.ID = "Bad Id" }, spec.RuleChange},
		{"said without turn", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Turn = 0 }, spec.RuleSourceTurn},
		{"vague requirement", func(c *spec.Change) {
			c.Capabilities[0].Requirements[0].Text = "The blog SHALL list posts properly."
		}, spec.RuleVague},
		{"vague clause", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[0].Given = []string{"several posts"} }, spec.RuleVague},
		{"tbd", func(c *spec.Change) {
			c.Capabilities[0].Requirements[0].Scenarios[0].Then = []string{"the order is TBD"}
		}, spec.RuleTBD},
		{"no error scenario", func(c *spec.Change) { c.Capabilities[0].Requirements[0].Scenarios[1].Error = false }, spec.RuleErrorScenario},
		{"bad screen id", func(c *spec.Change) { c.Glossary[1].Screen = "Home Page" }, spec.RuleScreen},
		{"two terms one screen", func(c *spec.Change) {
			c.Glossary[0].Screen = "home"
		}, spec.RuleScreen},
		{"screen no step names", func(c *spec.Change) {
			c.Glossary = append(c.Glossary, spec.Term{Term: "feed", Meaning: "the RSS feed", Screen: "feed"})
		}, spec.RuleScreen},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := bakery()
			tc.mutate(&c)
			got := rules(spec.Lint(c))
			if slices.Contains(got, tc.rule) {
				return
			}
			t.Fatalf("want rule %s, got %v", tc.rule, got)
		})
	}
}

func TestMissingMustHaves(t *testing.T) {
	var m spec.MustHaves
	if got := m.Missing(); !reflect.DeepEqual(got, spec.MustHaveKeys) {
		t.Fatalf("empty: %v", got)
	}
	m.Set("goal", spec.MustHave{Text: "a blog"})
	m.Set("look", spec.MustHave{Text: "  "})
	want := []string{"users", "pages", "core_journey", "look", "out_of_scope"}
	if got := m.Missing(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(bakery().MustHaves.Missing()) != 0 {
		t.Fatal("the fixture gives every must-have")
	}
}

func TestWriteLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	c := bakery()
	written, err := spec.Write(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"openspec/changes/bakery-blog/proposal.md",
		"openspec/changes/bakery-blog/specs/posts/spec.md",
		"openspec/changes/bakery-blog/specs/quality/spec.md",
		"openspec/changes/bakery-blog/design.md",
		"openspec/changes/bakery-blog/srs.md",
		"openspec/changes/bakery-blog/plain.md",
		"openspec/changes/bakery-blog/glossary.md",
		"openspec/changes/bakery-blog/decisions.md",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
		found := false
		for _, w := range written {
			found = found || w == rel
		}
		if !found {
			t.Errorf("%s not reported as written", rel)
		}
	}
	got, err := spec.Load(dir, "bakery-blog")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, c)
	}
}

func TestRoundTripKeepsMissingMustHavesAndNoDesign(t *testing.T) {
	dir := t.TempDir()
	c := bakery()
	c.MustHaves.Users = spec.MustHave{}
	c.MustHaves.Look = spec.MustHave{}
	c.Design = ""
	c.Request = "I want a blog for my bakery\nIt should be simple"
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "openspec/changes/bakery-blog/design.md")); err == nil {
		t.Fatal("design.md written for an empty design")
	}
	got, err := spec.Load(dir, "bakery-blog")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, c)
	}
	if want := []string{"users", "look"}; !reflect.DeepEqual(got.MustHaves.Missing(), want) {
		t.Fatalf("missing %v", got.MustHaves.Missing())
	}
}

// A project confirmed before pages and look were must-haves wrote its proposal under the old heading, with an
// acceptor line; building on it still reads the must-haves it has.
func TestLoadReadsAProposalWrittenUnderTheOldHeading(t *testing.T) {
	dir := t.TempDir()
	c := bakery()
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "openspec/changes/bakery-blog/proposal.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(data), "## What only the person can give", "## The five things only the person can give", 1)
	old = strings.Replace(old, "- **What is explicitly out:**", "- **Who accepts it:** Rosa\n  - Your words: \"me\"\n- **What is explicitly out:**", 1)
	if old == string(data) {
		t.Fatal("the proposal has no must-have heading to rewrite")
	}
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := spec.Load(dir, "bakery-blog")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.MustHaves, c.MustHaves) {
		t.Fatalf("must-haves under the old heading:\n got %+v\nwant %+v", got.MustHaves, c.MustHaves)
	}
}

func TestWriteReplacesAnEarlierDraft(t *testing.T) {
	dir := t.TempDir()
	c := bakery()
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	c.Capabilities = c.Capabilities[:1]
	c.Capabilities = append(c.Capabilities, spec.Capability{Name: "quality", Story: bakery().Capabilities[1].Story, Requirements: bakery().Capabilities[1].Requirements})
	c.Capabilities[0].Name = "articles"
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "openspec/changes/bakery-blog/specs/posts")); err == nil {
		t.Fatal("the old capability folder stayed")
	}
}

func TestWriteRefusesBadNames(t *testing.T) {
	c := bakery()
	c.ID = "../escape"
	if _, err := spec.Write(t.TempDir(), c); err == nil {
		t.Fatal("bad change id written")
	}
	c = bakery()
	c.Capabilities[0].Name = "../x"
	if _, err := spec.Write(t.TempDir(), c); err == nil {
		t.Fatal("bad capability name written")
	}
	if _, err := spec.Load(t.TempDir(), "../escape"); err == nil {
		t.Fatal("bad id loaded")
	}
}

func TestOpenSpecBlocks(t *testing.T) {
	dir := t.TempDir()
	if _, err := spec.Write(dir, bakery()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "openspec/changes/bakery-blog/specs/posts/spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		"## ADDED Requirements",
		"### Requirement: List posts",
		"#### Scenario: Customer sees newest first",
		"- **GIVEN** 3 posts published on 1, 2 and 3 May",
		"- **WHEN** a customer opens the home page",
		"- **THEN** the 3 May post is first",
		"- **AND** the 1 May post is last",
		"**Id:** BLOG-REQ-001 | **Priority:** must | **Source:** said",
		"**Id:** BLOG-SC-001",
		"**Priority:** could | **Source:** decided for you | **Decision:** rss-feed",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("spec.md lacks %q:\n%s", want, text)
		}
	}
}

func TestSRSSections(t *testing.T) {
	srs := spec.SRS(bakery())
	for _, want := range []string{
		"ISO/IEC/IEEE 29148:2018",
		"## 1. Purpose", "## 2. Scope", "## 3. Definitions", "## 4. Overall description",
		"## 5. Specific requirements by capability", "## 6. Quality requirements",
		"## 7. Verification by scenario", "## 8. Decisions",
		"| BLOG-REQ-001 | must | BLOG-SC-001, BLOG-SC-002 | QC E2E |",
		"| QUAL-REQ-001 | should | none | QC static, QC E2E |",
		"rss-feed",
	} {
		if !strings.Contains(srs, want) {
			t.Errorf("srs.md lacks %q:\n%s", want, srs)
		}
	}
	if strings.Contains(srs, "not ready") {
		t.Error("a complete change reads as not ready")
	}
	reqs, scenarios := 0, 0
	for _, l := range bakery().Requirements() {
		reqs, scenarios = reqs+1, scenarios+len(l.Requirement.Scenarios)
	}
	deliverables := srs[strings.Index(srs, "## 9. Deliverables"):]
	for _, want := range []string{"| G1 Acceptance criteria |", "| G2 Factory delivered |", "| G3 Slop test |", "| G4 Escaped bugs |",
		"| B1 Acceptance criteria |", "| B2 Factory-ready spec |", "| B3 Requirement gaps found by users |",
		fmt.Sprintf("%d requirements with %d scenarios", reqs, scenarios), "`openspec/changes/" + bakery().ID + "/srs.md`"} {
		if !strings.Contains(deliverables, want) {
			t.Errorf("the Deliverables section lacks %q:\n%s", want, deliverables)
		}
	}
	c := bakery()
	c.MustHaves.Users = spec.MustHave{}
	if !strings.Contains(spec.SRS(c), "not ready; still needed from the person: Users") {
		t.Error("a missing must-have is not shown in the SRS")
	}
}

func TestTheUATScriptNumbersEveryJourneysStepsWithErrorCasesLast(t *testing.T) {
	c := bakery()
	writing := spec.Capability{Name: "writing", Story: "As Rosa, I want to publish a post, so that customers see it.",
		Requirements: []spec.Requirement{{ID: "BLOG-REQ-003", Title: "Publish", Priority: spec.Must, Source: spec.Said, Turn: 1,
			Text: "Rosa SHALL publish a post.", Scenarios: []spec.Scenario{{ID: "BLOG-SC-003", Name: "Rosa publishes a post",
				Given: []string{"Rosa is signed in"}, When: []string{"she publishes a post"}, Then: []string{"it is on the home page"}}}}}}
	c.Capabilities = append([]spec.Capability{c.Capabilities[0], writing}, c.Capabilities[1:]...)
	uat := spec.UAT(c)
	order := []string{"## Journey 1: Posts", "1. **Customer sees newest first** (`BLOG-SC-001`, checks `BLOG-REQ-001`)",
		"When something goes wrong:", "2. **No posts yet** (`BLOG-SC-002`", "## Journey 2: Writing", "3. **Rosa publishes a post**"}
	at := 0
	for _, want := range order {
		i := strings.Index(uat[at:], want)
		if i < 0 {
			t.Fatalf("the UAT script lacks %q after position %d:\n%s", want, at, uat)
		}
		at += i + len(want)
	}
	if strings.Contains(uat, "QUAL-REQ-001") || strings.Count(uat, "[ ] pass  [ ] fail") != 3 {
		t.Errorf("quality left in, or not one result box per step:\n%s", uat)
	}
	found := false
	for _, f := range spec.Files(c) {
		found = found || f.Path == "uat.md" && f.Content == uat
	}
	if !found || !spec.IsView("uat.md") {
		t.Error("uat.md is not a view of the change folder")
	}
}

func TestPlainViewFollowsTheWordingRules(t *testing.T) {
	plain := spec.Plain(bakery())
	if ps := spec.LintPlain(plain); len(ps) != 0 {
		t.Fatalf("plain view breaks its own rules: %v\n%s", ps, plain)
	}
	for _, want := range []string{"## What you asked for", "> I want a blog for my bakery", "## Pages\n\nHome with the newest posts; one page per post", "## How it looks\n\nWarm and calm", "Chosen for you", "[change this]", "will list every published post", "Must have", "Left out for now", "Example: when a customer opens the home page, then the 3 May post is first and the 1 May post is last."} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain view lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "SHALL") {
		t.Error("the plain view keeps SHALL")
	}
	c := bakery()
	c.MustHaves.OutOfScope = spec.MustHave{}
	if !strings.Contains(spec.Plain(c), "Still needed from you") {
		t.Error("the plain view hides what is missing")
	}
}

func TestLintPlain(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 26))
	cases := []struct {
		name, text, rule string
	}{
		{"lane", "We run it in a lane.", spec.RulePlainWord},
		{"branch", "Work happens on a branch.", spec.RulePlainWord},
		{"commit", "We commit the files.", spec.RulePlainWord},
		{"CI", "CI is green.", spec.RulePlainWord},
		{"token", "You get an extra token.", spec.RulePlainWord},
		{"hash", "The hash matches.", spec.RulePlainWord},
		{"role", "The Engineer builds it.", spec.RulePlainWord},
		{"long", long + ".", spec.RulePlainLength},
	}
	for _, tc := range cases {
		got := rules(spec.LintPlain(tc.text))
		if len(got) == 0 || got[0] != tc.rule {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
	if ps := spec.LintPlain("> " + long + " lane commit\n\nShort and plain. Another one."); len(ps) != 0 {
		t.Errorf("quoted text and short sentences must pass: %v", ps)
	}
	if ps := spec.LintPlain("The cia and the cipher are fine, and a branching story too."); len(ps) != 0 {
		t.Errorf("whole-word matching: %v", ps)
	}
}

func TestPlainFitKeepsThePlainViewsOwnRules(t *testing.T) {
	long := "A React app made of Optics components with Sonner toasts, Vaul drawers, Base UI menus, a shared layout, one set of colors, fonts and spacing for every page and screen."
	for _, in := range []string{
		"Shared layout, design tokens, schema, and route seams",
		"The Engineer commits to a branch; CI and QC check each lane — then the code review.",
		long,
		long + " " + long,
	} {
		out := spec.PlainFit(in)
		if ps := spec.LintPlain(out); len(ps) != 0 {
			t.Errorf("PlainFit(%q) = %q still breaks the rules: %v", in, out, ps)
		}
	}
	if got := spec.PlainFit("Shared layout, design tokens, schema"); got != "Shared layout, design settings, schema" {
		t.Errorf("design tokens: %q", got)
	}
	if got := spec.PlainFit("The Engineer asked QC."); got != "The Builder asked tests." {
		t.Errorf("role names: %q", got)
	}
	if got := spec.PlainFit(long); !strings.HasSuffix(got, "...") || len(strings.Fields(got)) != spec.PlainSentenceWords {
		t.Errorf("a long sentence is cut at the limit and marked: %q", got)
	}
	if got := spec.PlainFit("Short and plain. Another one."); got != "Short and plain. Another one." {
		t.Errorf("plain text must not change: %q", got)
	}
}

func TestBrief(t *testing.T) {
	brief := spec.Brief(bakery())
	for _, want := range []string{
		"# Task brief: A blog for the bakery",
		"## Out of scope", "No shop and no payments",
		"## Must requirements", "### BLOG-REQ-001: List posts (posts)",
		"Scenario BLOG-SC-001, Customer sees newest first",
		"Given 3 posts published on 1, 2 and 3 May",
		"Then the 3 May post is first and the 1 May post is last",
		"## Should requirements", "QUAL-REQ-001",
		"## Could requirements", "BLOG-REQ-002",
		"## Decisions already made", "rss-feed",
		"## Glossary", "## Design notes", "Write no code comments",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief lacks %q:\n%s", want, brief)
		}
	}
	if strings.Index(brief, "## Must requirements") > strings.Index(brief, "## Should requirements") {
		t.Error("must requirements come after should")
	}
}

func TestLintFlagsCapabilityDependencyCyclesAndAllowsDiamond(t *testing.T) {
	t.Parallel()
	reqFor := func(id, title, text string) spec.Requirement {
		return spec.Requirement{ID: id, Title: title, Priority: spec.Must, Source: spec.Said, Turn: 1, Text: text,
			Scenarios: []spec.Scenario{{ID: strings.Replace(id, "-REQ-", "-SC-", 1), Name: title, Given: []string{"user opens " + title}, When: []string{"user views it"}, Then: []string{"it renders"}, Error: true}}}
	}

	diamond := bakery()
	diamond.Capabilities = []spec.Capability{
		{Name: "layout", Story: "As a user, I want a frame, so that pages match.", Requirements: []spec.Requirement{reqFor("LAY-REQ-001", "Shared frame", "The app SHALL render nav.")}},
		{Name: "today", DependsOn: []string{"layout"}, Story: "As a user, I want today tasks, so that I focus.", Requirements: []spec.Requirement{reqFor("TOD-REQ-001", "Today list", "The app SHALL show today.")}},
		{Name: "settings", DependsOn: []string{"layout"}, Story: "As a user, I want settings, so that I customize.", Requirements: []spec.Requirement{reqFor("SET-REQ-001", "Settings view", "The app SHALL show settings.")}},
		diamond.Capabilities[1],
	}
	for _, p := range spec.Lint(diamond) {
		if p.Rule == spec.RuleTask {
			t.Fatalf("unexpected task problem in acyclic diamond: %+v", p)
		}
	}

	twoCycle := bakery()
	twoCycle.Capabilities = []spec.Capability{
		{Name: "alpha", DependsOn: []string{"beta"}, Story: "As a user, I want alpha, so that x.", Requirements: []spec.Requirement{reqFor("ALP-REQ-001", "Alpha", "The app SHALL show alpha.")}},
		{Name: "beta", DependsOn: []string{"alpha"}, Story: "As a user, I want beta, so that y.", Requirements: []spec.Requirement{reqFor("BET-REQ-001", "Beta", "The app SHALL show beta.")}},
		twoCycle.Capabilities[1],
	}
	if ps := spec.Lint(twoCycle); !slices.Contains(rules(ps), spec.RuleTask) {
		t.Fatalf("expected task cycle rule failure on 2-node cycle, got %+v", ps)
	}

	threeCycle := bakery()
	threeCycle.Capabilities = []spec.Capability{
		{Name: "alpha", DependsOn: []string{"gamma"}, Story: "As a user, I want alpha, so that x.", Requirements: []spec.Requirement{reqFor("ALP-REQ-001", "Alpha", "The app SHALL show alpha.")}},
		{Name: "beta", DependsOn: []string{"alpha"}, Story: "As a user, I want beta, so that y.", Requirements: []spec.Requirement{reqFor("BET-REQ-001", "Beta", "The app SHALL show beta.")}},
		{Name: "gamma", DependsOn: []string{"beta"}, Story: "As a user, I want gamma, so that z.", Requirements: []spec.Requirement{reqFor("GAM-REQ-001", "Gamma", "The app SHALL show gamma.")}},
		threeCycle.Capabilities[1],
	}
	ps := spec.Lint(threeCycle)
	if !slices.Contains(rules(ps), spec.RuleTask) || !slices.ContainsFunc(ps, func(p spec.Problem) bool {
		return p.Rule == spec.RuleTask && strings.Contains(p.Message, "cycle") &&
			strings.Contains(p.Message, "alpha") && strings.Contains(p.Message, "beta") && strings.Contains(p.Message, "gamma")
	}) {
		t.Fatalf("expected cycle message naming alpha, beta, gamma on 3-node cycle, got %+v", ps)
	}
}
