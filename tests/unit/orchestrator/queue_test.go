package orchestrator_test

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func TestTheDeployWaitsForAQuietMergeQueue(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}})
	cfg.QuietWindow = 20 * time.Millisecond
	var mu sync.Mutex
	var events []string
	var quietSeen atomic.Bool
	enters := 0
	twoEntered := make(chan struct{})
	releaseB := make(chan struct{})
	var closeTwo, closeReleaseB sync.Once
	cfg.OnMergeQueue = func(st orchestrator.MergeQueueState) {
		mu.Lock()
		events = append(events, fmt.Sprintf("%s:%d", st.Event, st.Queued))
		if st.Event == "enter" {
			enters++
			if enters >= 2 {
				closeTwo.Do(func() { close(twoEntered) })
			}
		}
		mu.Unlock()
		if st.Event == "wait" && st.Queued >= 1 {
			closeReleaseB.Do(func() { close(releaseB) })
		}
		if st.Event == "quiet" {
			quietSeen.Store(true)
		}
	}
	s := &script{}
	steps := s.steps()
	origPolicy := steps[orchestrator.Policy]
	steps[orchestrator.Policy] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		select {
		case <-twoEntered:
		case <-time.After(10 * time.Second):
			t.Error("timed out waiting for both lanes to enter merge queue")
		}
		if c.Lane == "b" {
			select {
			case <-releaseB:
			case <-time.After(10 * time.Second):
				t.Error("timed out waiting for merge queue wait while b is queued")
			}
		}
		return origPolicy(c)
	}
	origDeploy := steps[orchestrator.DeployDryRun]
	steps[orchestrator.DeployDryRun] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if !quietSeen.Load() {
			t.Errorf("%s ran deploy-dry-run before merge queue became quiet", c.Lane)
		}
		return origDeploy(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	firstDeploy := min(slices.Index(s.calls, "a/deploy-dry-run"), slices.Index(s.calls, "b/deploy-dry-run"))
	if firstDeploy < slices.Index(s.calls, "a/merge") || firstDeploy < slices.Index(s.calls, "b/merge") {
		t.Fatalf("calls %v: a deploy ran while a lane was still queued to merge", s.calls)
	}
	mu.Lock()
	gotEvents := append([]string(nil), events...)
	mu.Unlock()
	if !slices.Contains(gotEvents, "wait:1") || !slices.Contains(gotEvents, "quiet:0") {
		t.Fatalf("merge queue events missing wait:1 or quiet:0: %v", gotEvents)
	}
}
