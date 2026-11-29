package deslop

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type Rule struct {
	ID        string   `json:"id"`
	Research  int      `json:"research"`
	Kind      string   `json:"kind"`
	Tool      string   `json:"tool"`
	Scope     string   `json:"scope"`
	Manifesto []string `json:"manifesto,omitempty"`
	Files     []string `json:"files"`
	Exclude   []string `json:"exclude,omitempty"`
	Patterns  []string `json:"patterns"`
	Action    string   `json:"action"`
	Severity  string   `json:"severity"`
	Status    string   `json:"status"`
	Fixtures  struct {
		MustCatch    []map[string]string `json:"must_catch"`
		MustNotCatch []map[string]string `json:"must_not_catch"`
	} `json:"fixtures"`
	Evidence string `json:"evidence"`

	res []*regexp.Regexp
}

type Pack struct {
	Stack   string `json:"stack"`
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

var (
	idRe      = regexp.MustCompile(`^DS-[A-F]\d+-[a-z][a-z-]*$`)
	tools     = []string{"diff-regex", "test-literal", "vi-mock", "clone", "dead-weight", "prose"}
	stackGoRe = regexp.MustCompile(`\bgo(?:lang)?\b`)
)

func ResolveStack(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return "typescript"
	case s == "go" || s == "golang":
		return "go"
	case s == "python" || s == "rust" || s == "typescript":
		return s
	case containsAny(s, "python", "django", "fastapi", "flask", "pytest", "pyproject"):
		return "python"
	case containsAny(s, "rust", "cargo", "tokio", "actix", "axum"):
		return "rust"
	case containsAny(s, "typescript", "javascript", "node", "react", "next.js", "vue", "svelte", "astro", "hono", "express", "vite", "bun", "deno"):
		return "typescript"
	case stackGoRe.MatchString(s):
		return "go"
	default:
		return "typescript"
	}
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func LoadPack(stack string) (Pack, error) {
	raw, err := fs.ReadFile(factory.Files, "deslop/"+stack+"/rules.json")
	if err != nil {
		return Pack{}, fmt.Errorf("no Deslop rules for stack %q: %w", stack, err)
	}
	var p Pack
	if err := json.Unmarshal(raw, &p); err != nil {
		return Pack{}, fmt.Errorf("deslop/%s/rules.json: %w", stack, err)
	}
	seen := map[string]bool{}
	for i := range p.Rules {
		r := &p.Rules[i]
		switch {
		case !idRe.MatchString(r.ID), seen[r.ID]:
			return Pack{}, fmt.Errorf("deslop rule id %q is malformed or used twice", r.ID)
		case !slices.Contains(tools, r.Tool):
			return Pack{}, fmt.Errorf("deslop rule %s: unknown tool %q", r.ID, r.Tool)
		case r.Status != "advisory" && r.Status != "blocking":
			return Pack{}, fmt.Errorf("deslop rule %s: status %q", r.ID, r.Status)
		case len(r.Fixtures.MustCatch) == 0:
			return Pack{}, fmt.Errorf("deslop rule %s has no must-catch fixture", r.ID)
		case len(r.Manifesto) == 0:
			return Pack{}, fmt.Errorf("deslop rule %s has no manifesto principle", r.ID)
		}
		for _, m := range r.Manifesto {
			if _, ok := manifesto.Lookup(m); !ok {
				return Pack{}, fmt.Errorf("deslop rule %s: unknown manifesto principle %q", r.ID, m)
			}
		}
		seen[r.ID] = true
		for _, pat := range r.Patterns {
			re, err := regexp.Compile(pat)
			if err != nil {
				return Pack{}, fmt.Errorf("deslop rule %s: %w", r.ID, err)
			}
			r.res = append(r.res, re)
		}
	}
	return p, nil
}

func (r Rule) FindingSeverity() string {
	if r.Status == "blocking" {
		return r.Severity
	}
	return record.ShouldFix
}

type Added struct {
	Path string
	Line int
	Text string
}

type Hit struct {
	Rule   string
	Path   string
	Line   int
	Text   string
	Detail string
}

var testFiles = []string{
	"test/**", "tests/**", "e2e/**",
	"**/*.test.*", "**/*.spec.*",
	"**/*_test.go", "**/test_*.py", "**/*_test.py",
}

func mergeGlobs(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	out := slices.Clone(base)
	for _, g := range extra {
		if g != "" && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

func (p Pack) Check(added []Added, tree map[string]string) []Hit {
	return p.CheckWith(added, tree, nil)
}

func (p Pack) CheckWith(added []Added, tree map[string]string, extraTestGlobs []string) []Hit {
	effectiveTests := mergeGlobs(testFiles, extraTestGlobs)
	var hits []Hit
	for _, r := range p.Rules {
		var mine []Added
		for _, a := range added {
			if !globs.Match(a.Path, r.Files) || globs.Match(a.Path, r.Exclude) {
				continue
			}
			if len(extraTestGlobs) > 0 && r.Tool != "vi-mock" && r.Tool != "prose" && globs.Match(a.Path, extraTestGlobs) {
				continue
			}
			mine = append(mine, a)
		}
		switch r.Tool {
		case "diff-regex":
			hits = append(hits, regexHits(r, mine)...)
		case "prose":
			for _, a := range mine {
				if r.Action == "autofix" && strings.Contains(a.Text, "—") {
					hits = append(hits, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: "an em dash"})
				} else if h := regexHits(r, []Added{a}); len(h) > 0 {
					hits = append(hits, h...)
				}
			}
		case "test-literal":
			hits = append(hits, testLiterals(r, mine, tree, effectiveTests)...)
		case "vi-mock":
			hits = append(hits, mocks(r, mine, tree)...)
		case "clone":
			hits = append(hits, clones(r, mine, tree)...)
		case "dead-weight":
			hits = append(hits, deadWeight(r, mine, tree)...)
		}
	}
	return hits
}

func regexHits(r Rule, added []Added) []Hit {
	var out []Hit
	for _, a := range added {
		for _, re := range r.res {
			if m := re.FindString(a.Text); m != "" {
				out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: strings.TrimSpace(m)})
				break
			}
		}
	}
	return out
}

