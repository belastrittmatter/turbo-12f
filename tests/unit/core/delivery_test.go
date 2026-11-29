package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// Python test_runner_delivery.test_prepare_refuses_a_bad_delivery_key_in_the_profile.
func TestPrepareRefusesABadDeliveryKeyInTheProfileAndLeavesNoRun(t *testing.T) {
	t.Parallel()
	for name, bad := range map[string]string{
		"a bare string":     `"github"`,
		"an unknown forge":  `{"adapter": "asana"}`,
		"an extra key":      `{"adapter": "github", "token": "x"}`,
		"no adapter":        `{}`,
		"a numeric adapter": `{"adapter": 1}`,
	} {
		w := bareHome(t, profileDoc(`"delivery": `+bad), nil)
		task := filepath.Join(t.TempDir(), "task.json")
		if err := os.WriteFile(task, []byte(taskDoc), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := w.t12("prepare", "--home", w.h.Dir, "--task", task)
		if code != 1 || !strings.Contains(stderr, "delivery") {
			t.Errorf("%s: exit %d, stderr %q; want exit 1 naming delivery", name, code, stderr)
		}
		if exists, err := model.RunExists(w.h, "demo-1"); err != nil || exists {
			t.Errorf("%s: a run record was left behind", name)
		}
	}
}
