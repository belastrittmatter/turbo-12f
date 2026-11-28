package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

// modelsRun is one drive with a base model, a reviewer model and a reviewer thinking level; the
// tests of the model flags that all read the same run share it.
var modelsRun runnerfix.Shared

func theModelsRun(t *testing.T) *runnerfix.Fixture {
	t.Helper()
	return sharedRun(t, &modelsRun, runnerfix.Options{}, runnerfix.Drive{Args: []string{
		"--omp-model", "base/m", "--role-model", "reviewer-bugs=big/opus", "--role-thinking", "reviewer-bugs=xhigh"}})
}

func TestTheReviewerGetsItsOwnModelAndTheOthersGetOmpModel(t *testing.T) {
	t.Parallel()
	f := theModelsRun(t)
	if phase := f.Run("demo-1")["phase"]; phase != "local-verified" {
		t.Fatalf("phase = %v\n%s", phase, f.Last.Out())
	}
	sessions, roles := f.Sessions(), f.Roles()
	if len(sessions) != len(roles) {
		t.Fatalf("%d sessions for %d calls", len(sessions), len(roles))
	}
	for _, s := range sessions {
		want := "base/m"
		if s.Role == "reviewer-bugs" {
			want = "big/opus"
		}
		if got, _ := s.Flag("--model"); got != want {
			t.Errorf("%s: --model = %q, want %q", s.Role, got, want)
		}
	}
}

func TestRoleThinkingReachesOnlyThatRole(t *testing.T) {
	t.Parallel()
	f := theModelsRun(t)
	sessions, roles := f.Sessions(), f.Roles()
	for _, s := range sessions {
		role := s.Role
		got, has := s.Flag("--thinking")
		if role == "reviewer-bugs" {
			if got != "xhigh" {
				t.Errorf("reviewer: --thinking = %q, want xhigh", got)
			}
		} else if has {
			t.Errorf("%s: --thinking = %q, want none", role, got)
		}
	}
	if !slices.Contains(roles, "reviewer-bugs") {
		t.Fatalf("no reviewer ran: %v", roles)
	}
}

func TestEveryTranscriptStartsWithAMetaLineRecordingModelAndThinking(t *testing.T) {
	t.Parallel()
	f := theModelsRun(t)
	metas := f.Metas("demo-1")
	if len(metas) != len(f.Sessions()) {
		t.Fatalf("%d transcripts for %d sessions", len(metas), len(f.Sessions()))
	}
	// the two reviewers' transcripts come in either order: one meta line is the reviewer-bugs one
	bugs := 0
	for _, meta := range metas {
		skills, _ := meta["skills"].([]any)
		model, thinking := any("base/m"), any(nil)
		if meta["model"] == "big/opus" {
			model, thinking = "big/opus", "xhigh"
			bugs++
		}
		if meta["dir"] != "meta" || meta["model"] != model || meta["thinking"] != thinking || len(skills) != 0 || len(meta) != 4 {
			t.Errorf("meta line = %v, want model %v thinking %v and no skills", meta, model, thinking)
		}
	}
	if bugs != 1 {
		t.Errorf("%d meta lines carry the reviewer-bugs model, want 1", bugs)
	}
}

func TestTheMetaLineIsNullWhenTheProfileDecides(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	metas := f.Metas("demo-1")
	if len(metas) != len(tddRoles) {
		t.Fatalf("%d transcripts, want %d", len(metas), len(tddRoles))
	}
	for _, meta := range metas {
		skills, _ := meta["skills"].([]any)
		if meta["dir"] != "meta" || meta["model"] != nil || meta["thinking"] != nil || len(skills) != 0 || len(meta) != 4 {
			t.Errorf("meta line = %v, want null model and thinking", meta)
		}
	}
}

func TestARoleModelWithoutOmpModelLeavesTheOtherRolesOnTheProfileDefault(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Args: []string{"--role-model", "reviewer-bugs=big/opus", "--role-model", "red=r/m"}})
	sessions, roles := f.Sessions(), f.Roles()
	if len(sessions) != len(roles) || len(roles) == 0 {
		t.Fatalf("%d sessions for %d calls", len(sessions), len(roles))
	}
	for _, s := range sessions {
		role := s.Role
		got, has := s.Flag("--model")
		switch role {
		case "reviewer-bugs":
			if got != "big/opus" {
				t.Errorf("reviewer: --model = %q", got)
			}
		case "red":
			if got != "r/m" {
				t.Errorf("red: --model = %q", got)
			}
		default:
			if has {
				t.Errorf("%s: --model = %q, want none", role, got)
			}
		}
	}
}

// The runner refuses a bad flag with exit 2 before it takes the lock, makes anything or starts a
// session: no omp ran and the model was never called. The messages themselves are the unit tier's
// (unit/drive).
func TestMalformedOrDuplicateFlagsExit2NamingTheFlagAndStartNothing(t *testing.T) {
	t.Parallel()
	f := fixture(t, runnerfix.Options{})
	for _, c := range []struct {
		args    []string
		message string
	}{
		{[]string{"--role-model", "reviewer"}, "--role-model 'reviewer': expected ROLE=VALUE"},
		{[]string{"--role-model", "=big/opus"}, "expected ROLE=VALUE"},
		{[]string{"--role-model", "reviewer="}, "expected ROLE=VALUE"},
		{[]string{"--role-model", "reviewer=a", "--role-model", "reviewer=b"}, "role 'reviewer' given more than once"},
		{[]string{"--role-thinking", "reviewer=genius"}, "'genius' is not one of off, minimal"},
		{[]string{"--role-thinking", "reviewer"}, "--role-thinking 'reviewer': expected ROLE=VALUE"},
		{[]string{"--role-thinking", "reviewer=low", "--role-thinking", "reviewer=high"}, "--role-thinking: role 'reviewer' given more than once"},
	} {
		res := f.Drive(runnerfix.Drive{Args: c.args, Exit: 2})
		if !strings.Contains(res.Stderr, c.message) {
			t.Errorf("%v: stderr %q does not say %q", c.args, res.Stderr, c.message)
		}
	}
	if sessions := f.Sessions(); len(sessions) != 0 {
		t.Errorf("%d omp sessions started", len(sessions))
	}
	if calls := f.Calls(); len(calls) != 0 {
		t.Errorf("the model was called %d times", len(calls))
	}
	if _, err := os.Stat(filepath.Join(f.Home, "runner.lock")); err == nil {
		t.Errorf("the runner took the state home's lock before it read its command line")
	}
	if _, err := os.Stat(f.Home + "/runs/demo-1.json"); err == nil {
		t.Errorf("the runner admitted a task")
	}
}
