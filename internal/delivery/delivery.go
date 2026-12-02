package delivery

import (
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

var (
	Adapters = []string{"github", "gitlab", "bitbucket", "asana"}
	Outcomes = []string{"confirmed", "rejected", "denied", "uncertain"}
)

func Last(run model.Run, adapter string) map[string]any {
	deliveries := model.List(run["deliveries"])
	for _, deliverie := range slices.Backward(deliveries) {
		if d := model.Obj(deliverie); d["adapter"] == adapter {
			return d
		}
	}
	return nil
}

func CheckAllowed(run model.Run, adapter string, resolves bool) error {
	if phase := model.Str(run["phase"]); phase != "local-verified" {
		return fmt.Errorf("deliver requires phase 'local-verified', run is %s", profile.Repr(phase))
	}
	if !model.QCPassed(run) {
		return fmt.Errorf("deliver requires QC passed on the candidate commit %.12s", model.Str(model.Obj(run["candidate"])["commit"]))
	}
	if last := Last(run, adapter); last != nil && last["outcome"] == "uncertain" && !resolves {
		return fmt.Errorf("delivery via %s is blocked: the last outcome was uncertain (%v). Re-run the adapter as a read-back and "+
			"record it with --resolves; never retry the action blind.", adapter, last["detail"])
	}
	return nil
}

func CheckHead(run model.Run, head any) error {
	candidate := model.Str(model.Obj(run["candidate"])["commit"])
	if candidate == "" {
		return fmt.Errorf("deliver requires a pinned candidate")
	}
	if head != candidate {
		claim := "None"
		if head != nil {
			claim = fmt.Sprint(head)
			claim = claim[:min(12, len(claim))]
		}
		return fmt.Errorf("deliver is pinned to the reviewed head %.12s; the report claims %s", candidate, claim)
	}
	return nil
}

func Record(run model.Run, adapter string, report map[string]any, reportRef map[string]any) (map[string]any, error) {
	outcome, _ := report["outcome"].(string)
	if !slices.Contains(Outcomes, outcome) {
		return nil, fmt.Errorf("delivery report has an unknown outcome: %s", profile.Repr(report["outcome"]))
	}
	if err := CheckHead(run, report["head"]); err != nil {
		return nil, err
	}
	n := 1
	for _, d := range model.List(run["deliveries"]) {
		if model.Obj(d)["adapter"] == adapter {
			n++
		}
	}
	var detail any = ""
	if d, ok := report["detail"]; ok {
		detail = d
	}
	entry := map[string]any{"adapter": adapter, "outcome": outcome, "head": report["head"], "ref": report["ref"],
		"detail": detail, "report": reportRef, "at": model.NowS(), "n": n}
	run["deliveries"] = append(model.List(run["deliveries"]), entry)
	return entry, nil
}
