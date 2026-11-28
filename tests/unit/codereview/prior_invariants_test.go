package codereview_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
)

func TestAReReviewDoesNotCarryTheInventedDependencyFindingOfTheEarlierReview(t *testing.T) {
	t.Parallel()
	in := newInput(t, map[string]string{"package.json": `{"dependencies": {"hono": "4", "left-padz": "1"}}`})
	in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: "package.json"})
	var spec omprpc.Spec
	first, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
	if err != nil || first.Verdict != codereview.ChangesRequested || len(first.Blocking()) != 1 || first.Blocking()[0].Rule != "invented-dependency" {
		t.Fatalf("first review: %v %+v", err, first)
	}
	res, err := codereview.Run(in, options(answering(&spec, review("approve", nil))))
	if err != nil || len(res.Prior) != 0 || !strings.Contains(spec.Prompt, `"prior_findings":[]`) {
		t.Fatalf("the script finding came back as a prior finding to answer: %v %+v\n%s", err, res.Prior, spec.Prompt)
	}
}