var literalRe = regexp.MustCompile(`(?:===|!==|==|!=)\s*(?:'([^']{3,})'|"([^"]{3,})"|(\d{3,}))|(?:'([^']{3,})'|"([^"]{3,})")\s*(?:===|!==|==|!=)`)

func testLiterals(r Rule, added []Added, tree map[string]string, effectiveTests []string) []Hit {
	var out []Hit
	for _, a := range added {
		if globs.Match(a.Path, effectiveTests) {
			continue
		}
		for _, m := range literalRe.FindAllStringSubmatch(a.Text, -1) {
			lit := strings.Join(m[1:], "")
			for path, text := range tree {
				if path != a.Path && globs.Match(path, effectiveTests) && strings.Contains(text, lit) {
					out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: fmt.Sprintf("the literal %q is also in %s", lit, path)})
					break
				}
			}
		}
	}
	return out
}

var relMockRe = regexp.MustCompile(`vi\.mock\(\s*['"]\.\.?/`)

func mocks(r Rule, added []Added, tree map[string]string) []Hit {
	var out []Hit
	counted := map[string]bool{}
	for _, a := range added {
		if relMockRe.MatchString(a.Text) {
			out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: "mocks a module of the project itself"})
		}
		if !counted[a.Path] {
			counted[a.Path] = true
			if n := strings.Count(tree[a.Path], "vi.mock("); n > 5 {
				out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Detail: fmt.Sprintf("%d mocks in one test file", n)})
			}
		}
	}
	return out
}

const cloneLines = 5

