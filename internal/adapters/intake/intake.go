package intake

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const profilePath = ".t12/project.json"

// forge is what differs between the intake adapters: the task id prefix, the token, the two
// settings (flag and profile key) that select what to list, and the listing itself.
type forge struct {
	idPrefix, tokenEnv string
	scope              [2]string
	// dependsText is false for a forge whose native dependencies replace the `Depends on:` line.
	dependsText bool
	// apiBase is the default of --api-base; "" when the adapter has no such flag.
	apiBase string
	// list returns the normalised issues, or the reason the list could not be established.
	list func(env common.Env, apiBase, scope, label, token string) ([]issue, error)
}

// The GitHub access of the github-issues adapter, which the Context creator's GitHub channel shares: the API
// base URL (the adapter's --api-base overrides it) and the environment variable that holds the token.
const (
	GitHubAPIBase  = "https://api.github.com"
	GitHubTokenEnv = "GITHUB_TOKEN"
)

var forges = map[string]forge{
	"github-issues": {"gh", GitHubTokenEnv, [2]string{"repo", "label"}, false, GitHubAPIBase, listGitHub},
	"gitlab-issues": {"gl", "GITLAB_TOKEN", [2]string{"repo", "label"}, true, "", listGitLab},
	"asana-tasks":   {"as", "ASANA_TOKEN", [2]string{"project", "tag"}, true, "https://app.asana.com/api/1.0", listAsana},
}

// Main is the `intake` command of a forge adapter (github-issues, gitlab-issues, asana-tasks).
// Exit 0: every issue was handled. 1: the listing failed, nothing written. 2: the adapter
// could not run (usage, missing token, unusable profile, no repo or label).
func Main(adapter string, args []string, env common.Env) int {
	f, ok := forges[adapter]
	if !ok {
		env.Errorf("error: %s is not an intake adapter", adapter)
		return 2
	}
	if len(args) == 0 || args[0] != "intake" {
		env.Errorf("usage: %s intake --out-dir DIR [flags]\n%s: error: the command must be intake", adapter, adapter)
		return 2
	}
	set := flag.NewFlagSet(adapter, flag.ContinueOnError)
	repoConfig := set.String("repo-config", "", "path to .t12/project.json; its `intake` key sets defaults")
	trunkRepo := set.String("trunk-repo", "", "git checkout whose --trunk branch carries .t12/project.json")
	trunk := set.String("trunk", "", "branch to read the committed .t12/project.json from, instead of --repo-config")
	outDir := set.String("out-dir", "", "queue directory t12-queue reads")
	home := set.String("home", "", "state home; a task with a run there is left alone")
	scopeFlag := set.String(f.scope[0], "", f.scope[0]+", overriding the profile")
	labelFlag := set.String(f.scope[1], "", "only issues with this "+f.scope[1]+", overriding the profile")
	apiBase := f.apiBase
	if f.apiBase != "" {
		set.StringVar(&apiBase, "api-base", f.apiBase, "API base URL")
	}
	if code, done := common.ParseFlags(adapter, set, args[1:], env.Stderr, "out-dir"); done {
		return code
	}

	token := env.Getenv(f.tokenEnv)
	if token == "" {
		env.Errorf("error: %s is not set", f.tokenEnv)
		return 2
	}
	profile, projects, err := intakeProfile(env, adapter, *repoConfig, *trunkRepo, *trunk)
	if err != nil {
		env.Errorf("error: %v", err)
		return 2
	}
	scope := firstSet(*scopeFlag, profile[f.scope[0]])
	label := firstSet(*labelFlag, profile[f.scope[1]])
	if scope == "" || label == "" {
		env.Errorf("error: give --%s and --%s, or an `intake` key in --repo-config; "+
			"without a %s every open issue would become a task", f.scope[0], f.scope[1], f.scope[1])
		return 2
	}
	issues, err := f.list(env, apiBase, scope, label, token)
	if err != nil {
		env.Errorf("error: %v; nothing written", err)
		return 1
	}
	abs, err := filepath.Abs(*outDir)
	if err != nil {
		return env.Exit(err)
	}
	var rec *record.Home
	if *home != "" {
		h, err := env.Home(*home)
		if err != nil {
			return env.Exit(err)
		}
		rec = &h
	}
	return env.Exit(sync(env, issues, adapter, scope, f.idPrefix, abs, rec, f.dependsText, projects))
}

