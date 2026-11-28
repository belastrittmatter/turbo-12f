package contextcreator

import (
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// DefaultRetryTokens is the budget of retries a conversation has (T35): each hand-over the gates refuse after the
// in-session repairs, and each gate-4 send-back, costs one; the last one filed is a problem for the person.
const DefaultRetryTokens = 3

// maxStoredErrors is the most structured errors the state keeps for the next session.
const maxStoredErrors = 20

func (e *Engine) retryTokens() int {
	if e.RetryTokens > 0 {
		return e.RetryTokens
	}
	return DefaultRetryTokens
}

// sessionFailed handles a Context creator session (a turn or the spec writer) that gave no accepted call. The
// refused call's errors are kept for the next session. A rate limit pauses the conversation; a folder the gates
// refused after the in-session repairs costs a retry token and, while tokens are left, the step runs again at
// once; any other end pauses it as interrupted. stop is true when the step must not run again now; err is the
// error to return (nil for a pause the conversation reports itself).
func (e *Engine) sessionFailed(st *State, res *Result, f *sessionFail, paused string) (stop bool, err error) {
	if len(f.errs) > 0 {
		st.Errors = f.errs[:min(len(f.errs), maxStoredErrors)]
	}
	now := e.Now()
	switch {
	case f.status == omprpc.StatusRateLimited:
		st.PausedFor = PausedRateLimit
		_ = e.logEvent(st, LogEvent{Type: LogRateLimit, Detail: f.detail}, now)
		return true, e.failed(st, f)
	case f.gateRefused:
		_ = e.logEvent(st, LogEvent{Type: LogGateResult, Gate: "1-3", Passed: new(false), Detail: firstErrors(st.Errors, 3)}, now)
		if e.spendToken(st, res, "1-3", gatesProblem(st)) {
			return true, e.store.Save(st, now)
		}
		return false, e.store.Save(st, now)
	}
	st.PausedFor = paused
	return true, e.failed(st, f)
}

// spendToken takes one retry token for a failure of gate (1-3 or 4). When none is left it files the problem
// (plain language, for the person) and pauses the conversation; it returns true then.
func (e *Engine) spendToken(st *State, res *Result, gate, problem string) (exhausted bool) {
	st.RetryTokensLeft--
	now := e.Now()
	_ = e.logEvent(st, LogEvent{Type: LogRetry, Gate: gate, TokensLeft: new(max(st.RetryTokensLeft, 0)),
		Detail: firstErrors(st.Errors, 3)}, now)
	if st.RetryTokensLeft > 0 {
		return false
	}
	st.Problems = append(st.Problems, Problem{ID: len(st.Problems) + 1, Gate: gate, Text: problem, At: now.UTC().Format(time.RFC3339)})
	st.PausedFor = PausedProblem
	_ = e.logEvent(st, LogEvent{Type: LogProblem, Gate: gate, Detail: problem}, now)
	res.note("\nThe conversation is paused: a problem the Context creator cannot solve alone is filed (%s)\n"+
		"The person is told at the start of the next run: t12-cc resume --home %s --id %s\n", problem, e.Home, st.ID)
	return true
}

func firstErrors(errs []GateError, n int) string {
	var out []string
	for _, e := range errs[:min(len(errs), n)] {
		out = append(out, e.String())
	}
	return strings.Join(out, "; ")
}

// gatesProblem says, to a person, that the change folder could not be made to pass the checks.
func gatesProblem(st *State) string {
	var what []string
	for _, e := range st.Errors[:min(len(st.Errors), 3)] {
		what = append(what, e.Message)
	}
	text := fmt.Sprintf("I could not put what we agreed into a form the factory accepts, after %d tries.", st.RetryTokens)
	if len(what) > 0 {
		text += " What kept going wrong: " + strings.Join(what, "; ") + "."
	}
	return text
}

// sentBackProblem says, to a person, that the people who would build this still read it differently.
func sentBackProblem(st *State) string {
	var what []string
	for _, g := range st.BuilderGaps[:min(len(st.BuilderGaps), 3)] {
		what = append(what, fmt.Sprintf("%s (%s)", g.Name, g.Reason))
	}
	text := fmt.Sprintf("The people who would build this still read it differently after %d rounds.", st.RetryTokens)
	if len(what) > 0 {
		text += " They disagree on: " + strings.Join(what, "; ") + "."
	}
	return text
}

// gateFailed pauses the conversation after gate 4 could not finish.
func (e *Engine) gateFailed(st *State, err error) error {
	if g, ok := err.(*gate4Error); ok && g.rateLimited {
		st.PausedFor = PausedRateLimit
		_ = e.logEvent(st, LogEvent{Type: LogRateLimit, Detail: g.msg}, e.Now())
	} else {
		st.PausedFor = PausedGate4
	}
	return e.failed(st, err)
}

// problemPrefix is the text that goes in front of the first message of a run: every problem the person has not
// heard yet, marked as told. It is "" when there is none.
func problemPrefix(st *State) string {
	var told []string
	for i := range st.Problems {
		if !st.Problems[i].Shown {
			st.Problems[i].Shown = true
			told = append(told, st.Problems[i].Text)
		}
	}
	if len(told) == 0 {
		return ""
	}
	return "Before we go on, something I could not solve on my own: " + strings.Join(told, " ") + "\n\n"
}
