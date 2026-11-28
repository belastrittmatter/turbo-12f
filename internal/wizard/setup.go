package wizard

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// answers are the five things setup asks for, in the order it asks.
var answers = []struct{ flag, prompt string }{
	{"product-repo", "Product repo URL"},
	{"work-dir", "Work folder"},
	{"commit-name", "Commit name"},
	{"commit-email", "Commit email"},
	{"rules-branch", "Rules on the product's main branch or a local-only branch (main/local)"},
}

// profilePath and profileVersion are where the profile lives on the trunk branch and the
// version the core reads (internal/profile; the wizard does not import it, to stay small).
const (
	profilePath    = ".t12/project.json"
	profileVersion = 3
)

// DefaultTestGlobs is what the starter profile calls a test file: the globs a unit tier needs.
var DefaultTestGlobs = []string{"tests/**"}

// starter is the profile `setup --rules-branch local` commits on the trunk branch.
type starter struct {
	Version int             `json:"version"`
	Name    string          `json:"name"`
	Static  []any           `json:"static"`
	Intake  profileIntake   `json:"intake"`
	Tiers   map[string]tier `json:"tiers,omitempty"`
}

// tier is the unit tier of a profile: a command and the globs of its test files.
type tier struct {
	Command []string `json:"command"`
	Globs   []string `json:"globs"`
}

type profileIntake struct {
	Adapter string `json:"adapter"`
	Repo    string `json:"repo"`
	Label   string `json:"label"`
}

// stepFailed is a setup step that did not work; the message names the retry.
func stepFailed(step string, argv []string, detail, retry string) error {
	return fail("setup failed at step '%s': %s\n%s\nretry: %s", step, join(argv), detail, retry)
}

// setup is idempotent: a rerun with the same answers changes nothing, and a rerun after a
// failed step skips what is done (a clone that exists, a trunk branch that exists, a
// profile already committed).
func (w *wizard) setup(rest, args []string) error {
	var got [5]optString
	var testCommand optString
	factoryRepo := DefaultFactory
	yes := false
	if _, err := w.parse("setup", rest, 0, 0, func(set *flag.FlagSet) {
		for i, a := range answers {
			set.Var(&got[i], a.flag, a.prompt)
		}
		set.Var(&testCommand, "test-command", "the product's test command, for the starter profile (local rules branch only)")
		set.StringVar(&factoryRepo, "factory-repo", DefaultFactory, "the factory repository to clone")
		set.BoolVar(&yes, "yes", false, "overwrite a workspace that differs without asking")
	}); err != nil {
		return err
	}
	retry := "t12-wizard " + join(args)

	for i, a := range answers {
		if got[i].set {
			continue
		}
		v, ok := w.input(a.prompt + ": ")
		if !ok {
			return fail("missing --%s; give it as a flag or run in a terminal", a.flag)
		}
		got[i].value = v
	}
	ws := Workspace{ProductRepo: got[0].value, WorkDir: got[1].value, CommitName: got[2].value,
		CommitEmail: got[3].value, RulesBranch: got[4].value, TestCommand: testCommand.value}
	if ws.RulesBranch != "main" && ws.RulesBranch != "local" {
		return fail("--rules-branch must be main or local")
	}
	var testArgv []string
	if ws.RulesBranch == "local" && ws.TestCommand != "" {
		var err error
		if testArgv, err = split(ws.TestCommand); err != nil {
			return fail("--test-command: %v", err)
		}
		if len(testArgv) == 0 {
			return fail("--test-command is empty")
		}
	}
	work := ws.WorkDir
	if !filepath.IsAbs(work) {
		work = filepath.Join(w.Dir, work)
	}
	ws.WorkDir = filepath.Clean(work)
	wsPath := filepath.Join(ws.WorkDir, WorkspaceFile)

	if same, err := w.sameWorkspace(wsPath, ws); err != nil {
		return err
	} else if same {
		w.printf("workspace already set up; nothing to change")
		return nil
	} else if _, statErr := os.Stat(wsPath); statErr == nil && !yes && !w.confirm(wsPath+" differs from these answers. Overwrite?") {
		w.printf("left the workspace unchanged")
		return nil
	}

	if ok, err := w.loggedIn(); err != nil {
		return err
	} else if !ok {
		return fail("no forge login found; run `gh auth login` and retry:\n%s", retry)
	}

	factory, product := filepath.Join(ws.WorkDir, "factory"), filepath.Join(ws.WorkDir, "product")
	if err := os.MkdirAll(ws.WorkDir, 0o777); err != nil {
		return fail("setup failed at step 'create work folder': %v\nretry: %s", err, retry)
	}
	step := func(name, dir string, argv ...string) error {
		r, err := w.Exec.Run(Cmd{Argv: argv, Dir: dir})
		if err != nil {
			return fail("%s: %v\nretry: %s", name, err, retry)
		}
		if r.Code != 0 {
			return stepFailed(name, argv, strings.TrimSpace(r.Out()), retry)
		}
		return nil
	}
	for _, c := range []struct{ name, url, dest string }{
		{"clone factory", factoryRepo, factory}, {"clone product", ws.ProductRepo, product}} {
		if info, err := os.Stat(c.dest); err != nil || !info.IsDir() {
			if err := step(c.name, w.Dir, "git", "clone", c.url, c.dest); err != nil {
				return err
			}
		}
	}
	for _, dest := range []string{factory, product} {
		if err := step("set commit identity", dest, "git", "config", "user.name", ws.CommitName); err != nil {
			return err
		}
		if err := step("set commit identity", dest, "git", "config", "user.email", ws.CommitEmail); err != nil {
			return err
		}
	}
	if ws.RulesBranch == "local" {
		if err := w.commitStarter(ws, product, testArgv, step); err != nil {
			return err
		}
	}
	trunk := "main"
	if ws.RulesBranch == "local" {
		trunk = Trunk
	}
	if err := step("t12 init", w.Dir, w.tool("t12"), "init", "--repo", product,
		"--home", filepath.Join(ws.WorkDir, "state"), "--trunk", trunk); err != nil {
		return err
	}
	if err := step("create intake label", w.Dir, "gh", "label", "create", Label, "--repo", slug(ws.ProductRepo), "--force"); err != nil {
		return err
	}
	if err := writeJSON(wsPath, ws); err != nil {
		return fail("could not write %s: %v", wsPath, err)
	}
	w.printf("workspace ready: %s", wsPath)
	if ws.RulesBranch == "local" && ws.TestCommand == "" {
		w.printf("note: the starter profile has no unit tier, and every run needs one: add tiers.unit "+
			"(a command and test globs) to .t12/project.json on %s in %s (or rerun setup with --test-command)", Trunk, product)
	}
	return nil
}

