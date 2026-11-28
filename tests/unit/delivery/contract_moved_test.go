package delivery_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
)

// The shared table again, with the fake forge behind a real listener, a real timeout and a
// real git checkout for the origin remote. The Forge table, with a timeout row per forge, is in
// the e2e tier.

func TestAsanaContractOverARealListener(t *testing.T) {
	t.Parallel()
	forgecontract.RunAsana(t, newHarnessIO, false)
}
