package delivery

import (
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

var githubRemoteRe = regexp.MustCompile(`^(?:git@github\.com:|https://github\.com/)([^/]+)/([^/]+?)(?:\.git)?$`)

// githubRemote is owner/repo from a GitHub remote URL, "" for any other URL.
func githubRemote(url string) string {
	m := githubRemoteRe.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

var github = forge{
	adapter: "github", command: "create-pr", targetFlag: "repo",
	targetHelp: "owner/name (default: task field github_repo, then origin remote)",
	apiBase:    "https://api.github.com", changeText: true,
	tokenEnv: "GITHUB_TOKEN",
	noTarget: "error: cannot determine owner/name; pass --repo or set github_repo in the task",

	issueAdapter: "github-issues",
	noun:         "pull request", label: "PR #", idKey: "number", collection: "/pulls",

	resolve: func(env common.Env, run map[string]any, explicit, _ string) string {
		if explicit != "" {
			return explicit
		}
		if repo := text(run["github_repo"]); repo != "" {
			return repo
		}
		return githubRemote(env.OriginURL(common.Str(run["repo"])))
	},
	api: func(apiBase, repo string) string { return apiBase + "/repos/" + repo },
	branchPath: func(branch string) string {
		return "/branches/" + quote(branch, "/")
	},
	listPath: func(repo, branch, base string) string {
		owner, _, _ := strings.Cut(repo, "/")
		return "/pulls?state=open&head=" + quote(owner+":"+branch, ":/") + "&base=" + quote(base, "")
	},
	entries: listItems,
	payload: func(title, body, branch, base string) map[string]any {
		return map[string]any{"title": title, "head": branch, "base": base, "body": body}
	},
	read: func(pr any) change {
		return change{head: common.Dig(pr, "head", "sha"), target: common.Dig(pr, "base", "ref"),
			ref: common.Ref(common.Dig(pr, "html_url"))}
	},
	compare:  exact,
	describe: common.Head12,
}
