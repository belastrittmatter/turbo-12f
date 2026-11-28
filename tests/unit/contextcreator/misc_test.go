package contextcreator_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

func folderOf(t *testing.T, files []any) *change.Folder {
	t.Helper()
	f := change.New()
	for _, item := range files {
		file := item.(map[string]any)
		f.Set(file["path"].(string), file["content"].(string))
	}
	return f
}

func TestTaskFilesHoldOneTaskPerCapabilityInProposalOrder(t *testing.T) {
	t.Parallel()
	folder := folderOf(t, ccfake.Folder(false, false))
	tasks, notes, err := contextcreator.Tasks("cc-20261120T103001-untick", "chatbridge", true, folder)
	if err != nil || len(notes) != 0 {
		t.Fatalf("%v %v", err, notes)
	}
	if len(tasks) != 2 || tasks[0].ID != "cc-20261120T103001-untick-chat-picker" || tasks[1].ID != "cc-20261120T103001-untick-outbox" {
		t.Fatalf("tasks %+v", tasks)
	}
	b, _ := json.Marshal(tasks[0])
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	wantKeys := "acceptance_criteria,base,id,product,source,title"
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	if strings.Join(sorted(keys), ",") != wantKeys {
		t.Errorf("task keys %v, want %s: a task file holds no touches, no static, nothing the profile controls", sorted(keys), wantKeys)
	}
	if got["base"] != "changes/cc-20261120T103001-untick" || got["product"] != "chatbridge" ||
		got["title"] != "chat-picker: unticking a chat stops its messages" {
		t.Errorf("task %v", got)
	}
	if src := got["source"].(map[string]any); src["adapter"] != "context" || src["ref"] != "cc-20261120T103001-untick" {
		t.Errorf("source %v", src)
	}
	criteria := got["acceptance_criteria"].([]any)
	if len(criteria) != 2 ||
		criteria[0] != `Given the chat "Sales" is ticked, when the user unticks the chat "Sales" while 3 of its messages wait to be sent, then those 3 messages are never sent, and messages from "Sales" that were already sent stay where they are` ||
		criteria[1] != `Given the requirement "Unticking a chat stops new messages", when the user ticks the chat "Sales" again, then new messages from "Sales" are sent again` {
		t.Errorf("criteria %q", criteria)
	}
	if tasks[1].AcceptanceCriteria[0] != `Given the requirement "Dropped messages are counted", when the user unticks a chat with 3 messages waiting, then the outbox shows "3 dropped"` {
		t.Errorf("outbox criteria %q", tasks[1].AcceptanceCriteria)
	}
	// The queue runs a pass in file-name order, which is not the proposal's: each task waits for the one before it.
	if len(tasks[0].DependsOn) != 0 || len(tasks[1].DependsOn) != 1 || tasks[1].DependsOn[0] != tasks[0].ID {
		t.Errorf("depends_on of the tasks: %v, %v", tasks[0].DependsOn, tasks[1].DependsOn)
	}
}

