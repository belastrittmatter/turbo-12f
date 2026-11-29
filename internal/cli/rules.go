package cli

import (
	"errors"
	"flag"
	"fmt"
	"os/user"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func init() {
	commands["rules"] = command{"list|approve|reject|judge [--home DIR] [--proposal NAME --by NAME --project-dir DIR --why TEXT] [--rule ID --verdict confirm|dismiss]", cmdRules}
}

func cmdRules(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	name := set.String("proposal", "", "the proposal's file name, as `t12 rules list` shows it")
	by := set.String("by", "", "the Operator deciding")
	projectDir := set.String("project-dir", "", "the project repository")
	why := set.String("why", "", "the reason, for the decision record")
	ruleID := set.String("rule", "", "deslop rule id to judge")
	verdict := set.String("verdict", "", "judgment verdict: confirm or dismiss")
	if err := parse(set, args[1:]); err != nil {
		return err
	}
	if verb == "judge" {
		if *ruleID == "" || (*verdict != "confirm" && *verdict != "dismiss") {
			return errors.New("--rule and --verdict (confirm or dismiss) are required")
		}
		h, unlock, err := e.openActiveHome(*home)
		if err != nil {
			return err
		}
		defer unlock()
		if err := deslop.Judge(h, *ruleID, *verdict == "confirm"); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "judged %s: %s\n", *ruleID, *verdict)
		return nil
	}
	if verb == "list" {
		h, err := e.openHome(*home)
		if err != nil {
			return err
		}
		proposals, err := strategist.Proposals(h)
		if err != nil {
			return err
		}
		gProps, gErrs, gErr := deslop.GuardrailProposals(h)
		if gErr != nil {
			return gErr
		}
		names := make([]string, 0, len(proposals)+len(gProps))
		for n := range proposals {
			names = append(names, n)
		}
		for n := range gProps {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			if p, ok := proposals[n]; ok {
				fmt.Fprintf(e.stdout, "%s\t%s\t%s\n  %s\n", n, p.Status, p.Rule, p.Propose)
				continue
			}
			gp := gProps[n]
			fmt.Fprintf(e.stdout, "%s\t%s\t%s\n  %s\n", n, gp.Status, gp.Rule, gp.Propose)
		}
		for _, ge := range gErrs {
			fmt.Fprintf(e.stderr, "warning: %s\n", ge)
		}
		return nil
	}
	if verb != "approve" && verb != "reject" {
		set.Usage()
		return errUsage
	}
	if *by == "" || *why == "" {
		return errors.New("--by and --why are required")
	}
	isGuardrail := strings.HasPrefix(*name, deslop.GuardrailPrefix)
	if verb == "approve" && !isGuardrail && *projectDir == "" {
		return errors.New("--project-dir is required to approve")
	}
	operator, err := user.Current()
	if err != nil {
		return err
	}
	if *by != operator.Username {
		return fmt.Errorf("only an Operator decides a rule proposal: %s runs this factory, not %s", operator.Username, *by)
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	if isGuardrail {
		gp, err := deslop.DecideGuardrail(h, *name, verb == "approve", *by, *why)
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "guardrail %s (%s): %s by %s\n", gp.Name, gp.Rule, gp.Status, *by)
		return nil
	}
	proposals, err := strategist.Proposals(h)
	if err != nil {
		return err
	}
	p, ok := proposals[*name]
	switch {
	case !ok:
		return fmt.Errorf("no rule proposal %q; see `t12 rules list`", *name)
	case p.Status != "proposed":
		return fmt.Errorf("proposal %s is already %s", *name, p.Status)
	}
	req, _, _ := strings.Cut(firstOr(p.Evidence, ""), "/")
	if verb == "reject" {
		p.Status = "rejected"
		if err := decideRule(h, req, p, "reject", *by, *why); err != nil {
			return err
		}
		return strategist.SaveProposal(h, *name, p)
	}
	commit, err := commitRule(*projectDir, p.Rule, *by, *why)
	if err != nil {
		return err
	}
	p.Status, p.ApprovedBy, p.Commit = "approved", *by, commit
	if err := decideRule(h, req, p, "approve", *by, *why); err != nil {
		return err
	}
	if err := strategist.SaveProposal(h, *name, p); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "rule %s added to %s on staging at %.12s\n", p.Rule, project.PreferencesPath, commit)
	return nil
}

func firstOr(xs []string, fallback string) string {
	if len(xs) == 0 {
		return fallback
	}
	return xs[0]
}

func decideRule(h record.Home, req string, p strategist.RuleProposal, choice, by, why string) error {
	if req == "" {
		return errors.New("the proposal names no request")
	}
	_, err := h.WriteDecision(record.Decision{Request: req, Kind: "strategist-rule", Question: "Add the Strategist rule " + p.Rule + "?",
		Options: []string{"approve", "reject"}, Choice: choice, Reason: why, By: "person:" + by})
	return err
}

func commitRule(repo, rule, by, why string) (string, error) {
	return commitOnStaging(repo, func(dir string) error {
		prod, prefs, err := project.Load(dir)
		if err != nil {
			return err
		}
		if slices.Contains(prefs.Strategist.Rules, rule) {
			return fmt.Errorf("the project already has the rule %s", rule)
		}
		prefs.Strategist.Rules = append(prefs.Strategist.Rules, rule)
		if _, err := (strategist.Rules{}).WithProject(prefs.Strategist.Rules); err != nil {
			return err
		}
		return project.Write(dir, prod, prefs)
	}, fmt.Sprintf("chore(t12): add the Strategist rule %s\n\nApproved by %s: %s", rule, by, why), project.PreferencesPath)
}
