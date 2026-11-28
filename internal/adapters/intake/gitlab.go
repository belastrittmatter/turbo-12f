package intake

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// listGitLab is the opened issues of a project that carry the label. The instance is
// GITLAB_URL, https://gitlab.com when unset.
func listGitLab(env common.Env, _, project, label, token string) ([]issue, error) {
	base := env.Getenv("GITLAB_URL")
	if base == "" {
		base = "https://gitlab.com"
	}
	base = strings.TrimRight(base, "/")
	// Python's quote(project, safe=""): the project path is one segment, "/" included.
	encoded := strings.ReplaceAll(url.QueryEscape(project), "+", "%20")
	items, err := getPages(env, func(page int) string {
		return fmt.Sprintf("%s/api/v4/projects/%s/issues?%s", base, encoded, query(
			"state", "opened", "labels", label, "per_page", strconv.Itoa(perPage), "page", strconv.Itoa(page)))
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
		labels, _ := item["labels"].([]any)
		found := false
		for _, lb := range labels {
			found = found || strings.ToLower(common.Text(lb)) == strings.ToLower(label)
		}
		if !found {
			continue
		}
		number, ok := intOf(item["iid"])
		if !ok {
			return nil, fmt.Errorf("an issue has no usable iid: %s", common.Text(item["iid"]))
		}
		issues = append(issues, issue{Number: number, Title: titleText(item["title"]),
			Body: common.Str(item["description"]), URL: common.Str(item["web_url"])})
	}
	return issues, nil
}
