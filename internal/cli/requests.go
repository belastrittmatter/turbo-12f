package cli

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func init() {
	commands["conversation"] = command{"status|report|decisions|reports|verify|list|issues [--home DIR] [--conversation ID] [--add REF] [--remove REF] [--set REF] [--clear] [--issues-file PATH] [--note TEXT] [--by ACTOR] [--json] [--detailed] [--lane L]", cmdRequest}
	commands["request"] = command{"status|report|decisions|reports|verify|list|issues [--home DIR] [--request ID] [--add REF] [--remove REF] [--set REF] [--clear] [--issues-file PATH] [--note TEXT] [--by ACTOR] [--json] [--detailed] [--lane L]", cmdRequest}
}

func conversationFlag(set *flag.FlagSet, usage string) *string {
	var id string
	set.StringVar(&id, "conversation", "", usage)
	set.StringVar(&id, "request", "", "alias for --conversation")
	return &id
}

func resolveHomeDir(home string) (string, error) {
	resolved, err := record.ResolveHome(home)
	if err != nil {
		return "", err
	}
	dir, err := absHome(resolved)
	if err != nil {
		return "", err
	}
	return filepath.Clean(dir), nil
}

func openHome(home string) (record.Home, error) {
	dir, err := resolveHomeDir(home)
	if err != nil {
		return record.Home{}, err
	}
	return record.Open(dir)
}

func openActiveHome(home string) (record.Home, func(), error) {
	h, err := openHome(home)
	if err != nil {
		return record.Home{}, nil, err
	}
	unlock, err := h.AcquireActivity()
	if err != nil {
		return record.Home{}, nil, err
	}
	return h, unlock, nil
}

func openHomeMode(home string, lock bool) (record.Home, func(), error) {
	if lock {
		return openActiveHome(home)
	}
	h, err := openHome(home)
	if err != nil {
		return record.Home{}, nil, err
	}
	return h, func() {}, nil
}

func cmdRequest(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	if verb == "issues" {
		return cmdRequestIssues(e, set, args[1:])
	}
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	asJSON := set.Bool("json", false, "print JSON")
	detailed := set.Bool("detailed", false, "status|report|decisions: the detailed view instead of the plain one")
	lane := set.String("lane", "", "report: one lane's summary")
	if err := parse(set, args[1:]); err != nil {
		return err
	}
	h, err := openHome(*home)
	if err != nil {
		return err
	}
	if verb == "list" {
		ids, err := h.Requests()
		if err != nil {
			return err
		}
		for _, id := range ids {
			st, err := h.Status(id)
			if err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "%s\t%s\t%s\n", id, st.State, st.Title)
		}
		return nil
	}
	if *req == "" {
		fmt.Fprintln(e.stderr, "t12: --conversation is required")
		return errUsage
	}
	switch verb {
	case "status":
		return writeRequestStatus(e, h, *req, *detailed, *asJSON)
	case "report":
		if *detailed && *lane != "" {
			return usageError(set, "--detailed cannot be combined with --lane")
		}
		if err := runRequestReport(e, h, *req, *lane, *detailed); err != nil {
			return err
		}
	case "decisions":
		return writeRequestDecisions(e, h, *req, *detailed, *asJSON)
	case "reports":
		rs, err := h.Reports(*req)
		if err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(e, rs)
		}
		for _, r := range rs {
			stub := ""
			if r.Stub {
				stub = " (stub)"
			}
			fmt.Fprintf(e.stdout, "%s/%s%s: %s, %d finding(s), $%.2f, %.0fs\n  did: %s\n  next: %s\n", r.Role, r.Step, stub, r.Verdict, len(r.Findings), r.Cost.USD, r.Cost.Seconds, strings.Join(r.Did, "; "), r.Next)
		}
	case "verify":
		problems := h.Verify(*req)
		if len(problems) > 0 {
			for _, p := range problems {
				fmt.Fprintln(e.stdout, p)
			}
			return errFailed
		}
		fmt.Fprintf(e.stdout, "conversation %s: event chain and every blob verified\n", *req)
	default:
		set.Usage()
		return errUsage
	}
	return nil
}

func runRequestReport(e env, h record.Home, req, lane string, detailed bool) error {
	var text string
	var err error
	switch {
	case lane != "":
		text, err = rollup.LaneSummary(h, req, lane)
	case detailed:
		text, err = rollup.Detailed(h, req)
	default:
		text, err = rollup.Plain(h, req)
	}
	if err != nil {
		return err
	}
	fmt.Fprint(e.stdout, text)
	return nil
}

