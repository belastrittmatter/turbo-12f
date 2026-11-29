package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/eval"
	"github.com/huyle-gradion/turbo-12f/internal/project"
)

func init() {
	commands["eval"] = command{
		"run|seams|capture [--dir DIR] [--role ROLES] [--case IDS] [--harness H] [--model M] [--thinking T] [--offline] [--home DIR] [--request ID] [--tokens N] [--lane LANE] [--out DIR] [--id ID] [--expect must-catch|must-not-catch] [--json]",
		cmdEval,
	}
}

func cmdEval(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	switch args[0] {
	case "run":
		return cmdEvalRun(e, args[1:])
	case "seams":
		return cmdEvalSeams(e, args[1:])
	case "capture":
		return cmdEvalCapture(e, args[1:])
	default:
		set.Usage()
		return errUsage
	}
}

func cmdEvalRun(e env, args []string) error {
	sub := flag.NewFlagSet("t12 eval run", flag.ContinueOnError)
	sub.SetOutput(e.stderr)
	sub.Usage = func() {
		fmt.Fprintln(e.stderr, "usage: t12 eval run [--dir DIR] [--role ROLES] [--case IDS] [--harness H] [--model M] [--thinking T] [--offline] [--json]")
	}
	dir := sub.String("dir", "", "directory of golden fixture JSON files (default: embedded fixtures)")
	roleRaw := sub.String("role", "", "comma-separated role filter (code-review, spec-judge, deslop, strategist, red-team)")
	caseRaw := sub.String("case", "", "comma-separated case ID filter")
	harness := sub.String("harness", "", "model harness (agy, omp, claude)")
	model := sub.String("model", "", "model override")
	thinking := sub.String("thinking", "", "thinking budget override")
	offline := sub.Bool("offline", false, "replay using built-in offline fixture responses")
	asJSON := sub.Bool("json", false, "print JSON output")
	if err := parse(sub, args); err != nil {
		return err
	}

	var cases []eval.EvalCase
	var err error
	if strings.TrimSpace(*dir) != "" {
		cases, err = eval.LoadFixturesDir(*dir)
	} else {
		cases, err = eval.EmbeddedFixtures()
	}
	if err != nil {
		return err
	}

	roles, err := parseEvalRoles(*roleRaw)
	if err != nil {
		return err
	}
	ids := splitCommaList(*caseRaw)
	if len(roles) > 0 || len(ids) > 0 {
		cases, err = eval.FilterCases(cases, roles, ids)
		if err != nil {
			return err
		}
	}

	session := e.EvalSession
	if *offline && session == nil {
		session = eval.OfflineSession(cases)
	}
	summary, err := eval.RunSuite(cases, eval.RunConfig{
		Harness:  *harness,
		Model:    *model,
		Thinking: *thinking,
		Session:  session,
		DB:       e.DB,
	})
	if err != nil {
		return err
	}

	if *asJSON {
		if err := writeEvalJSON(e.stdout, summary); err != nil {
			return err
		}
	} else {
		printEvalSummary(e.stdout, summary)
	}
	if summary.Failed > 0 {
		return errFailed
	}
	return nil
}

func cmdEvalSeams(e env, args []string) error {
	sub := flag.NewFlagSet("t12 eval seams", flag.ContinueOnError)
	sub.SetOutput(e.stderr)
	sub.Usage = func() {
		fmt.Fprintln(e.stderr, "usage: t12 eval seams --home DIR --request ID [--tokens N] [--json]")
	}
	home := sub.String("home", "", "state home")
	req := sub.String("request", "", "request id")
	tokens := sub.Int("tokens", project.DefaultRetryTokens, "retry tokens per top-level task")
	asJSON := sub.Bool("json", false, "print JSON output")
	if err := parse(sub, args, "home", "request"); err != nil {
		return err
	}

	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	rep := eval.CheckAllSeams(h, *req, *tokens)
	if *asJSON {
		if err := writeEvalJSON(e.stdout, rep); err != nil {
			return err
		}
	} else if rep.Passed {
		fmt.Fprintf(e.stdout, "request %s: all 4 handoff seams passed\n", *req)
	} else {
		for _, iss := range rep.Issues {
			lanePart := ""
			if iss.Lane != "" {
				lanePart = " lane=" + iss.Lane
			}
			fmt.Fprintf(e.stdout, "FAIL [%s/%s%s] %s\n", iss.Seam, iss.Rule, lanePart, iss.Message)
		}
	}
	if !rep.Passed {
		return errFailed
	}
	return nil
}

func cmdEvalCapture(e env, args []string) error {
	sub := flag.NewFlagSet("t12 eval capture", flag.ContinueOnError)
	sub.SetOutput(e.stderr)
	sub.Usage = func() {
		fmt.Fprintln(e.stderr, "usage: t12 eval capture --home DIR --request ID --lane LANE --role ROLE --out DIR [--id ID] [--expect must-catch|must-not-catch]")
	}
	home := sub.String("home", "", "state home")
	req := sub.String("request", "", "request id")
	lane := sub.String("lane", "", "lane id")
	roleStr := sub.String("role", "", "role name (code-review, spec-judge, deslop, strategist, red-team)")
	outDir := sub.String("out", "", "output directory for sanitized fixture JSON")
	caseID := sub.String("id", "", "optional case id override")
	expect := sub.String("expect", "", "expectation mode: must-catch or must-not-catch")
	if err := parse(sub, args, "home", "request", "lane", "role", "out"); err != nil {
		return err
	}

	role, err := eval.ParseRole(*roleStr)
	if err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	captured, outPath, err := eval.Capture(eval.CaptureInput{
		Home:    h,
		Request: *req,
		Lane:    *lane,
		Role:    role,
		OutDir:  *outDir,
		CaseID:  *caseID,
		Expect:  *expect,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "captured %s (%s) -> %s\n", captured.ID, captured.Role, outPath)
	return nil
}

func parseEvalRoles(raw string) ([]eval.Role, error) {
	parts := splitCommaList(raw)
	if len(parts) == 0 {
		return nil, nil
	}
	out := make([]eval.Role, 0, len(parts))
	for _, p := range parts {
		r, err := eval.ParseRole(p)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func splitCommaList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func writeEvalJSON(w io.Writer, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", raw)
	return err
}

func printEvalSummary(w io.Writer, s eval.SuiteSummary) {
	for _, r := range s.Results {
		status := "PASS"
		if !r.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(w, "%s %s (%s): recall=%.2f precision=%.2f attempts=%d first_attempt=%t\n",
			status, r.CaseID, r.Role, r.Recall, r.Precision, r.Trajectory.Attempts, r.Trajectory.FirstAttemptValid)
		for _, f := range r.Failures {
			fmt.Fprintf(w, "  - %s\n", f)
		}
	}
	fmt.Fprintf(w, "summary: %d/%d passed, mean_recall=%.2f, mean_precision=%.2f, first_attempt=%.2f\n",
		s.Passed, s.Total, s.MeanRecall, s.MeanPrecision, s.FirstAttemptRate)
}
