package drive_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// forge plays git, the forge adapter and `t12 deliver`: the last records what the adapter reported.
type forge struct {
	r *rig
	// fail names the step that fails ("push", "adapter", "deliver"); outcome is what the adapter reports.
	fail, outcome string
	// errOn makes that program unable to start.
	errOn  string
	notes  []string
	noteMu sync.Mutex
}

func newForge(t *testing.T, adapter string) (*rig, *forge) {
	t.Helper()
	r := newRig(t)
	f := &forge{r: r, outcome: "confirmed"}
	r.writeRun("demo-1", obj{"phase": "local-verified", "delivery_adapter": adapter,
		"candidate": obj{"commit": "c0ffee"}})
	r.d.NotifyCmd = []string{"notify", "-m"}
	r.env[map[string]string{"github": "GITHUB_TOKEN", "gitlab": "GITLAB_TOKEN", "bitbucket": "BITBUCKET_TOKEN"}[adapter]] = "tok"
	r.cmd.handle = f.handle
	return r, f
}

func (f *forge) handle(argv []string, dir string) (drive.Result, error) {
	name := filepath.Base(argv[0])
	step := map[string]string{"git": "push", "t12-adapter": "adapter", "t12": "deliver", "notify": "notify"}[name]
	if step == f.errOn {
		return drive.Result{}, errors.New(name + ": executable file not found")
	}
	if step == "notify" {
		f.noteMu.Lock()
		f.notes = append(f.notes, argv[len(argv)-1])
		f.noteMu.Unlock()
		return drive.Result{Stdout: "noted\n"}, nil
	}
	if step == f.fail {
		return drive.Result{Stderr: " " + step + " broke \n", Code: 1}, nil
	}
	if step == "deliver" {
		run := f.r.readRun("demo-1")
		entries, _ := run["deliveries"].([]any)
		run["deliveries"] = append(entries, map[string]any{"adapter": argv[len(argv)-3], "outcome": f.outcome,
			"ref": "https://forge.invalid/demo-1/1", "detail": "why not"})
		f.r.writeRun("demo-1", run)
	}
	return drive.Result{}, nil
}

func calls(r *rig) []string {
	r.cmd.mu.Lock()
	defer r.cmd.mu.Unlock()
	var out []string
	for _, c := range r.cmd.calls {
		if filepath.Base(c.Argv[0]) != "notify" {
			out = append(out, strings.Join(c.Argv, " "))
		}
	}
	return out
}

func TestALocalVerifiedRunIsPushedThenDeliveredThenRecordedAndLinkedOnce(t *testing.T) {
	t.Parallel()
	for adapter, verb := range map[string]string{"github": "create-pr", "gitlab": "create-mr", "bitbucket": "create-pr"} {
		r, _ := newForge(t, adapter)
		if err := r.d.Deliver("demo-1"); err != nil {
			t.Fatal(err)
		}
		report := filepath.Join(r.home, "deliveries", "demo-1.json")
		want := []string{
			"git push origin task/demo-1",
			bin + "/t12-adapter " + adapter + " " + verb + " --home " + r.home + " --task-id demo-1 --out " + report,
			bin + "/t12 deliver --home " + r.home + " --task-id demo-1 --adapter " + adapter + " --report " + report,
		}
		if got := calls(r); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: calls\n%s\nwant\n%s", adapter, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		for _, c := range r.cmd.calls {
			if c.Dir != r.worktree {
				t.Errorf("%s: %v ran in %q, want the run's worktree", adapter, c.Argv, c.Dir)
			}
		}
		if got := r.out.String(); got != "demo-1: delivered via "+adapter+": https://forge.invalid/demo-1/1\n" {
			t.Errorf("%s: output %q", adapter, got)
		}
		if err := r.d.Deliver("demo-1"); err != nil {
			t.Fatal(err)
		}
		if got := len(calls(r)); got != 3 {
			t.Errorf("%s: a confirmed delivery was repeated (%d calls)", adapter, got)
		}
	}
}