func sorted(s []string) []string {
	out := append([]string{}, s...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func TestTaskFilesForOddChanges(t *testing.T) {
	t.Parallel()
	spec := func(name string) string {
		return "## ADDED Requirements\n\n### Requirement: " + name + "\nThe app SHALL x.\n**Scope fence:** y\n\n#### Scenario: s\n- **WHEN** a\n- **THEN** b\n"
	}
	f := change.New()
	f.Set("proposal.md", "## Why\nx\n\n## What Changes\n- x\n\n## Capabilities\n- listed-only: nothing here\n- sinks/margince: nested\n\n## Impact\ny\n")
	f.Set("specs/sinks/margince/spec.md", spec("M"))
	f.Set("specs/unlisted/spec.md", spec("U"))
	f.Set("specs/empty/spec.md", "## ADDED Requirements\n\n### Requirement: E\nThe app SHALL x.\n")
	tasks, notes, err := contextcreator.Tasks("cc-1", "app", false, f)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tk := range tasks {
		ids = append(ids, tk.ID)
		if tk.Product != "" {
			t.Errorf("task %s names a product although the profile has none", tk.ID)
		}
	}
	if strings.Join(ids, ",") != "cc-1-sinks-margince,cc-1-unlisted" {
		t.Errorf("ids %v", ids)
	}
	text := strings.Join(notes, "\n")
	for _, want := range []string{"capability listed-only is in proposal.md but has no spec delta", "capability unlisted has a spec delta but is not listed",
		"capability empty has a spec delta but is not listed", "capability empty has no scenario to test"} {
		if !strings.Contains(text, want) {
			t.Errorf("notes lack %q:\n%s", want, text)
		}
	}

	skip := change.New()
	skip.Set("proposal.md", "## What Changes\n- Upgrade the library.\n\nskip_specs: true\n")
	tasks, _, err = contextcreator.Tasks("cc-2", "app", true, skip)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "cc-2-change" || tasks[0].AcceptanceCriteria[0] != `Given the change "cc-2", when it is built, then Upgrade the library` {
		t.Errorf("skip_specs: %+v %v", tasks, err)
	}
	if _, _, err := contextcreator.Tasks("cc-3", "app", true, change.New()); err == nil || !strings.Contains(err.Error(), "nothing to build") {
		t.Errorf("an empty change: %v", err)
	}

	many := change.New()
	var b strings.Builder
	b.WriteString("## ADDED Requirements\n\n### Requirement: Many\nThe app SHALL x.\n**Scope fence:** y\n")
	for i := range 11 {
		b.WriteString("\n#### Scenario: s" + string(rune('a'+i)) + "\n- **WHEN** a\n- **THEN** b\n")
	}
	many.Set("proposal.md", "## Capabilities\n- many\n")
	many.Set("specs/many/spec.md", b.String())
	tasks, notes, err = contextcreator.Tasks("cc-4", "app", true, many)
	if err != nil || len(tasks[0].AcceptanceCriteria) != 11 || len(notes) != 1 || !strings.Contains(notes[0], "11 acceptance criteria") {
		t.Errorf("many criteria: %v %v", notes, err)
	}
}

func TestConfirmWritesTheTaskFilesToTheQueueAndAnInterruptedConfirmResumes(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	queue := filepath.Join(t.TempDir(), "q")
	write(t, queue, id+"-outbox.json", "{}")

	err := g.engine().Confirm(id, queue, "", false)
	if err == nil || !strings.Contains(err.Error(), "already has a different "+filepath.Join(queue, id+"-outbox.json")) {
		t.Fatalf("confirm into a queue with another file: %v", err)
	}
	st := g.state(id)
	if st.Status != contextcreator.StatusReady || st.Confirmation == nil || st.Confirmation.Done || st.Confirmation.Commit == "" {
		t.Fatalf("state after the interrupted confirm: %+v %+v", st, st.Confirmation)
	}
	commit := st.Confirmation.Commit
	if tip := g.Repo.git("rev-parse", "changes/"+id); tip != commit {
		t.Errorf("branch at %s, state says %s", tip, commit)
	}

	if err := os.Remove(filepath.Join(queue, id+"-outbox.json")); err != nil {
		t.Fatal(err)
	}
	g.Out.Reset()
	if err := g.engine().Confirm(id, queue, "", false); err != nil {
		t.Fatalf("the second confirm: %v", err)
	}
	st = g.state(id)
	if st.Status != contextcreator.StatusConfirmed || st.Confirmation.Commit != commit || !st.Confirmation.Done {
		t.Errorf("state: %+v %+v", st, st.Confirmation)
	}
	if n := strings.Count(g.Repo.git("log", "--format=%s", "main..changes/"+id), "\n") + 1; n != 1 {
		t.Errorf("%d commits on the change branch: the resume made another", n)
	}
	out := g.Out.String()
	// The archive hint names the repo as git resolves it (/var is /private/var on macOS).
	repo, err := filepath.EvalSymlinks(g.Repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Confirmed " + id, "Branch changes/" + id + " (" + commit[:12] + ", from main) holds:", "  chatbridge/changes/" + id + "/proposal.md",
		"  chatbridge/specs/project.md", filepath.Join(queue, id+"-chat-picker.json") + " (2 acceptance criteria)", filepath.Join(queue, id+"-outbox.json") + " (1 acceptance criteria)",
		"Next: t12-queue --home " + g.Repo.Home + " --queue " + queue, "t12-cc archive --home " + g.Repo.Home + " --id " + id + " --repo " + repo} {
		if !strings.Contains(out, want) {
			t.Errorf("confirm output lacks %q:\n%s", want, out)
		}
	}
}

func TestConfirmForksFromTheBaseAndTheDefaultQueueIsUnderTheHome(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	g.Repo.git("branch", "staging")
	g.Repo.git("checkout", "-q", "staging")
	write(t, g.Repo.Dir, "chatbridge/staging-only.md", "x\n")
	g.Repo.git("add", ".")
	g.Repo.git("commit", "-qm", "staging work")
	g.Repo.git("checkout", "-q", "main")
	id := g.start()
	g.toReady(id)
	if err := g.engine().Confirm(id, "", "staging", false); err != nil {
		t.Fatal(err)
	}
	if g.Repo.git("merge-base", "--is-ancestor", "staging", "changes/"+id) != "" || !strings.Contains(g.Repo.git("ls-tree", "-r", "--name-only", "changes/"+id), "chatbridge/staging-only.md") {
		t.Error("the change branch does not fork from --base")
	}
	var task contextcreator.TaskFile
	if err := json.Unmarshal([]byte(read(t, g.Repo.Home, "queue/"+id+"-outbox.json")), &task); err != nil || task.Base != "changes/"+id {
		t.Errorf("default queue: %v %+v", err, task)
	}
	if err := g.engine().Confirm("cc-nope", "", "", false); err == nil {
		t.Error("confirm of a missing conversation")
	}
}

func TestAProjectFrameMeansItIsNotAFirstRunAndAProfileWithNoProductsHasTheRepoAsRoot(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{files: map[string]string{
		".t12/project.json": `{"version": 3, "tiers": {"unit": {"command": ["true"], "globs": ["tests/**"]}}}`,
		"specs/project.md":  "## Goal\nx\n",
		"specs/a/spec.md":   "# a\n\n## Requirements\n\n### Requirement: Old\nThe app SHALL x.\n",
	}})
	id, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "app", Request: "x"})
	if err != nil {
		t.Fatal(err)
	}
	st := g.state(id)
	if st.FirstRun || st.Root != "" || st.Named {
		t.Errorf("state %+v", st)
	}
	if p := g.S.of("-turn")[0].Prompt; !strings.Contains(p, "- living-specs/a/spec.md (") || !strings.Contains(p, "<first_run>false</first_run>") {
		t.Errorf("prompt:\n%s", p)
	}
}

