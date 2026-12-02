// Package issuelink reads which GitHub issues a conversation's records name. It links no network code, so the t12
// program (which writes the release pull request body) and the cloud worker (which closes the issues) share it.
package issuelink

import (
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	// EvIssueSynced records the plan issue and the feature issues of a conversation.
	EvIssueSynced = "github-issue-synced"
	// EvLaneIssueSynced records the issue of a lane and every move of its status label.
	EvLaneIssueSynced = "lane-issue-synced"
)

// Numbers lists, ascending and without repeats, the issues the events name: the plan issue, the feature issues, the
// lane issues and the need-decision issues.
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
