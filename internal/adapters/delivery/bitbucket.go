package delivery

import (
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// minHash is the shortest abbreviated hash that is compared. Bitbucket reports 12
// characters; anything shorter is too ambiguous, and the remote state is unknown.
const minHash = 12

// compareHead is match, mismatch or unknown for a possibly abbreviated hash.
func compareHead(actual any, candidate string) string {
	s, ok := actual.(string)
	if !ok || len(s) < minHash {
		return unknown
	}
	if strings.HasPrefix(strings.ToLower(candidate), strings.ToLower(s)) {
		return match
	}
	return mismatch
}

// describeHead is the abbreviated hash a detail names, "missing" when there is none.
func describeHead(actual any) string {
	if !common.Truthy(actual) {
		return "missing"
	}
	return common.Head12(actual)
}

// bitbucketTip compares the full hash the branch reports with the candidate: pull requests
// report an abbreviated hash, so the full compare happens here.
func bitbucketTip(branchBody any, branch, candidate string) (outcome, detail string) {
	tip, ok := common.Dig(branchBody, "target", "hash").(string)
	if !ok || len(tip) != len(candidate) {
		return "uncertain", "could not read the full head of branch " + common.PyRepr(branch)
	}
	if strings.ToLower(tip) != strings.ToLower(candidate) {
		return "rejected", "branch " + common.PyRepr(branch) + " is at " + common.Head12(tip) +
			", not the reviewed head " + common.Head12(candidate) + "; push the reviewed head"
	}
	return "", ""
}

var bitbucket = forge{
	adapter: "bitbucket", command: "create-pr", targetFlag: "repo",
	targetHelp: "workspace/slug (default: task field bitbucket_repo, then origin remote)",
	changeText: true,
	tokenEnv:   "BITBUCKET_TOKEN",
	urlEnv:     "BITBUCKET_URL", urlDefault: "https://api.bitbucket.org/2.0",
	noTarget: "error: cannot determine workspace/slug; pass --repo or set bitbucket_repo in the task",

	noun: "pull request", label: "PR #", idKey: "id", collection: "/pullrequests",

	resolve: func(env common.Env, run map[string]any, explicit, _ string) string {
		if explicit != "" {
			return explicit
		}
		if repo := text(run["bitbucket_repo"]); repo != "" {
			return repo
		}
		host, path, ok := common.ParseRemote(env.OriginURL(common.Str(run["repo"])))
		if ok && host == "bitbucket.org" && strings.Count(path, "/") == 1 {
			return path
		}
		return ""
	},
	api:        func(apiBase, repo string) string { return apiBase + "/repositories/" + repo },
	branchPath: func(branch string) string { return "/refs/branches/" + quote(branch, "/") },
	listPath: func(_, branch, base string) string {
		q := `source.branch.name="` + branch + `" AND destination.branch.name="` + base + `"`
		return "/pullrequests?state=OPEN&q=" + url.QueryEscape(q)
	},
	entries: func(listing any) ([]any, bool) {
		values, ok := common.Dig(listing, "values").([]any)
		return values, ok
	},
	payload: func(title, body, branch, base string) map[string]any {
		return map[string]any{"title": title, "description": body,
			"source":      map[string]any{"branch": map[string]any{"name": branch}},
			"destination": map[string]any{"branch": map[string]any{"name": base}}}
	},
	read: func(pr any) change {
		return change{head: common.Dig(pr, "source", "commit", "hash"),
			target: common.Dig(pr, "destination", "branch", "name"),
			ref:    common.Ref(common.Dig(pr, "links", "html", "href"))}
	},
	compare:  compareHead,
	describe: describeHead,
	tip:      bitbucketTip,
}
