package skills

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

func TestASlowButSteadyDownloadIsNotCut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.trickle(120 * time.Millisecond) // five pieces, 600 ms in all, each gap under the timeout
	w.opt.Timeout = 300 * time.Millisecond
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	if result := w.mustSync(true); !result.Fetched {
		t.Errorf("result = %+v", result)
	}
}
