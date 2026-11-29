package wizard_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/wizard"
	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

func indexOf(t *testing.T, calls []wizardfake.Call, pred func(wizardfake.Call) bool) int {
	t.Helper()
	for i, c := range calls {
		if pred(c) {
			return i
		}
	}
	t.Fatalf("step not found in %v", calls)
	return -1
}

func TestSetupWithAllFlagsAndNoTerminalClonesConfiguresCommitsAndRecordsTheWorkspace(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.env["GH_TOKEN"] = "sekret-token-123"
	r := w.setup()
	if r.code != 0 {
		t.Fatal(r.all())
	}
	calls := w.log()

	var clones []string
	for _, c := range callsOf(calls, "git", "clone") {
		clones = append(clones, c.Args[1]+" -> "+c.Args[2])
	}
	want := []string{factoryURL + " -> " + filepath.Join(w.wd, "factory"), projectURL + " -> " + filepath.Join(w.wd, "project")}
	if !reflect.DeepEqual(clones, want) {
		t.Fatalf("clones = %v, want %v", clones, want)
	}

	identity := map[string][]string{}
	for _, c := range callsOf(calls, "git", "config") {
		identity[c.Cwd] = append(identity[c.Cwd], strings.Join(c.Args, " "))
	}
	for _, dir := range []string{filepath.Join(w.wd, "factory"), filepath.Join(w.wd, "project")} {
		if !reflect.DeepEqual(identity[dir], []string{"config user.name Ada Dev", "config user.email ada@example.com"}) {
			t.Fatalf("identity in %s = %v (it must be set in the clone, never --global)", dir, identity[dir])
		}
	}
	if len(identity) != 2 {
		t.Fatalf("git config ran in %v, want the two clones only", identity)
	}

	is := func(tool string, prefix ...string) func(wizardfake.Call) bool {
		return func(c wizardfake.Call) bool {
			return c.Tool == tool && len(callsOf([]wizardfake.Call{c}, tool, prefix...)) == 1
		}
	}
	trunk := indexOf(t, calls, is("git", "checkout", "-b", wizard.Trunk))
	add := indexOf(t, calls, is("git", "add"))
	commit := indexOf(t, calls, is("git", "commit"))
	init := indexOf(t, calls, is("t12", "init"))
	label := indexOf(t, calls, is("gh", "label", "create"))
	if !(trunk < add && add < commit && commit < init && init < label) {
		t.Fatalf("steps out of order: trunk %d, add %d, commit %d, init %d, label %d", trunk, add, commit, init, label)
	}
	if calls[init].Exe != w.tool("t12") {
		t.Fatalf("t12 init ran %q, want the t12 beside the wizard", calls[init].Exe)
	}
	wantInit := []string{"init", "--repo", filepath.Join(w.wd, "project"), "--home", filepath.Join(w.wd, "state"), "--trunk", "t12-trunk"}
	if !reflect.DeepEqual(calls[init].Args, wantInit) {
		t.Fatalf("t12 init args = %v, want %v", calls[init].Args, wantInit)
	}
	wantLabel := []string{"label", "create", "factory", "--repo", "acme/shop", "--force"}
	if !reflect.DeepEqual(calls[label].Args, wantLabel) {
		t.Fatalf("label args = %v, want %v", calls[label].Args, wantLabel)
	}

	raw := read(t, filepath.Join(w.wd, wizard.WorkspaceFile))
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	wantWS := map[string]any{"project_repo": projectURL, "work_dir": w.wd, "commit_name": "Ada Dev",
		"commit_email": "ada@example.com", "rules_branch": "local"}
	if !reflect.DeepEqual(got, wantWS) {
		t.Fatalf("workspace = %v, want %v", got, wantWS)
	}
	for _, secret := range []string{"sekret-token-123", "tok-123"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("the workspace file holds a token: %s", raw)
		}
	}
	if !strings.HasPrefix(r.out, "workspace ready: "+filepath.Join(w.wd, wizard.WorkspaceFile)+"\n") {
		t.Fatalf("stdout = %q", r.out)
	}
}

