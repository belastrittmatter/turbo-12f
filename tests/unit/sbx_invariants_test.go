package unit

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestADockerCommandHasNoNetworkUnlessItAsksForOne(t *testing.T) {
	t.Parallel()
	for network, wantNone := range map[bool]bool{false: true, true: false} {
		argv := sandbox.DockerRunArgvIn("t12-verify-x", "img", "/wt", "", "/vh", "", "", network, nil, []string{"npm", "ci"}, nil)
		hasNone := false
		for i := range len(argv) - 1 {
			if argv[i] == "--network" && argv[i+1] == "none" {
				hasNone = true
			}
		}
		if hasNone != wantNone {
			t.Errorf("network=%t: argv %v, --network none present %t, want %t", network, argv, hasNone, wantNone)
		}
		if !slices.Contains(argv, "img") {
			t.Errorf("network=%t: argv %v lacks the image", network, argv)
		}
	}
}
