package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func init() {
	commands["config"] = command{"check|explain --repo DIR | set --repo DIR [--home DIR] --key K --value V --by NAME --why TEXT | " +
		"list|approve|reject [--home DIR] [--proposal NAME --by NAME --why TEXT]", cmdConfig}
}

func cmdConfig(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	repo := set.String("repo", "", "check, explain, set: the product repository")
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	key := set.String("key", "", "set: the preference, for example capacity.agent_slots")
	value := set.String("value", "", "set: the new value; a list as JSON or comma-separated")
	by := set.String("by", "", "who makes or decides the change")
	why := set.String("why", "", "why, for the decision record")
	name := set.String("proposal", "", "approve, reject: the waiting change, as `t12 config list` shows it")
	checked := set.Bool("operator-checked", false, "approve, reject: --by is an Operator of t12 ui, checked by the app")
	required := []string{"repo"}
	if verb == "list" || verb == "approve" || verb == "reject" {
		required = nil
	}
	if err := parse(set, args[1:], required...); err != nil {
		return err
	}
	switch verb {
	case "check", "explain":
		dir, err := filepath.Abs(*repo)
		if err != nil {
			return err
		}
		if verb == "explain" {
			text, err := product.Explain(dir)
			if err != nil {
				return err
			}
			fmt.Fprint(e.stdout, text)
			return nil
		}
		problems := product.Check(dir)
		for _, p := range problems {
			fmt.Fprintln(e.stdout, p)
		}
		if len(problems) > 0 {
			return errFailed
		}
		fmt.Fprintln(e.stdout, "product profile and preferences are sound")
		return nil
	case "set", "list", "approve", "reject":
	default:
		set.Usage()
		return errUsage
	}
	if verb == "set" && (*key == "" || *by == "" || *why == "") {
		return errors.New("--key, --by and --why are required")
	}
	if (verb == "approve" || verb == "reject") && *why == "" {
		return errors.New("--why is required")
	}
	h, unlock, err := openHomeMode(*home, verb != "list")
	if err != nil {
		return err
	}
	defer unlock()
	dir := filepath.Join(h.Dir, "proposals")
	if verb == "list" {
		changes, err := product.ConfigChanges(dir)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(changes))
		for n := range changes {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			c := changes[n]
			fmt.Fprintf(e.stdout, "%s\t%s\t%s = %s (by %s: %s)\n", n, c.Status, c.Key, c.Value, c.By, c.Why)
		}
		return nil
	}
	operator, err := user.Current()
	if err != nil {
		return err
	}
	if verb == "set" {
		safety, err := checkPreference(*repo, *key, *value)
		if err != nil {
			return err
		}
		if safety && *by != operator.Username {
			abs, err := filepath.Abs(*repo)
			if err != nil {
				return err
			}
			c := product.ConfigChange{Repo: abs, Key: *key, Value: *value, By: *by, Why: *why, Status: "proposed", Written: time.Now().UTC()}
			n := fmt.Sprintf("config-%s-%d.json", strings.ReplaceAll(*key, ".", "-"), c.Written.Unix())
			if err := product.SaveConfigChange(dir, n, c); err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "%s is in the safety group: the change waits for an Operator (%s): t12 config approve --proposal %s\n", *key, operator.Username, n)
			return nil
		}
		commit, err := applyPreference(h, *repo, *key, *value, *by, *why, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "%s set to %s on staging at %.12s\n", *key, *value, commit)
		return nil
	}
	changes, err := product.ConfigChanges(dir)
	if err != nil {
		return err
	}
	c, ok := changes[*name]
	switch {
	case !ok:
		return fmt.Errorf("no waiting change %q; see `t12 config list`", *name)
	case c.Status != "proposed":
		return fmt.Errorf("change %s is already %s", *name, c.Status)
	case *by != operator.Username && !*checked:
		return fmt.Errorf("only an Operator decides a safety-group change: %s runs this factory, not %s", operator.Username, *by)
	}
	c.Approver = *by
	if verb == "reject" {
		c.Status = "rejected"
		if err := writeConfigDecision(h, c, "reject", *by, *why); err != nil {
			return err
		}
		return product.SaveConfigChange(dir, *name, c)
	}
	if c.Repo == "" {
		return fmt.Errorf("change %s names no product repository (it predates that); reject it and set the value again", *name)
	}
	commit, err := applyPreference(h, c.Repo, c.Key, c.Value, c.By, c.Why, *by+": "+*why)
	if err != nil {
		return err
	}
	c.Status, c.Commit = "approved", commit
	if err := product.SaveConfigChange(dir, *name, c); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%s set to %s on staging at %.12s\n", c.Key, c.Value, commit)
	return nil
}

func checkPreference(repo, key, value string) (bool, error) {
	p, _, err := product.LoadRepo(repo)
	if err != nil {
		return false, err
	}
	staging := cmp.Or(p.Branches.Staging, product.StagingBranchOf(repo))
	productJSON, err := gitio.Exec.FileAt(repo, "refs/heads/"+staging, product.ProductPath)
	if err != nil {
		return false, err
	}
	prefsJSON, err := gitio.Exec.FileAt(repo, "refs/heads/"+staging, product.PreferencesPath)
	if err != nil {
		return false, err
	}
	_, safety, err := product.SetPreference(productJSON, prefsJSON, key, value)
	return safety, err
}

func applyPreference(h record.Home, repo, key, value, by, why, approval string) (string, error) {
	msg := fmt.Sprintf("chore(t12): set %s to %s\n\nBy %s: %s", key, value, by, why)
	if approval != "" {
		msg += "\nApproved by " + approval
	}
	commit, err := commitOnStaging(repo, func(dir string) error {
		productJSON, err := os.ReadFile(filepath.Join(dir, product.ProductPath))
		if err != nil {
			return err
		}
		prefsJSON, err := os.ReadFile(filepath.Join(dir, product.PreferencesPath))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		out, _, err := product.SetPreference(productJSON, prefsJSON, key, value)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, product.PreferencesPath), out, 0o644)
	}, msg, product.PreferencesPath)
	if err != nil {
		return "", err
	}
	choice := "set"
	if approval != "" {
		choice = "approve"
	}
	return commit, writeConfigDecision(h, product.ConfigChange{Key: key, Value: value, By: by, Why: why, Commit: commit}, choice, by, why)
}

func writeConfigDecision(h record.Home, c product.ConfigChange, choice, by, why string) error {
	dir := filepath.Join(h.Dir, "decisions")
	if err := store.MkdirPrivate(dir); err != nil {
		return err
	}
	now := time.Now().UTC()
	d := record.Decision{ID: fmt.Sprintf("config-%d-%s", now.UnixNano(), strings.ReplaceAll(c.Key, ".", "-")), Kind: "config",
		Question: fmt.Sprintf("Set %s to %s?", c.Key, c.Value), Options: []string{"set", "keep the current value"},
		Choice: choice, Reason: why, By: "person:" + by, Changeable: true, Time: now}
	if c.Commit != "" {
		d.Reason += " (commit " + c.Commit + ")"
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(filepath.Join(dir, d.ID+".json"), append(data, '\n'), 0o600)
}
