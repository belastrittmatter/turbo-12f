package rollup

import "testing"

func TestEvidenceMatchesScopeFiltersCrossProjectProposals(t *testing.T) {
	scope := map[string]bool{
		"r-20261125-100000-aa01": true,
		"r-20261125-110000-bb02": true,
	}

	if !evidenceMatchesScope([]string{"r-20261125-100000-aa01"}, scope) {
		t.Fatal("exact request ID in scope should match")
	}
	if !evidenceMatchesScope([]string{"r-other", "r-20261125-110000-bb02/dy-auth"}, scope) {
		t.Fatal("requestID/decisionID evidence in scope should match")
	}
	if evidenceMatchesScope([]string{"r-other-1", "r-other-2/dy-auth"}, scope) {
		t.Fatal("proposals belonging only to other projects must not match scope")
	}
	if evidenceMatchesScope(nil, scope) {
		t.Fatal("proposals without request evidence must not leak into project scope")
	}
	if evidenceMatchesScope([]string{"r-20261125-100000-aa01"}, map[string]bool{}) {
		t.Fatal("empty project request set must not match any proposal")
	}
	if !evidenceMatchesScope(nil, nil) {
		t.Fatal("global scope (only == nil) should keep all proposals")
	}
}
