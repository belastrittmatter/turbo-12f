package cli

import (
	"flag"
	"fmt"
	"os/user"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func init() {
	commands["bugbash"] = command{"mark|report [--home DIR] --conversation ID --by EMAIL [--step N --result pass|fail] [--note TEXT] [--id NEWID]", cmdBugbash}
}

func cmdBugbash(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "the conversation whose bug bash this is")
	by := set.String("by", "", "who tested (t12 ui passes the signed-in email)")
	step := set.Int("step", 0, "mark: the step number in the acceptance test script")
	result := set.String("result", "", "mark: pass or fail")
	note := set.String("note", "", "mark: what you saw (required for a fail); report: the bug in your words")
	id := set.String("id", "", "the bug's new conversation id (t12 ui picks it); empty is a fresh one")
	if err := parse(set, args[1:], "conversation"); err != nil {
		return err
	}
	switch verb {
	case "mark":
		switch *result {
		case "pass":
		case "fail":
			if strings.TrimSpace(*note) == "" {
				return fmt.Errorf("--note is required for a fail: say what you saw")
			}
		default:
			return fmt.Errorf("--result is pass or fail")
		}
	case "report":
		if strings.TrimSpace(*note) == "" {
			return fmt.Errorf("--note is required: say what went wrong")
		}
	default:
		set.Usage()
		return errUsage
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	if *by == "" {
		if u, err := user.Current(); err == nil {
			*by = u.Username
		}
	}
	b, err := release.BoundOf(h, *req)
	if err != nil {
		return err
	}
	change, err := spec.LoadAt(b.Repo, b.Project.Branches.Staging, b.Change)
	if err != nil {
		return err
	}
	if verb == "report" {
		return reportBug(e, h, b, *req, *by, *id, fmt.Sprintf("Bug found in the bug bash of %q: %s", change.Title, strings.TrimSpace(*note)))
	}
	steps := spec.UATSteps(change)
	if *step < 1 || *step > len(steps) {
		return fmt.Errorf("the acceptance test script has steps 1 to %d", len(steps))
	}
	s := steps[*step-1]
	if _, err := h.Append(*req, record.Event{Type: record.EvUATResult, Detail: map[string]any{
		"step": s.N, "scenario": s.Scenario, "result": *result, "note": strings.TrimSpace(*note), "by": *by}}); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "step %d (%s): %s\n", s.N, s.Name, *result)
	if *result == "pass" {
		return nil
	}
	text := fmt.Sprintf("Bug found in the bug bash of %q: step %d, %q (scenario %s). I started from %s, did %s, and expected %s. What I saw: %s",
		change.Title, s.N, s.Name, s.Scenario, s.Start, s.Do, s.Expect, strings.TrimSpace(*note))
	return reportBug(e, h, b, *req, *by, *id, text)
}

func reportBug(e env, h record.Home, b release.Bound, req, by, id, text string) error {
	if id == "" {
		id = record.NewRequestID(time.Now())
	}
	res, err := rolecontext.Start(h, id, text, rolecontext.Options{
		ProjectDir: b.Repo,
		Person:     by,
		Session:    e.AskSession,
	})
	if err != nil {
		return err
	}
	if _, err := h.Append(req, record.Event{Type: record.EvBugReported, Detail: map[string]any{"request": res.Request, "by": by}}); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "bug reported as request %s (turn %d)\n\n%s\n", res.Request, res.Turn, strings.TrimSpace(res.Message))
	return nil
}
