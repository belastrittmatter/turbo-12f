package backend

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// An OK given in the cloud must be the approval the merge policy reads on the next run, for the rules the lane waits on
// now: a rule matched before an earlier park and since cleared is not approved again.
func TestCloudApproveRecordsTheApprovalTheMergePolicyReads(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	const req = "r-20261201-050000-abcd"
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Lane: "t1", Step: orchestrator.Policy, Type: mergepolicy.EvMatch, Detail: map[string]any{"rule": "licence", "approver": mergepolicy.ByOperator, "patch_id": "old"}},
		{Lane: "t1", Step: orchestrator.Policy, Type: orchestrator.EvParked},
		{Lane: "t1", Step: orchestrator.Analyze, Type: orchestrator.EvSendBack, Detail: map[string]any{"from": orchestrator.Policy, "to": orchestrator.Analyze}},
		{Lane: "t1", Step: orchestrator.Policy, Type: mergepolicy.EvMatch, Detail: map[string]any{"rule": "auth", "approver": mergepolicy.ByOperator, "patch_id": "p2", "why": "sign-in"}},
		{Lane: "t1", Step: orchestrator.Policy, Type: orchestrator.EvParked},
	} {
		if _, err := home.Append(req, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&Backend{}).RunApprove(home, req, "t1", "op@example.com", "", "", false); err != nil {
		t.Fatalf("approve: %v", err)
	}
	events, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	var approved []string
	for _, e := range events {
		if e.Type == mergepolicy.EvApproval {
			approved = append(approved, e.Detail["rule"].(string)+"@"+e.Detail["patch_id"].(string))
		}
	}
	if len(approved) != 1 || approved[0] != "auth@p2" {
		t.Fatalf("approvals %v, want only auth for the waiting patch p2", approved)
	}
}
