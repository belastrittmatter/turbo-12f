package unit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// A review that asked for changes stands on the candidate commit; the final step must see a new commit
// (Python: test_changes_requested_sends_the_run_back_to_the_analyzer, the engine half).

func engWithChangesRequested(t *testing.T, reviewedCommit string) *engCase {
	t.Helper()
	c := engToFinal(t)
	tip := c.head()
	if reviewedCommit == "" {
		reviewedCommit = tip
	}
	report := filepath.Join(t.TempDir(), "review-reviewer-bugs-1.md")
	if err := os.WriteFile(report, []byte("F1: handle negatives\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.run["candidate"] = map[string]any{"commit": reviewedCommit}
	c.run["required_reviews"] = []any{"reviewer-bugs"}
	c.run["reviews"] = []any{map[string]any{"role": "reviewer-bugs", "commit": reviewedCommit, "voided": false,
		"verdict": "changes-requested", "report": map[string]any{"path": report, "name": "review-reviewer-bugs-1.md"}}}
	return c
}

func TestEngFinalRefusesATipTheReviewAskedChangesOnAndPausesWithTheReport(t *testing.T) {
	t.Parallel()
	c := engWithChangesRequested(t, "")
	_, err := c.eng.Final()
	c.wantRefused(err, "no-new-commit")
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "attempts.green", c.attempts("green"), 1)
	engEqual(t, "phase", c.run["phase"], "paused")
	esc := c.lastEscalation()
	engEqual(t, "kind", esc["kind"], "no-new-commit")
	engContains(t, "question", model.Str(esc["question"]), "asked for changes on "+c.head()[:12])
	engContains(t, "question", model.Str(esc["question"]), "review-reviewer-bugs-1.md")
	engContains(t, "question carries the report", model.Str(esc["question"]), "F1: handle negatives")
	engEqual(t, "no test ran", len(c.host.runs), 2)
}

func TestEngFinalAcceptsANewCommitAfterAReviewAskedChanges(t *testing.T) {
	t.Parallel()
	c := engWithChangesRequested(t, "an-older-commit")
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "phase", c.run["phase"], "qc")
	engEqual(t, "candidate", model.Obj(c.run["candidate"])["commit"], c.head())
}

func TestEngFinalAVoidedReviewAskingChangesDoesNotBlock(t *testing.T) {
	t.Parallel()
	c := engWithChangesRequested(t, "")
	model.Obj(model.List(c.run["reviews"])[0])["voided"] = true
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "phase", c.run["phase"], "qc")
}

func TestEngFinalNoNewCommitAtTheAttemptLimitPausesOnceForTheAttemptLimit(t *testing.T) {
	t.Parallel()
	c := engWithChangesRequested(t, "")
	model.Obj(c.tdd["attempts"])["green"] = 3
	msg, err := c.eng.Final()
	if err != nil {
		t.Fatalf("err = %v, want a pause message", err)
	}
	engContains(t, "message", msg, "paused")
	escalations := model.List(c.run["escalations"])
	engEqual(t, "escalations", len(escalations), 1)
	engEqual(t, "kind", model.Obj(escalations[0])["kind"], "attempt-limit")
}