func TestAFailedStepStopsThatRunPrintsTheRetryAndGoesOn(t *testing.T) {
	t.Parallel()
	steps := []struct {
		fail      string
		fragments []string
		ran       int
	}{
		{"push", []string{"push", "task/demo-1"}, 1},
		{"adapter", []string{"gitlab", "create-mr"}, 2},
		{"deliver", []string{"deliver", "--task-id demo-1"}, 3},
	}
	for _, s := range steps {
		r, f := newForge(t, "gitlab")
		f.fail = s.fail
		if err := r.d.Deliver("demo-1"); err != nil {
			t.Fatalf("%s: a failed step is reported, not returned: %v", s.fail, err)
		}
		if got := len(calls(r)); got != s.ran {
			t.Errorf("%s: %d commands ran, want %d (the first failure stops the run)", s.fail, got, s.ran)
		}
		out := r.out.String()
		var retry string
		for _, line := range strings.Split(out, "\n") {
			ok := strings.Contains(line, "demo-1")
			for _, frag := range s.fragments {
				ok = ok && strings.Contains(line, frag)
			}
			if ok {
				retry = line
			}
		}
		if retry == "" {
			t.Errorf("%s: no line names demo-1 and %v:\n%s", s.fail, s.fragments, out)
		}
		if !strings.Contains(out, "demo-1: delivery stopped at ") || !strings.Contains(out, s.fail+" broke\n") {
			t.Errorf("%s: the failure is not reported:\n%s", s.fail, out)
		}
		if !strings.Contains(out, "demo-1: retry with: cd "+r.worktree+" && ") {
			t.Errorf("%s: no retry command:\n%s", s.fail, out)
		}
	}
}

func TestTheRetryLineQuotesAWorktreeWithASpaceAndNamesTheStepThatFailed(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.fail = "adapter"
	r.writeRun("demo-1", obj{"phase": "local-verified", "delivery_adapter": "gitlab", "worktree": "/tmp/a b"})
	if err := r.d.Deliver("demo-1"); err != nil {
		t.Fatal(err)
	}
	if out := r.out.String(); !strings.Contains(out, "demo-1: delivery stopped at gitlab: adapter broke\n") ||
		!strings.Contains(out, "retry with: cd '/tmp/a b' && "+bin+"/t12-adapter gitlab create-mr --home ") {
		t.Errorf("output %q", out)
	}
}

func TestAStepThatCannotStartIsReportedLikeAFailedOne(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.errOn = "push"
	if err := r.d.Deliver("demo-1"); err != nil {
		t.Fatal(err)
	}
	if out := r.out.String(); !strings.Contains(out, "delivery stopped at push: git: executable file not found\n") {
		t.Errorf("output %q", out)
	}
}

func TestAnUncertainDeliveryIsNotifiedAndNeverRepeated(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.outcome = "uncertain"
	if err := r.d.Deliver("demo-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.notes) != 1 {
		t.Fatalf("notes = %q", f.notes)
	}
	want := "demo-1: delivery via gitlab is uncertain (why not); read it back and record it with " +
		"`t12 deliver --resolves`. The runner will not repeat it"
	if f.notes[0] != want {
		t.Errorf("note = %q\nwant   %q", f.notes[0], want)
	}
	f.outcome = "confirmed"
	if err := r.d.Deliver("demo-1"); err != nil {
		t.Fatal(err)
	}
	if got := len(calls(r)); got != 3 {
		t.Errorf("%d commands ran, want 3: the uncertain delivery must not be repeated", got)
	}
	if len(f.notes) != 2 || !strings.Contains(f.notes[1], "--resolves") {
		t.Errorf("notes = %q: a later pass tells the person again", f.notes)
	}
	if got := r.out.String(); strings.Count(got, "uncertain") != 2 || !strings.Contains(got, "noted\n") {
		t.Errorf("output %q: the note is printed and the notify command's own output is kept", got)
	}
}

func TestWithoutTheForgeTokenTheRunnerDoesNotDeliverAndNamesIt(t *testing.T) {
	t.Parallel()
	for adapter, token := range map[string]string{"github": "GITHUB_TOKEN", "gitlab": "GITLAB_TOKEN", "bitbucket": "BITBUCKET_TOKEN"} {
		r, _ := newForge(t, adapter)
		delete(r.env, token)
		r.env["SOME_OTHER_TOKEN"] = "x"
		if err := r.d.Deliver("demo-1"); err != nil {
			t.Fatal(err)
		}
		if got := r.out.String(); got != "demo-1: not delivered: set "+token+" in the runner's environment\n" {
			t.Errorf("%s: output %q", adapter, got)
		}
		if len(calls(r)) != 0 {
			t.Errorf("%s: ran %v without a token", adapter, calls(r))
		}
		if _, err := os.Stat(filepath.Join(r.home, "deliveries")); err == nil {
			t.Errorf("%s: made the deliveries folder before the token check", adapter)
		}
	}
}