// sameWorkspace says whether the workspace file already holds exactly these answers.
// A file that is not a JSON object is an error, never silently replaced.
func (w *wizard) sameWorkspace(path string, ws Workspace) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, nil
	}
	var existing map[string]any
	if err := json.Unmarshal(data, &existing); err != nil || existing == nil {
		return false, fail("%s is not a JSON object; fix or remove it, then retry", path)
	}
	var values map[string]any
	data, _ = json.Marshal(ws)
	json.Unmarshal(data, &values)
	return reflect.DeepEqual(existing, values), nil
}

// commitStarter puts the starter profile on the trunk branch of the product clone.
func (w *wizard) commitStarter(ws Workspace, product string, testArgv []string, step func(name, dir string, argv ...string) error) error {
	exists, err := w.exec(product, nil, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+Trunk)
	if err != nil {
		return err
	}
	checkout := []string{"git", "checkout"}
	if exists.Code != 0 {
		checkout = append(checkout, "-b")
	}
	if err := step("create trunk branch", product, append(checkout, Trunk)...); err != nil {
		return err
	}
	p := starter{Version: profileVersion, Name: filepath.Base(product), Static: []any{},
		Intake: profileIntake{"github-issues", slug(ws.ProductRepo), Label}}
	if testArgv != nil {
		p.Tiers = map[string]tier{"unit": {Command: testArgv, Globs: DefaultTestGlobs}}
	}
	file := filepath.Join(product, filepath.FromSlash(profilePath))
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return fail("setup failed at step 'commit starter profile': %v", err)
	}
	if err := writeJSON(file, p); err != nil {
		return fail("setup failed at step 'commit starter profile': %v", err)
	}
	if err := step("commit starter profile", product, "git", "add", profilePath); err != nil {
		return err
	}
	staged, err := w.exec(product, nil, "git", "diff", "--cached", "--quiet")
	if err != nil {
		return err
	}
	if staged.Code != 0 {
		return step("commit starter profile", product, "git", "commit", "-m", "chore: starter t12 profile")
	}
	return nil
}
