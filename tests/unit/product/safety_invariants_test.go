package product_test

import (
	"testing"
)

func TestASettingThatHidesCodeOrAddsARoutingRuleIsInTheSafetyGroup(t *testing.T) {
	t.Parallel()
	fields, err := mustParse(t, validProduct, nil).Fields()
	if err != nil {
		t.Fatal(err)
	}
	safety := map[string]bool{}
	for _, f := range fields {
		safety[f.Key] = f.Safety
	}
	for _, key := range []string{"deslop.exclude_paths", "strategist.rules"} {
		if on, listed := safety[key]; !listed || !on {
			t.Errorf("%s: listed %t, safety %t: a change must wait for an Operator", key, listed, on)
		}
	}
}
