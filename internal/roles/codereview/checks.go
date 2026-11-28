package codereview

import (
	"path"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var lockfileManifest = map[string]string{
	"package-lock.json":   "package.json",
	"npm-shrinkwrap.json": "package.json",
	"pnpm-lock.yaml":      "package.json",
	"yarn.lock":           "package.json",
	"bun.lock":            "package.json",
	"bun.lockb":           "package.json",
	"go.sum":              "go.mod",
	"Cargo.lock":          "Cargo.toml",
	"poetry.lock":         "pyproject.toml",
	"uv.lock":             "pyproject.toml",
	"pdm.lock":            "pyproject.toml",
	"Pipfile.lock":        "Pipfile",
}

func unrequested(in Input, commit string) ([]Finding, error) {
	out, err := gitio.Run(in.Worktree, "diff", "--name-only", "--no-renames", "-z", in.Base, commit)
	if err != nil {
		return nil, err
	}
	planned := map[string]bool{}
	for _, f := range in.PlanFiles {
		planned[f.Path] = true
	}
	for _, p := range in.PlanTests {
		planned[p] = true
	}
	var findings []Finding
	for p := range strings.SplitSeq(out, "\x00") {
		manifest, isLock := lockfileManifest[path.Base(p)]
		switch {
		case p == "", planned[p], globs.Match(p, in.TestGlobs), strings.HasPrefix(p, "e2e/"):
			continue
		case isLock && planned[path.Join(path.Dir(p), manifest)]:
			continue
		}
		findings = append(findings, Finding{ID: "cr-unrequested-" + store.SHA256([]byte(p))[:8], Axis: "script", Rule: "unrequested",
			Severity: record.Note, Path: p,
			What:    p + ", changed by the candidate.",
			Problem: "No item of the Analyzer's plan names this file; verify whether the change is required for the task or unrelated scope creep.",
			Fix:     "If required for the task (e.g., wiring imports, routes, exports, or shared types), approve it; if unrelated, emit a blocking unrequested finding so the Engineer reverts it.",
			Skip:    "Unreviewed out-of-plan edits may introduce unrelated scope creep."})
	}
	return findings, nil
}

func severityRank(s string) int {
	switch s {
	case record.Blocking:
		return 3
	case record.ShouldFix:
		return 2
	case record.Note:
		return 1
	default:
		return 0
	}
}

func dedupe(fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		idx := slices.IndexFunc(out, func(g Finding) bool {
			return g.Rule == f.Rule && g.Path == f.Path && overlaps(g.Lines, f.Lines)
		})
		if idx < 0 {
			out = append(out, f)
			continue
		}
		if severityRank(f.Severity) > severityRank(out[idx].Severity) {
			out[idx] = f
		}
	}
	return out
}

func overlaps(a, b [2]int) bool {
	if a == [2]int{} || b == [2]int{} {
		return true
	}
	return a[0] <= b[1] && b[0] <= a[1]
}
