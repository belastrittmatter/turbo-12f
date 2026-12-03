package rollup

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

func TestFilterEvidenceScope(t *testing.T) {
	scope := map[string]bool{
		"r-20261125-100000-aa01": true,
		"r-20261125-110000-bb02": true,
	}

	got := filterEvidenceScope([]string{"r-other", "r-20261125-110000-bb02/dy-auth", "r-20261125-100000-aa01"}, scope)
	want := []string{"r-20261125-110000-bb02/dy-auth", "r-20261125-100000-aa01"}
	if !slices.Equal(got, want) {
		t.Fatalf("filterEvidenceScope() = %v, want %v", got, want)
	}
	if got := filterEvidenceScope([]string{"r-other-1", "r-other-2/dy-auth"}, scope); len(got) != 0 {
		t.Fatalf("cross-project evidence leaked: %v", got)
	}
	if got := filterEvidenceScope(nil, scope); len(got) != 0 {
		t.Fatalf("nil evidence should stay empty under scope: %v", got)
	}
	if got := filterEvidenceScope([]string{"r-20261125-100000-aa01"}, map[string]bool{}); len(got) != 0 {
		t.Fatalf("empty scope should filter everything: %v", got)
	}
	all := []string{"r-a", "r-b"}
	if got := filterEvidenceScope(all, nil); !slices.Equal(got, all) {
		t.Fatalf("nil scope should keep all evidence: %v", got)
	}
}

func TestRedactForeignRequests(t *testing.T) {
	scope := map[string]bool{"r-20261125-100000-aa01": true}

	got := redactForeignRequests("Add guardrail (2 bug(s) across r-20261125-100000-aa01, r-20261125-120000-zz99)", scope)
	if strings.Contains(got, "zz99") {
		t.Fatalf("foreign request ID leaked: %q", got)
	}
	if !strings.Contains(got, "r-20261125-100000-aa01") {
		t.Fatalf("scoped request ID should remain: %q", got)
	}
	if got != "Add guardrail (2 bug(s) across r-20261125-100000-aa01)" {
		t.Fatalf("unexpected redacted string: %q", got)
	}

	gotFirst := redactForeignRequests("across r-other-1, r-20261125-100000-aa01", scope)
	if gotFirst != "across r-20261125-100000-aa01" {
		t.Fatalf("leading foreign ID not cleanly removed: %q", gotFirst)
	}

	gotOnlyForeign := redactForeignRequests("seen in r-other-1/dy-auth", scope)
	if strings.Contains(gotOnlyForeign, "r-other-1") {
		t.Fatalf("standalone foreign ID leaked: %q", gotOnlyForeign)
	}
}

func TestBuildProposalsScopedSuppressionAndRedaction(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	scope := map[string]bool{"r-proj-a": true}

	existingName := deslop.GuardrailName("escaped", "auth-bypass")
	gProps := map[string]deslop.GuardrailProposal{
		existingName: {
			Name:     existingName,
			Kind:     "guardrail-escaped-defect",
			Rule:     "escaped:auth-bypass",
			Hits:     2,
			Runs:     2,
			Propose:  `Add guardrail for "auth-bypass" (2 bug(s) across r-other-b, r-other-c)`,
			Status:   deslop.StatusApproved,
			Written:  now,
			Evidence: []string{"r-other-b", "r-other-c"},
		},
		"guardrail-shared": {
			Name:     "guardrail-shared",
			Kind:     "guardrail-slop",
			Rule:     "slop:dead-code",
			Hits:     4,
			Runs:     3,
			Propose:  "Guard against dead code seen in r-other-b, r-proj-a",
			Status:   deslop.StatusProposed,
			Written:  now,
			Evidence: []string{"r-other-b", "r-proj-a"},
		},
	}
	escaped := map[string][]Escaped{
		"auth-bypass": {
			{Request: "r-proj-a", Task: "t1", Title: "bug 1", CauseClass: "auth-bypass"},
			{Request: "r-proj-a", Task: "t2", Title: "bug 2", CauseClass: "auth-bypass"},
		},
	}

	props, _, errs := buildProposals(proposalInputs{
		day:                 "2026-11-03",
		now:                 now,
		requestCount:        1,
		escapedCauses:       escaped,
		gProps:              gProps,
		gErrs:               []string{"corrupt global doc"},
		only:                scope,
		includeGlobalErrors: false,
	})

	if len(errs) != 0 {
		t.Fatalf("global errors must not leak when includeGlobalErrors=false, got %v", errs)
	}
	if len(props) != 1 {
		t.Fatalf("expected 1 scoped proposal (existing approved guardrail must suppress phantom preview), got %d: %+v", len(props), props)
	}
	p := props[0]
	if p.Name != "guardrail-shared" {
		t.Fatalf("expected guardrail-shared, got %+v", p)
	}
	if strings.Contains(p.Propose, "r-other-b") {
		t.Fatalf("foreign request ID leaked in Propose: %q", p.Propose)
	}
	if !slices.Equal(p.EvidenceIDs, []string{"r-proj-a"}) {
		t.Fatalf("expected scoped evidence [r-proj-a], got %v", p.EvidenceIDs)
	}
	if p.Count != 1 {
		t.Fatalf("expected scoped run count 1, got %d", p.Count)
	}
}

func TestProjectProposalsEmptyIDsSkipsDB(t *testing.T) {
	rows, errs := ProjectProposals(record.Home{}, 30*24*time.Hour, time.Now(), nil, false)
	if len(rows) != 0 || len(errs) != 0 {
		t.Fatalf("expected empty proposals and errors for empty ids, got rows=%v errs=%v", rows, errs)
	}
}