func TestTheProductRootIsTheFirstSegmentOfItsPathsOrTheStartIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		profile, product, want string
	}{
		"unknown product": {profileJSON, "nope", `product "nope" is not declared in .t12/project.json; the products are: chatbridge, factory`},
		"glob root":       {`{"version":3,"products":{"p":{"paths":["**/*.ts"]}}}`, "p", "does not start with a folder"},
		"two roots":       {`{"version":3,"products":{"p":{"paths":["a/**","b/**"]}}}`, "p", "more than one top-level folder (a and b)"},
	} {
		g := newRig(t, rigOptions{files: map[string]string{".t12/project.json": c.profile}})
		_, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: c.product, Request: "x"})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	g := newRig(t, rigOptions{files: map[string]string{".t12/project.json": `{"version":3,"products":{"web":{"paths":["apps/web/**"]}}}`}})
	id, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "web", Request: "x"})
	if err != nil || g.state(id).Root != "apps" {
		t.Errorf("root of apps/web/**: %v %q", err, g.state(id).Root)
	}
	if _, err := g.engine().Start(contextcreator.StartArgs{Repo: filepath.Join(g.Repo.Dir, "nowhere"), Product: "web", Request: "x"}); err == nil ||
		!strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("not a repo: %v", err)
	}
}

