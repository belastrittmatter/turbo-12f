package orchestrator_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func eventsOf(t *testing.T, home record.Home, kind string) []record.Event {
	t.Helper()
	all, err := home.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	var out []record.Event
	for _, e := range all {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestAStepThatCouldNotRunRunsAgainWhenTheProductAllowsRetriesAndStopsTheLaneOtherwise(t *testing.T) {
	for _, tc := range []struct {
		name    string
		retries int
		fails   int
		blocked bool
		reruns  int
	}{
		{"no retries stops at the first failure", 0, 1, true, 0},
		{"one retry covers one failure", 1, 1, false, 1},
		{"retries run out", 2, 3, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, home := setup(t)
			cfg.StepRetries = tc.retries
			s := &script{}
			steps := s.steps()
			inner := steps[orchestrator.QC]
			var failed atomic.Int32
			steps[orchestrator.QC] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
				if int(failed.Add(1)) <= tc.fails {
					if failed.Load()%2 == 0 {
						return orchestrator.Outcome{Verdict: record.Blocked, Findings: []record.Finding{{ID: "q", Severity: record.Blocking, Message: "timed out"}}}, nil
					}
					return orchestrator.Outcome{}, errors.New("npm ci timed out")
				}
				return inner(c)
			}
			err := orchestrator.Run(cfg, steps)
			if tc.blocked != errors.Is(err, orchestrator.ErrBlocked) || (!tc.blocked && err != nil) {
				t.Fatalf("run ended with %v, want blocked=%v", err, tc.blocked)
			}
			if got := len(eventsOf(t, home, orchestrator.EvRetried)); got != tc.reruns {
				t.Errorf("%d step-retried events, want %d", got, tc.reruns)
			}
			if count(s.calls, "t1/analyze") != 1 {
				t.Errorf("calls %v: a retried step must not send the lane back to the Analyzer", s.calls)
			}
		})
	}
}

func TestAQuestionIsNeverRetriedAndGoesToAPersonWhenTheProductAnswersNone(t *testing.T) {
	cfg, home := setup(t)
	cfg.StepRetries = 3
	var asked []string
	cfg.Asked = func(c orchestrator.Ctx, asker, question string) {
		asked = append(asked, c.Lane+"/"+asker+": "+question)
	}
	s := &script{}
	steps := s.steps()
	var runs atomic.Int32
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs.Add(1)
		return orchestrator.Outcome{Verdict: record.Blocked, Question: "May the home page stop saying Blog?", Asker: "engineer",
			Findings: []record.Finding{{ID: "engineer-question", Severity: record.Blocking, Message: "question for a person: May the home page stop saying Blog?"}}}, nil
	}
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked, got %v", err)
	}
	if runs.Load() != 1 {
		t.Errorf("the Engineer ran %d times, want 1: a question is not a step that could not run", runs.Load())
	}
	q := eventsOf(t, home, record.EvQuestion)
	if len(q) != 1 || q[0].Role != "engineer" || q[0].Lane != "t1" || q[0].Detail["question"] != "May the home page stop saying Blog?" {
		t.Errorf("question events %+v", q)
	}
	if len(asked) != 1 || asked[0] != "t1/engineer: May the home page stop saying Blog?" {
		t.Errorf("the person was told %v", asked)
	}
	if len(eventsOf(t, home, orchestrator.EvRetried)) != 0 {
		t.Error("a question was retried")
	}
}

func TestTheFactoryAnswersALanesFirstQuestionsItselfThenAsksAPerson(t *testing.T) {
	cfg, home := setup(t)
	cfg.AnswerQuestions = 1
	var asked []string
	cfg.Asked = func(_ orchestrator.Ctx, asker, question string) { asked = append(asked, asker+": "+question) }
	s := &script{}
	steps := s.steps()
	var resumes []string
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		resumes = append(resumes, c.Resume)
		return orchestrator.Outcome{Verdict: record.Blocked, Question: "Which one?", Asker: "engineer",
			Findings: []record.Finding{{ID: "engineer-question", Severity: record.Blocking, Message: "question for a person: Which one?"}}}, nil
	}
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked once the factory's answers are used, got %v", err)
	}
	if len(resumes) != 2 || resumes[0] != "" || !strings.Contains(resumes[1], orchestrator.AnswerForYou) {
		t.Fatalf("the Engineer's passes got %q: the second must carry the factory's answer", resumes)
	}
	if len(asked) != 1 || len(eventsOf(t, home, record.EvQuestion)) != 1 {
		t.Errorf("a person was asked %v, want only the second question", asked)
	}
	decisions, err := home.Decisions("r-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 1 || decisions[0].Kind != "answered-for-you" || !decisions[0].DecidedForYou || decisions[0].Question != "Which one?" || decisions[0].Lane != "t1" {
		t.Errorf("decisions %+v: want the factory's answer on record, for the person to see and change", decisions)
	}
	if p := home.Verify("r-1"); len(p) > 0 {
		t.Fatal(p)
	}
}

func TestTheFactorysAnswersAreCountedFromTheRecordSoARestartDoesNotAnswerAgain(t *testing.T) {
	cfg, home := setup(t)
	cfg.AnswerQuestions = 1
	s := &script{}
	steps := s.steps()
	ask := func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		return orchestrator.Outcome{Verdict: record.Blocked, Question: "Which one?", Asker: "engineer",
			Findings: []record.Finding{{ID: "engineer-question", Severity: record.Blocking, Message: "question for a person: Which one?"}}}, nil
	}
	steps[orchestrator.Engineer] = ask
	_ = orchestrator.Run(cfg, steps)
	var runs atomic.Int32
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs.Add(1)
		return ask(c)
	}
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("want blocked again, got %v", err)
	}
	if runs.Load() != 1 {
		t.Errorf("the restarted Engineer ran %d times, want 1: its one answer was used before the restart", runs.Load())
	}
	if n := len(eventsOf(t, home, record.EvAnswer)); n != 1 {
		t.Errorf("%d answer events, want 1", n)
	}
}
