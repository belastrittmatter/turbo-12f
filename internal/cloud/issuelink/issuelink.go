package issuelink

import (
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	EvIssueSynced     = "github-issue-synced"
	EvLaneIssueSynced = "lane-issue-synced"
)

func Numbers(events []record.Event) []int {
	var out []int
	for _, ev := range events {
		switch ev.Type {
		case EvIssueSynced, EvLaneIssueSynced, decisions.EvDecisionIssueOpened:
		default:
			continue
		}
		var n int
		switch v := ev.Detail["number"].(type) {
		case int:
			n = v
		case int64:
			n = int(v)
		case float64:
			n = int(v)
		}
		if n > 0 && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