func TestTheOpenerIsTheRepoEmailElseTheUserName(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	g.Env.Environ = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "USER=alice"}
	git(t, g.Repo.Dir, "config", "--unset", "user.email")
	id := g.start()
	if got := g.state(id).Opener; got != "alice" {
		t.Errorf("opener %q, want the $USER", got)
	}
	if err := g.engine().Confirm(id, "", "", false); err == nil {
		t.Error("confirm of a conversation that is not ready")
	}
}

func TestStatusListsConversationsAndShowsOneInFull(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	g.Out.Reset()
	if err := g.engine().Status(""); err != nil {
		t.Fatal(err)
	}
	if got := g.Out.String(); !strings.HasPrefix(got, id+"  ready  turn 5 of 30  chatbridge  opener@example.com  $0.1125") {
		t.Errorf("status list: %q", got)
	}
	g.Out.Reset()
	if err := g.engine().Status(id); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"status:    ready", "gates:     1 pass, 2 pass, 3 pass, 4 pass; 2 requirements, 0 warnings", "usage:     9 sessions, $0.1125",
		"turn       turn 5", "spec-writer", "builder", "comparison", "tokens:    input 90, output 45, cache read 27, cache write 18"} {
		if !strings.Contains(g.Out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, g.Out)
		}
	}
	g.Out.Reset()
	if err := g.engine().Show(id); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"== transcript ==", "[turn 0] PERSON: Reps want to untick chats", "[turn 1] CONTEXT CREATOR (capture):", "[turn 5] CONTEXT CREATOR (confirm), handover: Handing this over to be built.",
		"[turn 4] PERSON: yes, hand it over", "== state ==", "== draft change folder ==", "gates 1 to 3 on the draft: 1 pass, 2 pass, 3 pass", "=== proposal.md ===", "=== specs/outbox/spec.md ==="} {
		if !strings.Contains(g.Out.String(), want) {
			t.Errorf("show lacks %q:\n%s", want, g.Out)
		}
	}
	if err := g.engine().Show("cc-nope"); err == nil || !strings.Contains(err.Error(), "no conversation cc-nope") {
		t.Errorf("show of a missing conversation: %v", err)
	}
	if err := g.engine().Show("../x"); err == nil || !strings.Contains(err.Error(), "invalid conversation id") {
		t.Errorf("show of a bad id: %v", err)
	}
}

type cli struct {
	t      *testing.T
	g      *rig
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func (c *cli) run(stdin string, args ...string) int {
	c.t.Helper()
	c.stdout.Reset()
	c.stderr.Reset()
	env := c.g.Env
	env.Stdin, env.Stdout, env.Stderr = strings.NewReader(stdin), &c.stdout, &c.stderr
	return contextcreator.Main(args, env)
}

func TestTheCommandLineRefusesWhatItCannotRun(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	c := &cli{t: t, g: g}
	home := g.Repo.Home
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"no command":               {nil, 2, "usage: t12-cc"},
		"unknown command":          {[]string{"frobnicate"}, 2, `unknown command "frobnicate"`},
		"no home":                  {[]string{"status"}, 2, "the following arguments are required: --home"},
		"start without repo":       {[]string{"start", "--home", home, "--product", "p", "--request", "x"}, 2, "--repo"},
		"start without request":    {[]string{"start", "--home", home, "--repo", g.Repo.Dir, "--product", "chatbridge"}, 2, "the request is missing"},
		"both request kinds":       {[]string{"start", "--home", home, "--repo", g.Repo.Dir, "--product", "chatbridge", "--request", "x", "--request-file", "y"}, 2, "not both"},
		"one builder":              {[]string{"start", "--home", home, "--repo", g.Repo.Dir, "--product", "chatbridge", "--request", "x", "--builders", "1"}, 1, "--builders must be at least 2"},
		"bad max cost":             {[]string{"status", "--home", home, "--max-cost", "free"}, 2, "--max-cost: must be a number greater than 0"},
		"zero max cost":            {[]string{"status", "--home", home, "--max-cost", "0"}, 2, "--max-cost: must be a number greater than 0"},
		"bad omp cmd":              {[]string{"status", "--home", home, "--omp-cmd", "'open"}, 2, "--omp-cmd: not a command line"},
		"reply without id":         {[]string{"reply", "--home", home}, 2, "--id"},
		"archive without repo":     {[]string{"archive", "--home", home, "--id", "x"}, 2, "--repo"},
		"stray word":               {[]string{"status", "--home", home, "extra"}, 2, "unrecognized arguments: extra"},
		"unknown flag":             {[]string{"status", "--home", home, "--nope"}, 2, "flag provided but not defined: -nope"},
		"chat without anything":    {[]string{"chat", "--home", home}, 2, "chat needs --id, or --repo and --product"},
		"reply to no conversation": {[]string{"reply", "--home", home, "--id", "cc-x", "--text", "hi"}, 1, "no conversation cc-x"},
	} {
		if code := c.run("", tc.args...); code != tc.code || !strings.Contains(c.stderr.String(), tc.want) {
			t.Errorf("%s: exit %d, want %d; stderr %q, want %q", name, code, tc.code, c.stderr.String(), tc.want)
		}
	}
	if code := c.run("", "help"); code != 0 || !strings.Contains(c.stdout.String(), "usage: t12-cc") {
		t.Errorf("help: %d %q", code, c.stdout.String())
	}
}

