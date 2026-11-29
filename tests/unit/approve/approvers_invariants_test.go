package approve_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestAListedApproverApprovesEveryRuleButDataLossWhichOnlyTheAcceptorApproves(t *testing.T) {
	t.Parallel()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	prefs := project.DefaultPreferences()
	prefs.MergePolicy.Approvers = []string{"pat"}
	if err := project.Write(repo, cat.NewProject("bakery-blog"), prefs); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "project")
	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const req, lane = "r-1", "L1"
	if _, err := home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:rosa"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Type: record.EvConfirmed, Detail: map[string]any{"by": "rosa"}},
		{Lane: lane, Type: orchestrator.EvLaneOpen, Detail: map[string]any{"worktree": repo, "base": "not-a-revision"}},
		{Lane: lane, Step: orchestrator.Policy, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.Delivery, "why": "touches delivery", "approver": mergepolicy.ByOperator, "patch_id": "p1", "would_wait": false}},
		{Lane: lane, Step: orchestrator.Policy, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.DataLoss, "why": "drops a column", "approver": mergepolicy.ByAcceptor, "patch_id": "p1", "would_wait": false}},
		{Lane: lane, Step: orchestrator.Policy, Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "delivery, data-loss"}},
	} {
		if _, err := home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	approve := func(by string, extra ...string) (int, string) {
		var out, errOut bytes.Buffer
		args := append([]string{"approve", "--home", home.Dir, "--request", req, "--lane", lane, "--by", by}, extra...)
		code := cli.Main(args, &out, &errOut, cli.Real())
		return code, out.String() + errOut.String()
	}
	approved := func() map[string]string {
		events, err := home.Events(req)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, e := range events {
			if e.Type == mergepolicy.EvApproval {
				got[e.Detail["rule"].(string)] = e.Detail["by"].(string)
			}
		}
		return got
	}

	if code, out := approve("stranger"); code == 0 || len(approved()) != 0 {
		t.Fatalf("someone who is neither Operator, listed approver nor acceptor approved: %d %s %v", code, out, approved())
	}
	if code, out := approve("pat"); code != 0 || !strings.Contains(out, "still waiting: "+mergepolicy.DataLoss) {
		t.Fatalf("listed approver: %d %s", code, out)
	}
	if got := approved(); len(got) != 1 || got[mergepolicy.Delivery] != "pat" {
		t.Fatalf("approvals %v: the listed approver approves delivery and never data-loss", got)
	}
	if code, out := approve("pat", "--rule", mergepolicy.DataLoss); code == 0 {
		t.Fatalf("a listed approver approved data-loss: %s", out)
	}
	if code, out := approve("rosa", "--rule", mergepolicy.DataLoss); code != 0 {
		t.Fatalf("acceptor on data-loss: %d %s", code, out)
	}
	if got := approved(); got[mergepolicy.DataLoss] != "rosa" {
		t.Fatalf("approvals %v", got)
	}
}
