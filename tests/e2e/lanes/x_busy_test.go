package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanestate"
)

// A lock another holder keeps makes the command wait two seconds before it says the lane, or the
// integration, is busy. These two tests take the whole wait.

func TestMdAHeldLaneLockFailsAsBusyAndNamesTheLane(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	lanestate.Hold(t, model.LaneLockPath(home, lanestate.Task, "U1"))
	if !model.IsLaneBusy(home, lanestate.Task, "U1") {
		t.Error("IsLaneBusy is false while another holder has the lock")
	}
	ran := false
	err := model.WithLaneLock(home, lanestate.Task, "U1", func() error { ran = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "busy") || !strings.Contains(err.Error(), `"U1"`) {
		t.Errorf("a held lane lock gave %v, want a busy error that names the lane", err)
	}
	if ran {
		t.Error("the command ran although the lane was busy")
	}
}

func TestMdAHeldIntegrationLockFailsAsBusyButLeavesTheLanesAndTheRunFree(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	lanestate.Hold(t, model.IntegrationLockPath(home, lanestate.Task))
	err := model.WithIntegrationLock(home, lanestate.Task, func() error { return nil })
	if err == nil || !strings.Contains(err.Error(), "integrating") {
		t.Errorf("a held integration lock gave %v, want an error that says the run is integrating", err)
	}
	if model.IsLaneBusy(home, lanestate.Task, "U1") || model.IsBusy(home, lanestate.Task) {
		t.Error("the integration lock is the lane's or the run's lock")
	}
}