func TestACommandLineRunsAConversationFromRequestFileToConfirm(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	c := &cli{t: t, g: g}
	root := filepath.Dir(g.Repo.Dir)
	write(t, root, "request.txt", "Reps want to untick chats\n")
	write(t, root, "brief.md", "# Brief\n")
	if code := c.run("", "start", "--home", g.Repo.Home, "--repo", g.Repo.Dir, "--product", "chatbridge", "--request-file", filepath.Join(root, "request.txt"),
		"--file", filepath.Join(root, "brief.md"), "--max-turns", "9", "--builders", "3", "--max-cost", "1.5", "--omp-cmd", "bunx omp", "--omp-model", "m"); code != 0 {
		t.Fatalf("start: %d %s", code, c.stderr.String())
	}
	out := c.stdout.String()
	if !strings.Contains(out, "Thanks, I read your request") || !strings.Contains(out, "answer with: t12-cc reply --home "+g.Repo.Home+" --id cc-20261120T103001-") {
		t.Errorf("start output:\n%s", out)
	}
	entries, _ := os.ReadDir(filepath.Join(g.Repo.Home, "context"))
	id := entries[0].Name()
	if st := g.state(id); st.MaxTurns != 9 || len(st.Inputs) != 1 {
		t.Errorf("state %+v", st)
	}
	if spec := g.S.specs[0]; spec.MaxCost == nil || *spec.MaxCost != 1.5 || !strings.HasPrefix(strings.Join(spec.Argv, " "), "bunx omp --mode rpc") ||
		!strings.Contains(strings.Join(spec.Argv, " "), "--model m") || strings.Contains(strings.Join(spec.Argv, " "), "--thinking") {
		t.Errorf("session: %+v", spec)
	}
	for _, answer := range []string{"go on", "right", "yes drop them"} {
		if code := c.run(answer+"\n", "reply", "--home", g.Repo.Home, "--id", id); code != 0 {
			t.Fatalf("reply: %d %s", code, c.stderr.String())
		}
	}
	if code := c.run("", "reply", "--home", g.Repo.Home, "--id", id, "--text", "yes, hand it over", "--builders", "3"); code != 0 {
		t.Fatalf("reply: %d %s", code, c.stderr.String())
	}
	if n := len(g.S.of("-builder")); n != 3 {
		t.Errorf("%d builders, want the --builders of the reply", n)
	}
	if !strings.Contains(c.stdout.String(), "Ready: the change folder passes the four gates (3 builders agree on all 2 requirements)") {
		t.Errorf("reply output:\n%s", c.stdout.String())
	}
	// A conversation that is ready and gets an answer goes back to drafting: the answer is no acceptance, so the
	// model confirms again, and the person's "yes" hands it over once more.
	if code := c.run("", "reply", "--home", g.Repo.Home, "--id", id, "--text", "more"); code != 0 {
		t.Fatalf("reply to a ready conversation: %d %s", code, c.stderr.String())
	}
	if st := g.state(id); st.Status != contextcreator.StatusDrafting || st.Turns != 6 || st.Pending == nil || st.Pending.Move != "confirm" {
		t.Fatalf("state after the answer to a ready conversation: %+v", st)
	}
	if code := c.run("", "reply", "--home", g.Repo.Home, "--id", id, "--text", "yes, hand it over"); code != 0 {
		t.Fatalf("second hand-over: %d %s", code, c.stderr.String())
	}
	if st := g.state(id); st.Status != contextcreator.StatusReady || st.Turns != 7 || st.Gates.Gate4 != "agree" {
		t.Errorf("state after the second hand-over: %+v", st)
	}
	if code := c.run("", "status", "--home", g.Repo.Home); code != 0 || !strings.Contains(c.stdout.String(), id+"  ready  turn 7 of 9") {
		t.Errorf("status: %d %s", code, c.stdout.String())
	}
	if code := c.run("", "confirm", "--home", g.Repo.Home, "--id", id, "--queue", filepath.Join(root, "queue")); code != 0 || !strings.Contains(c.stdout.String(), "Confirmed "+id) {
		t.Errorf("confirm: %d %s %s", code, c.stdout.String(), c.stderr.String())
	}
	if code := c.run("", "confirm", "--home", g.Repo.Home, "--id", id); code != 1 || !strings.Contains(c.stderr.String(), "is confirmed: only a ready conversation can be confirmed") {
		t.Errorf("a second confirm: %d %s", code, c.stderr.String())
	}
}

