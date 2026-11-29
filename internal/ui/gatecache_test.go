package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// customStagingRepo is a project whose configuration names its own staging branch ("rc"), with no branch called
// staging, so nothing but the configuration says which branch the release gate reads.
func customStagingRepo(t *testing.T) (repo string, git func(args ...string) string) {
	t.Helper()
	repo = t.TempDir()
	git = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	p := cat.NewProject("rc-blog")
	p.Branches.Staging = "rc"
	if err := project.Write(repo, p, project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "project")
	git("branch", "rc")
	return repo, git
}

// A gate kept under a stamp is computed again when the project's configured staging branch moves, whatever that branch
// is called.
func TestGateIsComputedAgainWhenTheConfiguredStagingBranchMoves(t *testing.T) {
	h := recordtest.New(t)
	repo, git := customStagingRepo(t)
	const req = "r-20261123-090000-aaaa"
	if _, err := h.Create(req, map[string]any{"title": "Comments", "opened_by": "cli"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{Home: h, NoSummaryStore: true}
	srv.Home = srv.Home.WithEventCache()
	convs, err := srv.state().Conversations(srv.ctx())
	if err != nil {
		t.Fatal(err)
	}
	gi := gateInputs{ledger: srv.ledgerStamp(), convs: convsStamp(convs), list: convs}
	items := []inboxInput{{
		row: requestRow{ID: req, Project: ""}, opener: "cli", boundRepo: repo,
		tasks: []rollup.Task{{Lane: "t1", Title: "Comment form", State: rollup.StateOnTest}},
	}}
	gateTree := func() string {
		t.Helper()
		gates := map[string]gateEntry{}
		srv.prefillGates(access.State{}, viewer{User: access.User{Email: "op@example.com", Operator: true}}, items, gates, gi)
		ge, ok := gates[repo]
		if !ok || ge.err != nil {
			t.Fatalf("gate = %+v, %v", ge, ok)
		}
		return ge.gate.Tree
	}

	first := gateTree()
	if want := git("rev-parse", "rc^{tree}"); first != want {
		t.Fatalf("gate tree %s, want the tree of rc %s", first, want)
	}
	if again := gateTree(); again != first {
		t.Fatalf("a gate whose stamp did not change was computed differently: %s then %s", first, again)
	}

	git("checkout", "-q", "rc")
	if err := os.WriteFile(filepath.Join(repo, "comments.md"), []byte("comments\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "comments")
	moved := git("rev-parse", "rc^{tree}")
	if moved == first {
		t.Fatal("the test did not move the tree of rc")
	}
	if got := gateTree(); got != moved {
		t.Fatalf("after rc moved the gate still read tree %s, want %s: the stamp ignored the configured staging branch", got, moved)
	}
}

// The stamp of a gate moves with the project's configured staging branch and with nothing the gate does not read.
func TestGateStampFollowsTheConfiguredStagingBranch(t *testing.T) {
	repo, git := customStagingRepo(t)
	srv := &Server{}
	stamp := func() string {
		t.Helper()
		s := srv.gateStamp("ledger", "convs", repo)
		if s == "" {
			t.Fatal("a repository with a configured staging branch got no stamp")
		}
		return s
	}
	before := stamp()
	if stamp() != before {
		t.Fatal("the stamp changed although nothing did")
	}

	git("branch", "unrelated")
	git("checkout", "-q", "unrelated")
	if err := os.WriteFile(filepath.Join(repo, "other.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "elsewhere")
	if stamp() != before {
		t.Fatal("a branch the gate does not read changed the stamp")
	}

	git("checkout", "-q", "rc")
	if err := os.WriteFile(filepath.Join(repo, "comments.md"), []byte("comments\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "comments")
	if stamp() == before {
		t.Fatal("the configured staging branch moved and the stamp did not")
	}

	if got := srv.gateStamp("", "convs", repo); got != "" {
		t.Fatalf("a gate without a ledger stamp was given %q", got)
	}
}