// firstSet is the flag when given, else the profile's value when truthy: Python's `a or b`.
func firstSet(flagValue string, profileValue any) string {
	if flagValue != "" {
		return flagValue
	}
	if common.Truthy(profileValue) {
		return common.Text(profileValue)
	}
	return ""
}

// intakeProfile is the `intake` object of the profile named by --repo-config, or of the
// profile committed on --trunk, and the names of the projects the profile declares (none
// when it declares none). Only those two keys are read, as raw JSON; the profile is not
// validated here.
func intakeProfile(env common.Env, adapter, repoConfig, trunkRepo, trunk string) (map[string]any, []string, error) {
	if repoConfig != "" && (trunk != "" || trunkRepo != "") {
		return nil, nil, errors.New("give --repo-config or --trunk-repo/--trunk, not both")
	}
	if (trunk != "") != (trunkRepo != "") {
		return nil, nil, errors.New("--trunk-repo and --trunk go together")
	}
	var source, text string
	switch {
	case trunk != "":
		source = fmt.Sprintf("%s on branch %s", profilePath, common.PyRepr(trunk))
		var err error
		if text, err = committedProfile(env, trunkRepo, trunk); err != nil {
			return nil, nil, err
		}
	case repoConfig != "":
		source = repoConfig
		data, err := os.ReadFile(repoConfig)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot read %s: %v", source, err)
		}
		text = string(data)
	default:
		return map[string]any{}, nil, nil
	}
	whole, ok := parseObject(text)
	if !ok {
		return nil, nil, fmt.Errorf("cannot read %s: not a JSON object", source)
	}
	var projects []string
	declaredRaw, set := whole["projects"]
	if !set {
		declaredRaw, set = whole["products"] // the key before the project rename; profiles live in git and are not rewritten
	}
	if set {
		declared, isObject := declaredRaw.(map[string]any)
		if !isObject {
			return nil, nil, fmt.Errorf("cannot read %s: projects is not an object", source)
		}
		for name := range declared {
			projects = append(projects, name)
		}
		slices.Sort(projects)
	}
	raw := whole["intake"]
	if !common.Truthy(raw) {
		return map[string]any{}, projects, nil
	}
	intake, isObject := raw.(map[string]any)
	if adapterName, named := intake["adapter"]; !isObject || (named && adapterName != nil && adapterName != any(adapter)) {
		return nil, nil, fmt.Errorf("%s does not name %s as its intake adapter", source, common.PyRepr(adapter))
	}
	return intake, projects, nil
}

// committedProfile is .t12/project.json as committed on a local branch, not the working tree.
func committedProfile(env common.Env, repo, branch string) (string, error) {
	head, err := env.Git(repo, "rev-parse", "--verify", "--quiet", "--end-of-options", "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("branch %s does not exist in %s", common.PyRepr(branch), repo)
	}
	shown, err := env.Git(repo, "show", strings.TrimSpace(head)+":"+profilePath)
	if err != nil {
		return "", fmt.Errorf("branch %s in %s has no %s", common.PyRepr(branch), repo, profilePath)
	}
	return shown, nil
}

// getPages is every item of a paged list endpoint. A page that fails after earlier pages
// succeeded fails the whole listing.
func getPages(env common.Env, urlForPage func(page int) string, token string) ([]any, error) {
	var items []any
	for page := 1; page <= maxPages; page++ {
		resp := env.Request("GET", urlForPage(page), token, nil, 0)
		body, isList := resp.Body.([]any)
		if resp.Status != 200 || !isList {
			_, detail := common.ReadOutcome(resp)
			return nil, fmt.Errorf("could not list issues: %s", detail)
		}
		items = append(items, body...)
		if len(body) < perPage {
			return items, nil
		}
	}
	return nil, fmt.Errorf("more than %d issues match; narrow the label", maxPages*perPage)
}

// query is Python's urlencode of pairs, in the order given.
func query(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, url.QueryEscape(pairs[i])+"="+url.QueryEscape(pairs[i+1]))
	}
	return strings.Join(parts, "&")
}

// intOf is Python's int(v) for decoded JSON: an integer, a number cut at the point, or a
// string of digits.
func intOf(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int(n), true
		}
		f, err := x.Float64()
		return int(f), err == nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

// titleText is str(title or "").
func titleText(v any) string {
	if !common.Truthy(v) {
		return ""
	}
	return common.Text(v)
}
