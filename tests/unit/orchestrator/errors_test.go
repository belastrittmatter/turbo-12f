package orchestrator_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

// corruptEventsLog leaves the request's event log unreadable and closed to further events: a row no event can be
// read from at the end of the chain, and a constraint that refuses any later row (test schema only).
func corruptEventsLog(t *testing.T, home record.Home, req string) {
	t.Helper()
	stream := record.RequestStream(req)
	head, err := home.DB.EventHead(context.Background(), stream)
	if err != nil {
		t.Fatal(err)
	}
	dbtest.Tamper(t, home.DB,
		db.S(`INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, $2, $3, 'corrupt', $4::bytea, '[]'::jsonb)`,
			stream, head.Seq+1, head.Hash, []byte("[]")),
		db.S(fmt.Sprintf(`ALTER TABLE events ADD CONSTRAINT corrupt_log CHECK (stream <> '%s' OR seq <= %d)`, stream, head.Seq+1)))
}

func TestBlockedPreservesErrBlockedWhenEventAppendFails(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t)
	s := &script{}
	steps := s.steps()
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		corruptEventsLog(t, home, c.Request)
		return orchestrator.Outcome{}, errors.New("analyzer crashed")
	}

	err := orchestrator.Run(cfg, steps)
	if err == nil {
		t.Fatal("expected blocked error, got nil")
	}
	if !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("error %v does not wrap ErrBlocked", err)
	}
	if !strings.Contains(err.Error(), "analyzer crashed") {
		t.Fatalf("error %q lost original cause", err.Error())
	}
	if !strings.Contains(err.Error(), "record blocked event") {
		t.Fatalf("error %q did not surface failed blocked-event append", err.Error())
	}
}

func TestCorruptEventsLogPropagatesFromRunAndDependencyChecks(t *testing.T) {
	t.Parallel()

	t.Run("corrupt log before run aborts instead of masking dependencies", func(t *testing.T) {
		t.Parallel()
		t1 := strategist.Task{ID: "t1", Type: "feature", Title: "first", Criteria: []string{"R1"}}
		t2 := strategist.Task{ID: "t2", Type: "feature", Title: "second", Criteria: []string{"R2"}, DependsOn: []string{"t1"}}
		cfg, home := setup(t, t1, t2)
		if err := orchestrator.QueueTasks(home, cfg.Request, cfg.Tasks); err != nil {
			t.Fatal(err)
		}
		corruptEventsLog(t, home, cfg.Request)
		s := &script{}
		err := orchestrator.Run(cfg, s.steps())
		if err == nil {
			t.Fatal("expected error for corrupt event log, got nil")
		}
		if errors.Is(err, orchestrator.ErrBlocked) || errors.Is(err, orchestrator.ErrWaiting) {
			t.Fatalf("corrupt event log should not be masked as %v", err)
		}
		if len(s.calls) != 0 {
			t.Fatalf("corrupt log ran steps: %v", s.calls)
		}
	})

	t.Run("paused dependency pauses dependent and blocks when none done", func(t *testing.T) {
		t.Parallel()
		t1 := strategist.Task{ID: "t1", Type: "feature", Title: "first", Criteria: []string{"R1"}}
		t2 := strategist.Task{ID: "t2", Type: "feature", Title: "second", Criteria: []string{"R2"}, DependsOn: []string{"t1"}}
		cfg, home := setup(t, t1, t2)
		cfg.FixAttempts = 0
		cfg.Tokens = 0
		s := &script{fail: map[string][]record.Verdict{"t1/qc": {record.Fail}}}
		err := orchestrator.Run(cfg, s.steps())
		if !errors.Is(err, orchestrator.ErrBlocked) {
			t.Fatalf("expected ErrBlocked when all tasks pause, got %v", err)
		}
		paused, perr := orchestrator.Paused(home, cfg.Request)
		if perr != nil {
			t.Fatal(perr)
		}
		if !strings.Contains(paused["t2"], "t1") {
			t.Fatalf("expected t2 to pause on t1, got paused=%v", paused)
		}
		if count(s.calls, "t2/analyze") != 0 || count(s.calls, "release/release") != 0 {
			t.Fatalf("unexpected calls when dependency paused: %v", s.calls)
		}
	})

	t.Run("merge after release reruns release and quiet rerun skips it", func(t *testing.T) {
		t.Parallel()
		t1 := strategist.Task{ID: "t1", Type: "feature", Title: "first", Criteria: []string{"R1"}}
		t2 := strategist.Task{ID: "t2", Type: "feature", Title: "second", Criteria: []string{"R2"}, DependsOn: []string{"t1"}}
		cfg, home := setup(t, t1, t2)
		s := &script{}
		if err := orchestrator.Run(cfg, s.steps()); err != nil {
			t.Fatal(err)
		}
		if count(s.calls, "release/release") != 1 {
			t.Fatalf("first run release calls = %d, want 1", count(s.calls, "release/release"))
		}

		s2 := &script{}
		if err := orchestrator.Run(cfg, s2.steps()); err != nil {
			t.Fatal(err)
		}
		if count(s2.calls, "release/release") != 0 {
			t.Fatalf("rerun without new merge ran release %d times", count(s2.calls, "release/release"))
		}

		if err := home.StepDone(cfg.Request, "t2", orchestrator.Merge, map[string]any{"by": "orchestrator"}); err != nil {
			t.Fatal(err)
		}
		s3 := &script{}
		if err := orchestrator.Run(cfg, s3.steps()); err != nil {
			t.Fatal(err)
		}
		if count(s3.calls, "release/release") != 1 {
			t.Fatalf("rerun after new merge ran release %d times, want 1", count(s3.calls, "release/release"))
		}
	})
}