func TestSetupAsksForWhatIsNotGivenAndStopsWhenThereIsNoTerminal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	stdin := strings.Join([]string{projectURL, w.wd, "Ada Dev", "ada@example.com", "main"}, "\n") + "\n"
	r := w.wizardIn(w.cwd, stdin, "setup", "--factory-repo", factoryURL)
	if r.code != 0 {
		t.Fatal(r.all())
	}
	for _, p := range []string{"Project repo URL: ", "Work folder: ", "Commit name: ", "Commit email: ", "Rules on the project's main branch or a local-only branch (main/local): "} {
		if !strings.Contains(r.out, p) {
			t.Fatalf("no prompt %q in %q", p, r.out)
		}
	}
	init := callsOf(w.log(), "t12", "init")
	if len(init) != 1 || flagValue(init[0].Args, "--trunk") != "main" {
		t.Fatalf("main rules: t12 init = %v", init)
	}
	if exists(filepath.Join(w.wd, "project", ".t12")) || len(callsOf(w.log(), "git", "commit")) != 0 {
		t.Fatal("main rules wrote or committed a starter profile")
	}
	if strings.Contains(r.out, "note:") {
		t.Fatalf("main rules print the missing-tier note: %s", r.out)
	}

	w2 := newWorld(t)
	r = w2.wizardIn(w2.cwd, projectURL+"\n"+w2.wd+"\nAda\n", "setup")
	if r.code != 1 || !strings.Contains(r.errOut, "missing --commit-email; give it as a flag or run in a terminal") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if n := len(w2.log()); n != 0 {
		t.Fatalf("%d programs ran before the answers were complete", n)
	}
}

func TestSetupRefusesAnotherRulesBranchBeforeRunningAnything(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	r := w.wizardIn(w.cwd, "", w.setupFlags("Ada", "elsewhere")...)
	if r.code != 1 || !strings.Contains(r.errOut, "--rules-branch must be main or local") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if len(w.log()) != 0 {
		t.Fatal("a program ran")
	}
}

func TestAFailedSetupStepStopsNamesItsRetryAndARerunConverges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, fail, step string
		// ran says what the rerun must have run again, and what it must leave alone.
		clones          int
		commits, trunks int
		labelSkipped    bool
	}{
		{name: "t12 init", fail: "t12 init", step: "t12 init", clones: 0, commits: 0, trunks: 0, labelSkipped: true},
		{name: "label", fail: "label create", step: "create intake label", clones: 0, commits: 0, trunks: 0},
		{name: "second clone", fail: "git clone " + projectURL, step: "clone project", clones: 1, commits: 1, trunks: 1, labelSkipped: true},
		{name: "commit", fail: "git commit", step: "commit starter profile", clones: 0, commits: 1, trunks: 0, labelSkipped: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.env["FAKE_FAIL"] = tc.fail
			r := w.setup()
			if r.code != 1 {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
			for _, want := range []string{"setup failed at step '" + tc.step + "'", "boom from " + tc.fail,
				"retry: t12-wizard setup --project-repo " + projectURL, "--commit-name 'Ada Dev'"} {
				if !strings.Contains(r.errOut, want) {
					t.Fatalf("stderr lacks %q:\n%s", want, r.errOut)
				}
			}
			if exists(filepath.Join(w.wd, wizard.WorkspaceFile)) {
				t.Fatal("a failed setup left a workspace file")
			}
			if tc.labelSkipped && len(callsOf(w.log(), "gh", "label")) != 0 {
				t.Fatal("setup went on after the failing step")
			}
			before := len(w.log())

			delete(w.env, "FAKE_FAIL")
			r = w.setup()
			if r.code != 0 {
				t.Fatalf("rerun: %s", r.all())
			}
			second := w.log()[before:]
			if n := len(callsOf(second, "git", "clone")); n != tc.clones {
				t.Fatalf("rerun cloned %d times, want %d", n, tc.clones)
			}
			if n := len(callsOf(second, "git", "commit")); n != tc.commits {
				t.Fatalf("rerun committed %d times, want %d", n, tc.commits)
			}
			if n := len(callsOf(second, "git", "checkout", "-b")); n != tc.trunks {
				t.Fatalf("rerun created the trunk branch %d times, want %d", n, tc.trunks)
			}
			if !exists(filepath.Join(w.wd, wizard.WorkspaceFile)) {
				t.Fatal("the rerun wrote no workspace file")
			}
		})
	}
}

func TestNoForgeLoginSaysGhAuthLoginAndStoresNoToken(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.env["FAKE_NO_AUTH"] = "1"
	w.env["GH_TOKEN"] = "sekret-token-123"
	r := w.setup()
	if r.code != 1 {
		t.Fatalf("code %d", r.code)
	}
	if !strings.Contains(r.errOut, "no forge login found; run `gh auth login` and retry:\nt12-wizard setup --project-repo") {
		t.Fatalf("stderr = %q", r.errOut)
	}
	if strings.Contains(r.all(), "sekret-token-123") || strings.Contains(strings.ToLower(r.all()), "token:") {
		t.Fatalf("the output shows a token: %s", r.all())
	}
	if exists(filepath.Join(w.wd, wizard.WorkspaceFile)) {
		t.Fatal("a workspace file was written without a login")
	}
	if calls := w.log(); len(calls) != 1 || calls[0].Tool != "gh" {
		t.Fatalf("calls = %v, want only the gh login check", calls)
	}
}