func writeRequestStatus(e env, h record.Home, req string, detailed, asJSON bool) error {
	if req != "" {
		if asJSON {
			st, err := h.Status(req)
			if err != nil {
				return err
			}
			return writeJSON(e, st)
		}
		text, err := rollup.Status(h, req, detailed)
		if err != nil {
			return err
		}
		fmt.Fprint(e.stdout, text)
		return nil
	}
	ids, err := h.Requests()
	if err != nil {
		return err
	}
	if asJSON {
		statuses := make([]record.Status, 0, len(ids))
		for _, id := range ids {
			st, err := h.Status(id)
			if err != nil {
				return err
			}
			statuses = append(statuses, st)
		}
		return writeJSON(e, statuses)
	}
	for _, id := range ids {
		st, err := h.Status(id)
		if err != nil {
			return err
		}
		now, err := rollup.Now(h, id)
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "%s\t%s\n  %s\n", id, st.Title, now)
	}
	return nil
}

func writeRequestDecisions(e env, h record.Home, req string, detailed, asJSON bool) error {
	ds, err := h.Decisions(req)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(e, ds)
	}
	shown := 0
	for _, d := range ds {
		if !detailed && !d.DecidedForYou {
			continue
		}
		shown++
		if detailed {
			fmt.Fprintf(e.stdout, "%s %s by %s\n  %s -> %s\n  options: %s\n  why: %s\n", d.ID, d.Kind, d.By, d.Question, d.Choice, strings.Join(d.Options, " | "), d.Reason)
			continue
		}
		fmt.Fprintf(e.stdout, "- %s %s\n  %s\n  Change it: t12 change --home %s --request %s --decision %s --to \"...\"\n", d.Question, d.Choice, d.Reason, h.Dir, req, d.ID)
	}
	if shown == 0 {
		fmt.Fprintln(e.stdout, "Nothing was chosen for you.")
	}
	return nil
}

func cmdRequestIssues(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	clearAll := set.Bool("clear", false, "clear all attached GitHub issues")
	issuesFile := set.String("issues-file", "", "JSON array snapshot of GitHub issues")
	note := set.String("note", "", "optional note describing why issues were updated")
	by := set.String("by", "", "who updated the issues")
	asJSON := set.Bool("json", false, "print JSON output")
	var addRefs, removeRefs, setRefs stringList
	set.Var(&addRefs, "add", "GitHub issue ref or URL to add (repeatable)")
	set.Var(&removeRefs, "remove", "GitHub issue ref or URL to remove (repeatable)")
	set.Var(&setRefs, "set", "replace attached GitHub issues (repeatable)")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	if set.NArg() > 0 {
		set.Usage()
		return errUsage
	}

	mutating := len(addRefs) > 0 || len(removeRefs) > 0 || len(setRefs) > 0 || *clearAll || *issuesFile != ""
	if !mutating {
		if *note != "" || *by != "" {
			fmt.Fprintln(e.stderr, "t12: --note and --by require --add, --remove, --set, --clear, or --issues-file")
			return errUsage
		}
		h, err := openHome(*home)
		if err != nil {
			return err
		}
		if events, err := h.Events(*req); err != nil {
			return err
		} else if len(events) == 0 {
			return fmt.Errorf("conversation %s not found", *req)
		}
		view, err := rolecontext.View(h, *req)
		if err != nil {
			return err
		}
		issues := view.Issues
		if issues == nil {
			issues = []rolecontext.AttachedIssue{}
		}
		if *asJSON {
			return writeJSON(e, map[string]any{
				"request":    *req,
				"repository": view.Repository,
				"issues":     issues,
				"max_issues": view.MaxIssues,
			})
		}
		if len(issues) == 0 {
			fmt.Fprintf(e.stdout, "%s: no attached issues (max %d)\n", *req, view.MaxIssues)
			return nil
		}
		for _, iss := range issues {
			fmt.Fprintf(e.stdout, "%s\t%s\t%s\t%s\n", iss.Ref, iss.State, iss.Title, iss.URL)
		}
		return nil
	}

	h, unlock, err := openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	res, view, err := applyRequestIssueUpdate(e, h, *req, addRefs, removeRefs, setRefs, *clearAll, *issuesFile, *note, *by)
	if err != nil {
		return err
	}
	issues := view.Issues
	if issues == nil {
		issues = []rolecontext.AttachedIssue{}
	}
	if *asJSON {
		return writeJSON(e, map[string]any{
			"request":    res.Request,
			"turn":       res.Turn,
			"ready":      res.Ready,
			"waiting":    res.Waiting,
			"message":    strings.TrimSpace(res.Message),
			"questions":  res.Questions,
			"repository": view.Repository,
			"issues":     issues,
			"max_issues": view.MaxIssues,
		})
	}
	fmt.Fprintf(e.stdout, "request: %s (turn %d, %d of %d issues)\n\n%s\n", res.Request, res.Turn, len(issues), view.MaxIssues, strings.TrimSpace(res.Message))
	return nil
}
