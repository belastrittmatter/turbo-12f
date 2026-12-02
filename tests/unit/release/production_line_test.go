package release_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func TestTheGateSaysWhereProductionGoes(t *testing.T) {
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")
	t.Setenv("VERCEL_TOKEN", "")
	none := release.GateText(release.GateResult{Green: true}, nil)
	for _, want := range []string{"Production: nothing is connected", "dry run", "Your connections", "Try it online for 2 hours"} {
		if !strings.Contains(none, want) {
			t.Errorf("with nothing connected the gate lacks %q:\n%s", want, none)
		}
	}
	t.Setenv("CLOUDFLARE_API_TOKEN", "t")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "a")
	connected := release.GateText(release.GateResult{Green: true}, nil)
	if !strings.Contains(connected, "Production: a merge deploys to your Cloudflare account") || strings.Contains(connected, "dry run") {
		t.Fatalf("with Cloudflare connected:\n%s", connected)
	}
}