func TestARerunWithTheSameAnswersChangesNothingAndADifferingOneAsks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if r := w.setup(); r.code != 0 {
		t.Fatal(r.all())
	}
	path := filepath.Join(w.wd, wizard.WorkspaceFile)
	raw := read(t, path)
	hourAgo := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	n := len(w.log())

	r := w.setup()
	if r.code != 0 || !strings.Contains(r.out, "workspace already set up; nothing to change") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	info, _ := os.Stat(path)
	if read(t, path) != raw || !info.ModTime().Equal(hourAgo) {
		t.Fatal("the same answers rewrote the workspace file")
	}
	if len(w.log()) != n {
		t.Fatalf("the same answers ran %v", w.log()[n:])
	}

	r = w.wizardIn(w.cwd, "n\n", w.setupFlags("Bob Other", "local")...)
	if r.code != 0 || !strings.Contains(r.out, path+" differs from these answers. Overwrite? [y/N] ") ||
		!strings.Contains(r.out, "left the workspace unchanged") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if read(t, path) != raw || len(w.log()) != n {
		t.Fatal("a refusal to overwrite still changed something")
	}
	if r = w.wizardIn(w.cwd, "", w.setupFlags("Bob Other", "local")...); !strings.Contains(r.out, "left the workspace unchanged") || read(t, path) != raw {
		t.Fatalf("no answer at all must leave the workspace alone: %s", r.all())
	}

	r = w.wizardIn(w.cwd, "y\n", w.setupFlags("Bob Other", "local")...)
	if r.code != 0 {
		t.Fatal(r.all())
	}
	var got wizard.Workspace
	if err := json.Unmarshal([]byte(read(t, path)), &got); err != nil || got.CommitName != "Bob Other" {
		t.Fatalf("workspace after yes = %+v (%v)", got, err)
	}

	r = w.wizardIn(w.cwd, "", append(w.setupFlags("Cy", "local"), "--yes")...)
	if r.code != 0 || strings.Contains(r.out, "Overwrite?") {
		t.Fatalf("--yes must not ask: %s", r.all())
	}
	if err := json.Unmarshal([]byte(read(t, path)), &got); err != nil || got.CommitName != "Cy" {
		t.Fatalf("workspace after --yes = %+v (%v)", got, err)
	}
}

func TestAWorkspaceFileThatIsNotAnObjectIsNeverReplacedSilently(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	path := filepath.Join(w.wd, wizard.WorkspaceFile)
	os.WriteFile(path, []byte("not json"), 0o644)
	r := w.setup()
	if r.code != 1 || !strings.Contains(r.errOut, path+" is not a JSON object") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if read(t, path) != "not json" || len(w.log()) != 0 {
		t.Fatal("setup touched a workspace file it could not read")
	}
}

func TestTheStarterProfileCarriesTheTestCommandOrSaysWhatIsMissing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	r := w.setup()
	if r.code != 0 {
		t.Fatal(r.all())
	}
	project := filepath.Join(w.wd, "project")
	if !strings.Contains(r.out, "note: the starter profile has no unit tier") || !strings.Contains(r.out, "tiers.unit") {
		t.Fatalf("no note about the missing unit tier: %s", r.out)
	}
	starterText := read(t, filepath.Join(project, ".t12", "project.json"))
	p, err := profile.Parse([]byte(starterText))
	if err != nil {
		t.Fatalf("the starter profile is refused by the profile reader: %v", err)
	}
	if !strings.Contains(starterText, `"static": []`) || strings.Contains(starterText, `"gates"`) || !p.Present["static"] || len(p.Static) != 0 {
		t.Fatalf("the starter profile must carry an empty `static` list and no `gates`: %s", starterText)
	}
	if len(p.Tiers) != 0 {
		t.Fatalf("no --test-command, but tiers = %v", p.Tiers)
	}
	if p.Name != "project" || p.Intake == nil || *p.Intake != (profile.Intake{Adapter: "github-issues", Repo: "acme/shop", Label: "factory"}) {
		t.Fatalf("starter profile = name %q, intake %+v", p.Name, p.Intake)
	}
	if commits := callsOf(w.log(), "git", "commit", "-m", "chore: starter t12 profile"); len(commits) != 1 || commits[0].Cwd != project {
		t.Fatalf("starter commit = %v", commits)
	}

	w2 := newWorld(t)
	r = w2.setup("--test-command", "python3 -m unittest -q")
	if r.code != 0 || strings.Contains(r.out, "note:") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	data := read(t, filepath.Join(w2.wd, "project", ".t12", "project.json"))
	if !strings.Contains(data, `"version": 3`) {
		t.Fatalf("the starter profile is not version 2: %s", data)
	}
	p, err = profile.Parse([]byte(data))
	if err != nil {
		t.Fatalf("the starter profile is refused by the profile reader: %v", err)
	}
	unit, ok := p.Tiers["unit"]
	if !ok || len(p.Tiers) != 1 || !reflect.DeepEqual(unit.Command, []string{"python3", "-m", "unittest", "-q"}) ||
		!reflect.DeepEqual(unit.Globs, []string{"tests/**"}) {
		t.Fatalf("tiers = %+v", p.Tiers)
	}
	var ws wizard.Workspace
	json.Unmarshal([]byte(read(t, filepath.Join(w2.wd, wizard.WorkspaceFile))), &ws)
	if ws.TestCommand != "python3 -m unittest -q" {
		t.Fatalf("the workspace does not keep the test command: %+v", ws)
	}
}

