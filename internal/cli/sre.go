package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/roles/sre"
)

func init() {
	commands["sre"] = command{"watch [--home DIR] --conversation ID --url URL [--target NAME] [--for 10m] [--every 30s] | " +
		"triage [--home DIR] --conversation ID [--rollback]", cmdSRE}
}

func cmdSRE(e env, set *flag.FlagSet, args []string) error {
	if len(args) > 0 && args[0] == "watch" {
		return sreWatch(e, set, args[1:])
	}
	if len(args) > 0 && args[0] == "triage" {
		return sreTriage(e, set, args[1:])
	}
	set.Usage()
	return errUsage
}

func sreWatch(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "the conversation the window's report belongs to")
	url := set.String("url", "", "what to probe, e.g. https://bakery-blog-staging.example.workers.dev/healthz")
	target := set.String("target", "", "what the URL is (staging, production); default the URL")
	window := set.Duration("for", 10*time.Minute, "how long the window lasts")
	every := set.Duration("every", 30*time.Second, "how often to probe")
	if err := parse(set, args, "conversation", "url"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := release.BoundOf(h, *req)
	if err != nil {
		return err
	}
	probe, err := sre.AdapterProber()
	if err != nil {
		return err
	}
	if *target == "" {
		*target = *url
	}
	res, err := sre.Watch(sre.WatchSpec{Home: h, Request: *req, Project: b.Project.Name, Target: *target, URL: *url, For: *window, Every: *every, Probe: probe})
	if err != nil {
		return err
	}
	v := res.Verdict
	fmt.Fprintf(e.stdout, "%d probes of %s, %d failed, %d slow, %d new fingerprint(s), %d unwatched span(s)\n", v.Probes, *target, v.Failed, v.Slow, len(v.New), len(v.Unwatched))
	if v.Down != nil {
		fmt.Fprintf(e.stdout, "down from %s: an incident\n", v.Down.Format(time.RFC3339))
	}
	for fp, example := range v.New {
		fmt.Fprintf(e.stdout, "new fingerprint %s: %s\n", fp, example)
	}
	if !res.Pass {
		return errFailed
	}
	return nil
}

func sreTriage(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "the conversation whose SRE window failed")
	rollback := set.Bool("rollback", false, "roll production back to the previous promoted version first (within 24 hours)")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := release.BoundOf(h, *req)
	if err != nil {
		return err
	}
	reports, err := h.Reports(*req)
	if err != nil {
		return err
	}
	var alert *record.RoleReport
	for i := len(reports) - 1; i >= 0; i-- {
		if r := reports[i]; r.Role == sre.Role && r.Step == "watch" && r.Verdict != record.Pass {
			alert = &reports[i]
			break
		}
	}
	if alert == nil {
		return fmt.Errorf("request %s has no failing SRE window to triage", *req)
	}
	if *rollback {
		pr, err := devops.RollBack(h, b.Project.Name, devops.AccountFromEnv(os.Getenv).Deployer(b.Project.Name, b.Repo), time.Now())
		if err != nil {
			fmt.Fprintf(e.stdout, "no rollback: %v\n", err)
		} else {
			fmt.Fprintf(e.stdout, "rolled production back to tree %.12s (code only)\n", pr.Tree)
		}
	}
	last := ""
	if history, err := devops.Promotions(h, b.Project.Name); err == nil && len(history) > 0 {
		l := history[len(history)-1]
		last = fmt.Sprintf("%s of tree %.12s at %s", l.Outcome, l.Tree, time.UnixMilli(int64(l.At*1000)).UTC().Format(time.RFC3339))
	}
	var ro readonlysession.Options
	if _, prefs, err := project.Load(b.Repo); err == nil {
		ro = readonlysession.Options{
			Harness:  prefs.Roles.Default.Harness,
			Model:    prefs.Roles.Default.Model,
			Thinking: prefs.Roles.Default.Thinking,
		}
	}
	t, err := sre.Triage(sre.TriageSpec{Home: h, Request: *req, Report: *alert, Worktree: b.Repo, LastDeploy: last, Options: ro})
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%s: %s\n", t.Class, t.Reason)
	switch t.Class {
	case sre.ProjectDefect:
		ask := flag.NewFlagSet("ask", flag.ContinueOnError)
		ask.SetOutput(io.Discard)
		return cmdAsk(e, ask, []string{"--home", h.Dir, "--project-dir", b.Repo, "--by", "factory:sre", "--id", record.NewRequestID(time.Now()),
			"Incident found by SRE: " + t.Summary})
	case sre.PlatformOutage:
		fmt.Fprintf(e.stdout, "for the Operators, no token spent: %s\n", t.Summary)
	default:
		fmt.Fprintf(e.stdout, "closed as noise: %s\n", t.Summary)
	}
	return nil
}
