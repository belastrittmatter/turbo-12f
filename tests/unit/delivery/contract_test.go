package delivery_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
)

// TestForgeContract is the shared table: GitHub, GitLab and Bitbucket each pass every case
// (created, rejected, denied, uncertain, refusals, the request each makes), plus the cases
// only one forge has.
func TestForgeContract(t *testing.T) {
	t.Parallel()
	forgecontract.Run(t, newHarness, false)
}

// TestAsanaContract is the Asana adapter's table: read, comment, complete, read back.
func TestAsanaContract(t *testing.T) {
	t.Parallel()
	forgecontract.RunAsana(t, newHarness, false)
}
