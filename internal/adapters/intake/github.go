package intake

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// listGitHub is the open issues of a repo that carry the label. The issues endpoint also
// lists pull requests; they are not tasks.
func listGitHub(env common.Env, apiBase, repo, label, token string) ([]issue, error) {
	base := strings.TrimRight(apiBase, "/")
	items, err := getPages(env, func(page int) string {
		return fmt.Sprintf("%s/repos/%s/issues?%s", base, repo, query(
			"state", "open", "labels", label, "per_page", strconv.Itoa(perPage), "page", strconv.Itoa(page)))
	}, token)
	if err != nil {
		return nil, err
	}
	var issues []issue
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if _, isPull := item["pull_request"]; isPull || !hasLabel(item["labels"], label) {
			continue
		}
		number, ok := intOf(item["number"])
		if !ok {
			return nil, fmt.Errorf("an issue has no usable number: %s", common.Text(item["number"]))
		}
		subIssues := 0
		if total := common.Dig(item, "sub_issues_summary", "total"); common.Truthy(total) {
			if subIssues, ok = intOf(total); !ok {
				return nil, fmt.Errorf("#%d has an unusable sub-issue count: %s", number, common.Text(total))
			}
		}
		blockers, err := blockedBy(env, base, repo, item, number, token)
		if err != nil {
			return nil, err
		}
		issues = append(issues, issue{Number: number, Title: titleText(item["title"]), Body: common.Str(item["body"]),
			URL: common.Str(item["html_url"]), SubIssues: subIssues, BlockedBy: blockers})
	}
	return issues, nil
}

func hasLabel(labels any, label string) bool {
	list, _ := labels.([]any)
	for _, lb := range list {
		if name := common.Str(common.Dig(lb, "name")); strings.ToLower(name) == strings.ToLower(label) {
			return true
		}
	}
	return false
}

// blockedBy is the issue's native "blocked by" issues; they are fetched only when the
// issue says it has any.
func blockedBy(env common.Env, base, repo string, item map[string]any, number int, token string) ([]blocker, error) {
	if !common.Truthy(common.Dig(item, "issue_dependencies_summary", "total_blocked_by")) {
		return nil, nil
	}
	url := fmt.Sprintf("%s/repos/%s/issues/%s/dependencies/blocked_by?per_page=%d", base, repo, common.Text(item["number"]), perPage)
	resp := env.Request("GET", url, token, nil, 0)
	body, isList := resp.Body.([]any)
	if resp.Status != 200 || !isList {
		_, detail := common.ReadOutcome(resp)
		return nil, fmt.Errorf("could not read what blocks #%d: %s", number, detail)
	}
	blockers := make([]blocker, 0, len(body))
	for _, raw := range body {
		b, ok := raw.(map[string]any)
		blockerNumber, numbered := intOf(b["number"])
		if !ok || !numbered {
			// A blocker that cannot be read must not be dropped: the task would run too early.
			return nil, fmt.Errorf("could not read what blocks #%d: an entry has no usable number", number)
		}
		repoURL := ""
		if v, present := b["repository_url"]; present {
			repoURL = common.Text(v)
		}
		parts := strings.Split(repoURL, "/")
		if len(parts) > 2 {
			parts = parts[len(parts)-2:]
		}
		state := "not_planned"
		switch {
		case b["state"] == "open":
			state = "open"
		case b["state_reason"] == "completed":
			state = "completed"
		}
		blockers = append(blockers, blocker{Repo: strings.Join(parts, "/"), Number: blockerNumber, State: state})
	}
	return blockers, nil
}