func clones(r Rule, added []Added, tree map[string]string) []Hit {
	byFile := map[string][]Added{}
	for _, a := range added {
		if strings.TrimSpace(a.Text) != "" {
			byFile[a.Path] = append(byFile[a.Path], a)
		}
	}
	windows := func(text string) map[string]int {
		var lines []string
		for l := range strings.SplitSeq(text, "\n") {
			if t := strings.TrimSpace(l); t != "" {
				lines = append(lines, t)
			}
		}
		out := map[string]int{}
		for i := 0; i+cloneLines <= len(lines); i++ {
			out[strings.Join(lines[i:i+cloneLines], "\n")]++
		}
		return out
	}
	win := map[string]map[string]int{}
	var others []string
	for other, text := range tree {
		if globs.Match(other, r.Files) && !globs.Match(other, r.Exclude) {
			win[other] = windows(text)
			others = append(others, other)
		}
	}
	slices.Sort(others)
	var out []Hit
	for path, lines := range byFile {
		for i := 0; i+cloneLines <= len(lines); i++ {
			run := lines[i : i+cloneLines]
			var key []string
			for _, a := range run {
				key = append(key, strings.TrimSpace(a.Text))
			}
			k := strings.Join(key, "\n")
			for _, other := range others {
				n := win[other][k]
				if (other != path && n > 0) || (other == path && n > 1) {
					out = append(out, Hit{Rule: r.ID, Path: path, Line: run[0].Line, Text: run[0].Text, Detail: fmt.Sprintf("%d lines also in %s", cloneLines, other)})
					i += cloneLines - 1
					break
				}
			}
		}
	}
	return out
}

var (
	exportRe    = regexp.MustCompile(`^\s*export\s+(?:async\s+)?(?:function|const|let|class)\s+(\w+)`)
	forwarderRe = regexp.MustCompile(`function\s+\w+\s*\(([^)]*)\)\s*(?::\s*[^{]+)?\{\s*return\s+\w+(?:\.\w+)*\(([^)]*)\)\s*;?\s*\}`)
)

func deadWeight(r Rule, added []Added, tree map[string]string) []Hit {
	var out []Hit
	for _, a := range added {
		if m := exportRe.FindStringSubmatch(a.Text); m != nil {
			used := false
			name := regexp.MustCompile(`\b` + regexp.QuoteMeta(m[1]) + `\b`)
			for path, text := range tree {
				if path != a.Path && name.MatchString(text) {
					used = true
					break
				}
			}
			if !used {
				out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: fmt.Sprintf("the new export %s is used nowhere else", m[1])})
				continue
			}
		}
		if m := forwarderRe.FindStringSubmatch(a.Text); m != nil && sameArgs(m[1], m[2]) {
			out = append(out, Hit{Rule: r.ID, Path: a.Path, Line: a.Line, Text: a.Text, Detail: "a function that only forwards its arguments"})
		}
	}
	return out
}

func (p Pack) CheckText(path, text string) []Hit {
	if path == "" {
		path = "summary.md"
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	added := make([]Added, 0, len(lines))
	for i, line := range lines {
		added = append(added, Added{Path: path, Line: i + 1, Text: line})
	}
	var prose Pack
	prose.Stack = p.Stack
	prose.Version = p.Version
	for _, r := range p.Rules {
		if r.Tool == "prose" {
			prose.Rules = append(prose.Rules, r)
		}
	}
	return prose.Check(added, map[string]string{path: text})
}

func sameArgs(params, args string) bool {
	var names []string
	for p := range strings.SplitSeq(params, ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(p), ":")
		if name = strings.TrimSpace(strings.TrimSuffix(name, "?")); name != "" {
			names = append(names, name)
		}
	}
	var passed []string
	for a := range strings.SplitSeq(args, ",") {
		if a = strings.TrimSpace(a); a != "" {
			passed = append(passed, a)
		}
	}
	return strings.Join(names, ",") == strings.Join(passed, ",")
}