func TestOnlyALocalVerifiedRunWithADeliveryAdapterIsDelivered(t *testing.T) {
	t.Parallel()
	for name, extra := range map[string]obj{
		"no adapter":    {"phase": "local-verified", "delivery_adapter": nil},
		"not verified":  {"phase": "qc", "delivery_adapter": "gitlab"},
		"asana adapter": {"phase": "local-verified", "delivery_adapter": "asana"},
	} {
		r, _ := newForge(t, "gitlab")
		r.writeRun("demo-1", extra)
		err := r.d.Deliver("demo-1")
		if (name == "asana adapter") != (err != nil) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(calls(r)) != 0 || r.out.String() != "" {
			t.Errorf("%s: ran %v, printed %q", name, calls(r), r.out.String())
		}
	}
}

func TestAnAdapterThatDoesNotConfirmGetsTheRetryOfItsFirstTwoSteps(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.outcome = "rejected"
	if err := r.d.Deliver("demo-1"); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(r.home, "deliveries", "demo-1.json")
	want := "demo-1: gitlab did not confirm the delivery (rejected: why not); retry with: git push origin task/demo-1 && " +
		bin + "/t12-adapter gitlab create-mr --home " + r.home + " --task-id demo-1 --out " + report + "\n"
	if got := r.out.String(); got != want {
		t.Errorf("output %q\nwant   %q", got, want)
	}
	if len(f.notes) != 0 {
		t.Errorf("notes = %q", f.notes)
	}
}

func TestANotifyCommandThatCannotRunIsAWarningAndTheMessageIsStillPrinted(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.errOn = "notify"
	r.d.Notify("hello")
	if r.out.String() != "hello\n" || r.err.String() != "warning: notify failed: notify: executable file not found\n" {
		t.Errorf("out %q err %q", r.out.String(), r.err.String())
	}
	r.d.NotifyCmd = nil
	r.d.Notify("again")
	if r.out.String() != "hello\nagain\n" || len(f.notes) != 0 {
		t.Errorf("out %q notes %q", r.out.String(), f.notes)
	}
}

func TestTheNotifyCommandGetsTheMessageAsItsLastArgumentWithAMinuteToRun(t *testing.T) {
	t.Parallel()
	r, _ := newForge(t, "gitlab")
	var timeout time.Duration
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) { return drive.Result{}, nil }
	r.d.Cmd = timeoutRecorder{r.cmd, &timeout}
	r.d.Notify("waiting demo-1: human: merge")
	if got := r.cmd.of("notify"); !reflect.DeepEqual(got, [][]string{{"-m", "waiting demo-1: human: merge"}}) || timeout != time.Minute {
		t.Errorf("notify calls %v, timeout %v", got, timeout)
	}
}

type timeoutRecorder struct {
	drive.Commander
	timeout *time.Duration
}

func (t timeoutRecorder) Run(argv []string, dir string, timeout time.Duration) (drive.Result, error) {
	*t.timeout = timeout
	return t.Commander.Run(argv, dir, timeout)
}

// The profile half of Python's ProfileCase: the profile accepts change-request adapters and
// nothing else, and a task cannot name one.
func TestTheProfileAcceptsChangeRequestAdaptersAndNothingElse(t *testing.T) {
	t.Parallel()
	parse := func(delivery string) (profile.Profile, error) {
		return profile.Parse([]byte(fmt.Sprintf(`{"version": %d, "delivery": %s}`, profile.Version, delivery)))
	}
	for _, adapter := range []string{"github", "gitlab", "bitbucket"} {
		p, err := parse(`{"adapter": "` + adapter + `"}`)
		if err != nil || p.Delivery == nil || p.Delivery.Adapter != adapter {
			t.Errorf("%s: %+v, %v", adapter, p.Delivery, err)
		}
	}
	for _, bad := range []string{`"github"`, `["github"]`, `null`, `{"adapter": "asana"}`, `{"adapter": "nope"}`,
		`{"adapter": "github", "token": "x"}`} {
		if _, err := parse(bad); err == nil || !strings.Contains(err.Error(), "delivery") {
			t.Errorf("delivery %s: err = %v, want a refusal naming delivery", bad, err)
		}
	}
	base, err := parse(`{"adapter": "github"}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := profile.Apply(base, obj{"delivery": obj{"adapter": "gitlab"}}); err == nil {
		t.Error("a task file changed the delivery adapter")
	}
	none, err := profile.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := profile.Apply(none, obj{"delivery": obj{"adapter": "gitlab"}}); err == nil {
		t.Error("a task file brought a delivery adapter to a profile without one")
	}
}

func TestStepRetriesIsNotAProfileKey(t *testing.T) {
	t.Parallel()
	_, err := profile.Parse([]byte(fmt.Sprintf(`{"version": %d, "step_retries": 2}`, profile.Version)))
	if err == nil || !strings.Contains(err.Error(), "step_retries") {
		t.Errorf("Parse = %v, want a refusal naming step_retries", err)
	}
}
