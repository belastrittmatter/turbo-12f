package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func init() {
	commands["status"] = command{"[--home DIR] [--conversation ID [--detailed] [--json]]  (old flow: --task-id ID [--unit U])", cmdStatus}
	commands["report"] = command{"[--home DIR] --conversation ID [--detailed | --lane L]  (old flow: --home DIR [--json])", cmdReport}
	commands["decisions"] = command{"[--home DIR] --conversation ID [--detailed] [--json]", cmdDecisions}
	commands["change"] = command{"[--home DIR] --conversation ID --decision ID --to TEXT", cmdChange}
	commands["watch"] = command{"[--home DIR] --conversation ID [--every 2s] [--for DURATION]", cmdWatch}
	commands["ui"] = command{"[--home DIR] [--addr 127.0.0.1:8790] [--url URL] [--trust-tailscale] [--bootstrap] [--status | --drain [--hold DUR] [--wait-preview] | --shutdown | --check-activity | --serve-dir DIR]", cmdUI}
}

func seenFlags(set *flag.FlagSet) map[string]bool {
	seen := map[string]bool{}
	set.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	return seen
}

func cmdStatus(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id; none lists every conversation")
	detailed := set.Bool("detailed", false, "the detailed view")
	asJSON := set.Bool("json", false, "print JSON")
	taskID := set.String("task-id", "", "old flow: task id")
	unit := set.String("unit", "", "old flow: show one lane of the run")
	if err := parse(set, args); err != nil {
		return err
	}
	seen := seenFlags(set)
	hasConv := seen["conversation"] || seen["request"]
	if seen["task-id"] {
		if hasConv || seen["detailed"] || seen["json"] {
			return usageError(set, "--task-id cannot be combined with --conversation, --detailed, or --json")
		}
		if err := requireArgs(set, "home", "task-id"); err != nil {
			return err
		}
		homeDir, err := e.openHome(*home)
		if err != nil {
			return err
		}
		return runTaskStatus(e, homeDir, *taskID, *unit)
	}
	if seen["unit"] {
		return usageError(set, "--unit requires --task-id")
	}
	if seen["detailed"] && *req == "" {
		return usageError(set, "--detailed requires --request")
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	return writeRequestStatus(e, h, *req, *detailed, *asJSON)
}

func cmdReport(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	asJSON := set.Bool("json", false, "old flow: print the report as JSON")
	detailed := set.Bool("detailed", false, "the detailed view")
	lane := set.String("lane", "", "one lane's summary")
	if err := parse(set, args); err != nil {
		return err
	}
	seen := seenFlags(set)
	hasConv := seen["conversation"] || seen["request"]
	if hasConv || seen["detailed"] || seen["lane"] {
		if seen["json"] {
			return usageError(set, "--json cannot be combined with --conversation, --detailed, or --lane")
		}
		if seen["detailed"] && seen["lane"] {
			return usageError(set, "--detailed cannot be combined with --lane")
		}
		if !hasConv || *req == "" {
			return usageError(set, "--request is required")
		}
		h, err := e.openHome(*home)
		if err != nil {
			return err
		}
		return runRequestReport(e, h, *req, *lane, *detailed)
	}
	if err := requireArgs(set, "home"); err != nil {
		return err
	}
	homeDir, err := e.openHome(*home)
	if err != nil {
		return err
	}
	return runLimitsReport(e, homeDir, *asJSON)
}

func cmdUI(e env, set *flag.FlagSet, args []string) error {
	path := ""
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "t12-ui"); fileExists(p) {
			path = p
		}
	}
	if path == "" {
		p, err := exec.LookPath("t12-ui")
		if err != nil {
			return errors.New("t12-ui is neither next to t12 nor on PATH: build it with `go build -o bin/ ./cmd/...`")
		}
		path = p
	}
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, e.stdout, e.stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() > 0 {
			return exitCodeError{code: ee.ExitCode()}
		}
		return err
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func cmdDecisions(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	detailed := set.Bool("detailed", false, "every decision, not only the ones made for you")
	asJSON := set.Bool("json", false, "print JSON")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	return writeRequestDecisions(e, h, *req, *detailed, *asJSON)
}

func cmdChange(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "the conversation the decision belongs to")
	id := set.String("decision", "", "the decision to change")
	to := set.String("to", "", "what it should be instead, in your words")
	by := set.String("by", "", "who asks for the change (t12 ui passes the signed-in email)")
	newID := set.String("id", "", "the new conversation's id when the conversation is confirmed; empty is a fresh one")
	if err := parse(set, args, "conversation", "decision", "to"); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	ds, err := h.Decisions(*req)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(ds, func(d record.Decision) bool { return d.ID == *id })
	if i < 0 {
		return fmt.Errorf("conversation %s has no decision %s; see `t12 decisions`", *req, *id)
	}
	d := ds[i]
	text := fmt.Sprintf("Please change this: %s You chose: %s. I want instead: %s", strings.TrimSpace(d.Question), strings.TrimSpace(d.Choice), strings.TrimSpace(*to))
	ask := flag.NewFlagSet("ask", flag.ContinueOnError)
	ask.SetOutput(io.Discard)
	events, err := h.Events(*req)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvConfirmed }) {
		return cmdAsk(e, ask, []string{"--home", h.Dir, "--request", *req, "--by", *by, "--answer", text})
	}
	b, err := boundProject(h, *req)
	if err != nil {
		return err
	}
	return cmdAsk(e, ask, []string{"--home", h.Dir, "--project-dir", b.repo, "--by", *by, "--id", *newID, text})
}

func cmdWatch(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	every := set.Duration("every", 2*time.Second, "how often to look")
	limit := set.Duration("for", 0, "stop after this long; 0 watches until the conversation is done or stops")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	now, err := rollup.Now(h, *req)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Now: %s\n", now)
	events, err := h.Events(*req)
	if err != nil {
		return err
	}
	last := len(events)
	start := time.Now()
	for *limit == 0 || time.Since(start) < *limit {
		lines, seq, err := rollup.Lines(h, *req, last)
		if err != nil {
			return err
		}
		last = seq
		for _, l := range lines {
			fmt.Fprintf(e.stdout, "%s %s\n", time.Now().Format("15:04"), l)
		}
		st, err := h.Status(*req)
		if err != nil {
			return err
		}
		if strings.HasPrefix(st.State, "done") || st.State == "blocked" || st.State == "released" {
			fmt.Fprintf(e.stdout, "Stopped watching: %s.\n", st.State)
			return nil
		}
		if *every <= 0 {
			return errors.New("--every must be positive")
		}
		time.Sleep(*every)
	}
	return nil
}
