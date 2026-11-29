package engineer

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var checkNames = []struct{ check, done string }{
	{CheckNewTest, "A new test file matching the test globs exists"},
	{CheckFailsOnBase, "Every new test file fails on the base commit"},
	{CheckPassesOnCandidate, "The new tests pass on the candidate"},
	{CheckComments, "No added line is a code comment"},
	{CheckDiffCap, "The diff is within its size cap"},
	{CheckBuild, "The build passes"},
	{CheckProtected, "No protected path changed"},
}

func (r *run) finish() error {
	in, res := r.in, &r.res
	res.Backend = r.prod.backend
	if res.Backend == "" {
		res.Backend = r.prod.adapter
	}
	ended := time.Now()
	res.Cost.Harness, res.Cost.Model, res.Cost.Thinking, res.Cost.Seconds = in.Harness, in.Model, in.Thinking, ended.Sub(r.started).Seconds()
	if res.Candidate != "" {
		diff, err := gitio.Run(in.Worktree, "diff", "--no-color", r.base, res.Candidate)
		if err != nil {
			return err
		}
		if err := r.evidence("candidate.diff", []byte(diff+"\n")); err != nil {
			return err
		}
	}
	if err := r.evidence("summary.md", []byte(r.summaryText())); err != nil {
		return err
	}
	report := record.RoleReport{
		Role: Role, Request: in.Request, Lane: in.Lane, Step: Step, Verdict: res.Verdict,
		Did: r.did, Done: r.doneLines(), NotDone: r.notDoneLines(), Next: r.nextText(),
		Findings: res.Findings, Evidence: r.refs, Started: r.started.UTC(), Ended: ended.UTC(), Cost: res.Cost,
	}
	report.Context, report.Docs = r.context, r.docs
	if in.Cage != nil {
		report.Cage = in.Cage.String()
	}
	report.Did = append(report.Did, fmt.Sprintf("Ran project commands under the %s backend; the agent session ran under the %s harness with the factory guard hook, its commands in the lane cage %s", res.Backend, in.Harness, report.Cage))
	if res.Candidate != "" {
		report.Did = append(report.Did, fmt.Sprintf("Judged candidate %.12s against base %.12s", res.Candidate, r.base))
	}
	report.Did = append(report.Did, fmt.Sprintf("Gave the session instructions from %s (sha256 %.12s)", PromptFile, r.promptSHA))
	ref, err := in.Home.WriteReport(report)
	if err != nil {
		return err
	}
	res.Report, res.ReportRef = report, ref
	return nil
}

func (r *run) failedChecks() map[string]bool {
	out := map[string]bool{}
	for _, f := range r.res.Findings {
		out[f.Rule] = true
	}
	return out
}

func (r *run) doneLines() []string {
	if r.res.Candidate == "" || r.res.Question != "" {
		return nil
	}
	failedSet := r.failedChecks()
	var out []string
	for _, c := range checkNames {
		if !failedSet[c.check] {
			out = append(out, c.done)
		}
	}
	return out
}

func (r *run) notDoneLines() []string {
	res := r.res
	switch {
	case res.Question != "":
		return []string{"The change was not made: the session escalated with a question for a person"}
	case res.ExecutionFailure:
		return []string{fmt.Sprintf("The session ended %q before it gave an accepted answer, so there is no candidate", res.SessionStatus)}
	}
	var out []string
	for _, f := range res.Findings {
		first, _, _ := strings.Cut(f.Message, "\n")
		out = append(out, first)
	}
	return out
}

func (r *run) nextText() string {
	res := r.res
	switch {
	case res.Question != "":
		return "The Orchestrator puts the question to the person and resumes the Engineer with the answer"
	case res.RateLimited:
		return "The Orchestrator retries the Engineer step later: the provider refused for load and nothing was judged"
	case res.ExecutionFailure:
		return "The Orchestrator retries the Engineer step as an execution failure (free, bounded), then files a Problem"
	case res.Verdict == record.Pass:
		return fmt.Sprintf("QC static runs on candidate %.12s", res.Candidate)
	case res.DiffCap:
		return "The Analyzer splits the task: the diff is over its cap (no token cost)"
	case res.TurnCap:
		return "The Orchestrator resumes the Engineer as a fix attempt to continue from the uncommitted work in the worktree"
	}
	return fmt.Sprintf("Fix attempts are spent (%d of %d); the Strategist routes the findings", res.FixAttemptsUsed, r.in.FixAttempts)
}

func (r *run) summaryText() string {
	res := r.res
	var b strings.Builder
	fmt.Fprintf(&b, "# Engineer %s\n\nVerdict: %s\n\n", r.in.Lane, res.Verdict)
	if res.Summary != "" {
		b.WriteString("## Summary\n\n" + res.Summary + "\n\n")
	}
	if len(res.Tests) > 0 {
		b.WriteString("## New tests\n\n")
		for _, t := range slices.Clone(res.Tests) {
			b.WriteString("- " + t + "\n")
		}
		b.WriteString("\n")
	}
	if len(res.Requirements)+len(res.Scenarios) > 0 {
		fmt.Fprintf(&b, "## Covered\n\nRequirements: %s\n\nScenarios: %s\n\n", strings.Join(res.Requirements, ", "), strings.Join(res.Scenarios, ", "))
	}
	fmt.Fprintf(&b, "Sessions: %d, fix attempts used: %d of %d, diff lines: %d\n", res.Sessions, res.FixAttemptsUsed, r.in.FixAttempts, res.DiffLines)
	return b.String()
}