func TestTheTestCommandIsSplitLikeAShell(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if r := w.setup("--test-command", `go test -run 'A B' "./a b/..." x\ y`); r.code != 0 {
		t.Fatal(r.all())
	}
	p, err := profile.Parse([]byte(read(t, filepath.Join(w.wd, "project", ".t12", "project.json"))))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Tiers["unit"].Command; !reflect.DeepEqual(got, []string{"go", "test", "-run", "A B", "./a b/...", "x y"}) {
		t.Fatalf("command = %q", got)
	}

	for _, bad := range []string{`go test 'unclosed`, `go test "unclosed`, `go test \`, "   "} {
		w := newWorld(t)
		r := w.setup("--test-command", bad)
		if r.code != 1 || !strings.Contains(r.errOut, "--test-command") || len(w.log()) != 0 {
			t.Fatalf("%q: code %d, %d calls: %s", bad, r.code, len(w.log()), r.all())
		}
	}

	w = newWorld(t)
	if r := w.wizardIn(w.cwd, "", append(w.setupFlags("Ada", "main"), "--test-command", "go test 'unclosed")...); r.code != 0 {
		t.Fatalf("main rules never split the test command: %s", r.all())
	}
}

func TestARelativeWorkFolderIsResolvedAgainstTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	args := w.setupFlags("Ada", "main")
	args[4] = "rel/work"
	if r := w.wizardIn(w.cwd, "", args...); r.code != 0 {
		t.Fatal(r.all())
	}
	var ws wizard.Workspace
	if err := json.Unmarshal([]byte(read(t, filepath.Join(w.cwd, "rel", "work", wizard.WorkspaceFile))), &ws); err != nil {
		t.Fatal(err)
	}
	if ws.WorkDir != filepath.Join(w.cwd, "rel", "work") {
		t.Fatalf("work_dir = %q", ws.WorkDir)
	}
}

func TestEveryOtherCommandWithoutAWorkspaceSaysSetupFirstAndRunsNothing(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"status"}, {"run"}, {"sync"}, {"take", "5"}, {"answer", "5"}, {"deliver", "5"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			r := w.wizardIn(w.cwd, "", args...)
			if r.code != 1 || !strings.Contains(strings.ToLower(r.errOut), "run setup first") {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
			if len(w.log()) != 0 {
				t.Fatalf("a program ran before the workspace was found: %v", w.log())
			}
		})
	}
}

func TestTheWizardRunsOnlyGitGhAndTheFactoryProgramsBesideItself(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if r := w.setup(); r.code != 0 {
		t.Fatal(r.all())
	}
	w.board(map[string]any{"task_id": "gh-7", "phase": "local-verified", "next": "human: merge"})
	w.run("local-verified", nil)
	os.MkdirAll(filepath.Join(w.wd, "state", "queue"), 0o755)
	os.WriteFile(filepath.Join(w.wd, "state", "queue", "gh-5.json"), []byte("{}"), 0o644)
	for _, args := range [][]string{{"take", "5"}, {"status"}, {"run"}, {"deliver", "7"}, {"sync"}, {"answer", "7"}} {
		w.wizard(args...)
	}
	factory := map[string]bool{w.tool("t12"): true, w.tool("t12-runner"): true, w.tool("t12-adapter"): true}
	seen := map[string]bool{}
	for _, c := range w.log() {
		if c.Exe != "git" && c.Exe != "gh" && !factory[c.Exe] {
			t.Fatalf("the wizard ran %q", c.Exe)
		}
		seen[c.Exe] = true
	}
	if len(seen) != 5 {
		t.Fatalf("the flows did not reach every program: %v", seen)
	}
}
