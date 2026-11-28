package delivery

import (
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

var gitlab = forge{
	adapter: "gitlab", command: "create-mr", targetFlag: "project",
	targetHelp: "group/name (default: task field gitlab_project, then origin remote)",
	changeText: true,
	tokenEnv:   "GITLAB_TOKEN",
	urlEnv:     "GITLAB_URL", urlDefault: "https://gitlab.com",
	noTarget: "error: cannot determine the GitLab project; pass --project or set gitlab_project in the task",

	issueAdapter: "gitlab-issues",
	noun:         "merge request", label: "MR !", idKey: "iid", collection: "/merge_requests",

	resolve: func(env common.Env, run map[string]any, explicit, apiBase string) string {
		if explicit != "" {
			return explicit
		}
		if project := text(run["gitlab_project"]); project != "" {
			return project
		}
		host, path, ok := common.ParseRemote(env.OriginURL(common.Str(run["repo"])))
		if base, err := url.Parse(apiBase); ok && err == nil && host == strings.ToLower(base.Hostname()) {
			return path
		}
		return ""
	},
	api: func(apiBase, project string) string {
		return apiBase + "/api/v4/projects/" + quote(project, "")
	},
	branchPath: func(branch string) string { return "/repository/branches/" + quote(branch, "") },
	listPath: func(_, branch, base string) string {
		return "/merge_requests?state=opened&source_branch=" + quote(branch, "") +
			"&target_branch=" + quote(base, "")
	},
	entries: listItems,
	payload: func(title, body, branch, base string) map[string]any {
		return map[string]any{"title": title, "source_branch": branch, "target_branch": base,
			"description": body}
	},
	read: func(mr any) change {
		return change{head: common.Dig(mr, "sha"), target: common.Dig(mr, "target_branch"),
			ref: common.Ref(common.Dig(mr, "web_url"))}
	},
	compare:  exact,
	describe: common.Head12,
}
