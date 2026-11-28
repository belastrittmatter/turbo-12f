package system

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestALaneCageWithoutDockerIsAnErrorNotAnUncagedLane(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	lane, err := sandbox.StartLane(sandbox.LaneSpec{Label: "r-nodocker", Image: sandbox.DefaultDockerImage, Worktree: t.TempDir(), VerifyHome: t.TempDir()})
	if err == nil || lane != nil {
		t.Fatalf("StartLane without docker: lane %v, error %v; there is no uncaged mode", lane, err)
	}
}