func TestChatReadsAnswersUntilADotAndALeftOverConversationResumes(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	c := &cli{t: t, g: g}
	args := []string{"chat", "--home", g.Repo.Home, "--repo", g.Repo.Dir, "--product", "chatbridge", "--request", "Reps want to untick chats"}
	// Two answers (the first over two lines), then the end of the input in the middle of a third.
	if code := c.run("first line\nsecond line\n.\nright\n.\nhalf an ans", args...); code != 0 {
		t.Fatalf("chat: %d %s", code, c.stderr.String())
	}
	out := c.stdout.String()
	for _, want := range []string{"Thanks, I read your request", "So unticking a chat stops its new messages.", "When a chat is unticked, should messages",
		"Your answer (end with a line containing only a dot", "The conversation is saved. Continue with: t12-cc chat --home " + g.Repo.Home + " --id cc-"} {
		if !strings.Contains(out, want) {
			t.Errorf("chat output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "answer with: t12-cc reply") {
		t.Errorf("chat prints the reply hint:\n%s", out)
	}
	entries, _ := os.ReadDir(filepath.Join(g.Repo.Home, "context"))
	id := entries[0].Name()
	g.Out.Reset()
	st := g.state(id)
	if st.Turns != 4 || st.PausedFor != contextcreator.PausedPerson {
		t.Fatalf("state after the chat: %+v", st)
	}
	// "half an ans" was the end of the input: it is sent as the answer, and the chat stops.
	turns, _ := contextcreator.Store{Home: g.Repo.Home}.Transcript(id)
	answers := map[int]string{}
	for _, tn := range turns {
		if tn.Speaker == contextcreator.SpeakerPerson {
			answers[tn.N] = tn.Message
		}
	}
	if answers[1] != "first line\nsecond line" || answers[2] != "right" || answers[3] != "half an ans" {
		t.Errorf("answers by turn: %v", answers)
	}
	// Resume: the last Context creator message is shown again, and the answers carry on to the hand-over.
	if code := c.run("yes\n.\nyes\n.\n", "chat", "--home", g.Repo.Home, "--id", id); code != 0 {
		t.Fatalf("resume: %d %s", code, c.stderr.String())
	}
	out = c.stdout.String()
	if !strings.Contains(out, "Summary: the chat picker and the outbox change.") || !strings.Contains(out, "The conversation is ready.") {
		t.Errorf("resume output:\n%s", out)
	}
	if g.state(id).Status != contextcreator.StatusReady {
		t.Errorf("state: %+v", g.state(id))
	}
}
