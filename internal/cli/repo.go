package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func init() {
	commands["repo"] = command{"auth|list|connect|init|issues [--home DIR] [--repo OWNER/REPO|URL] [--name SLUG] [--type TYPE] [--state open|closed|all] [--search Q] [--limit N] [--by ACTOR] [--json]", cmdRepo}
}

type repoListItem struct {
	ghrepo.Repo
	ConnectedProject string `json:"connected_project,omitempty"`
	ProjectDir       string `json:"project_dir,omitempty"`
}

type repoConnectResult struct {
	Slug          string `json:"project"`
	RepoDir       string `json:"project_dir"`
	Repository    string `json:"repository"`
	DefaultBranch string `json:"default_branch"`
	StagingBranch string `json:"staging_branch"`
	StagingCommit string `json:"staging_commit"`
	Adopted       bool   `json:"adopted"`
	Created       bool   `json:"created,omitempty"`
	ProjectType   string `json:"project_type"`
	Stack         string `json:"stack,omitempty"`
}

func cmdRepo(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		set.Usage()
		if len(args) > 0 {
			return flag.ErrHelp
		}
		return errUsage
	}
	verb := args[0]
	switch verb {
	case "auth":
		return cmdRepoAuth(e, set, args[1:])
	case "list":
		return cmdRepoList(e, set, args[1:])
	case "connect":
		return cmdRepoConnect(e, set, args[1:])
	case "init":
		return cmdRepoInit(e, set, args[1:])
	case "issues":
		return cmdRepoIssues(e, set, args[1:])
	default:
		set.Usage()
		return errUsage
	}
}

func writeJSONError(e env, err error) {
	payload := map[string]any{"error": err.Error()}
	var gerr *ghrepo.Error
	if errors.As(err, &gerr) && gerr.Kind != "" {
		payload["kind"] = gerr.Kind
	}
	_ = writeJSON(e, payload)
}

func cmdRepoAuth(e env, set *flag.FlagSet, args []string) error {
	asJSON := set.Bool("json", false, "print JSON output")
	if err := parse(set, args); err != nil {
		return err
	}
	if set.NArg() > 0 {
		set.Usage()
		return errUsage
	}
	st, err := e.checkGitHubAuth()
	if err != nil {
		if *asJSON {
			_ = writeJSON(e, ghrepo.AuthStatus{Authenticated: false, Host: "github.com", Error: err.Error()})
			return exitCodeError{code: 1}
		}
		return err
	}
	if !st.Authenticated {
		if *asJSON {
			_ = writeJSON(e, st)
			return exitCodeError{code: 1}
		}
		fmt.Fprintf(e.stderr, "not signed in to GitHub: %s\n", st.Error)
		return exitCodeError{code: 1}
	}
	if *asJSON {
		return writeJSON(e, st)
	}
	if st.Name != "" {
		fmt.Fprintf(e.stdout, "signed in to GitHub as %s (%s)\n", st.Login, st.Name)
	} else {
		fmt.Fprintf(e.stdout, "signed in to GitHub as %s\n", st.Login)
	}
	return nil
}

func connectedByRepoReadOnly(home record.Home) (map[string]record.ConnectedProject, error) {
	out := map[string]record.ConnectedProject{}
	list, err := home.ConnectedProjects()
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		if p.Repository != "" {
			out[strings.ToLower(p.Repository)] = p
		}
	}
	return out, nil
}

func cmdRepoList(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	search := set.String("search", "", "filter repositories by name, description, or language")
	limit := set.Int("limit", ghrepo.DefaultLimit, "maximum number of repositories to return")
	asJSON := set.Bool("json", false, "print JSON output")
	if err := parse(set, args); err != nil {
		return err
	}
	if set.NArg() > 0 || *limit < 0 {
		set.Usage()
		return errUsage
	}
	repos, err := e.listGitHubRepos(*search, *limit)
	if err != nil {
		if *asJSON {
			auth := true
			var gerr *ghrepo.Error
			if errors.As(err, &gerr) && gerr.Kind == ghrepo.KindAuth {
				auth = false
			}
			_ = writeJSON(e, map[string]any{
				"authenticated": auth,
				"error":         err.Error(),
				"repos":         []repoListItem{},
			})
			return exitCodeError{code: 1}
		}
		return err
	}
	homeH, err := e.openHome(*home)
	var connected map[string]record.ConnectedProject
	if err == nil {
		connected, err = connectedByRepoReadOnly(homeH)
	}
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
			return exitCodeError{code: 1}
		}
		return err
	}
	items := make([]repoListItem, 0, len(repos))
	for _, r := range repos {
		item := repoListItem{Repo: r}
		if cur, ok := connected[strings.ToLower(r.FullName)]; ok {
			item.ConnectedProject = cur.Name
			item.ProjectDir = cur.RepoDir
		}
		items = append(items, item)
	}
	if *asJSON {
		return writeJSON(e, map[string]any{
			"authenticated": true,
			"repos":         items,
		})
	}
	if len(items) == 0 {
		fmt.Fprintln(e.stdout, "no matching GitHub repositories found")
		return nil
	}
	for _, it := range items {
		vis := "public"
		if it.Private {
			vis = "private"
		}
		conn := ""
		if it.ConnectedProject != "" {
			conn = "connected:" + it.ConnectedProject
		}
		fmt.Fprintf(e.stdout, "%s\t%s\t%s\t%s\t%s\n", it.FullName, vis, it.Language, conn, it.Description)
	}
	return nil
}

func cmdRepoConnect(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	repoFlag := set.String("repo", "", "GitHub repository (owner/repo or URL)")
	nameFlag := set.String("name", "", "override local project slug")
	typeFlag := set.String("type", "", "override detected project type")
	byFlag := set.String("by", "", "who connected the repository")
	asJSON := set.Bool("json", false, "print JSON output")
	if err := parse(set, args, "repo"); err != nil {
		return err
	}
	if set.NArg() > 0 {
		set.Usage()
		return errUsage
	}
	ref, err := ghrepo.ParseRepoRef(*repoFlag)
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
		} else {
			fmt.Fprintf(e.stderr, "t12: %v\n", err)
		}
		return errUsage
	}
	h, err := e.openHome(*home)
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
		}
		return err
	}
	res, err := connectRepoRef(e, h, ref, *nameFlag, *typeFlag, *byFlag)
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
		}
		return err
	}
	if *asJSON {
		return writeJSON(e, res)
	}
	fmt.Fprintf(e.stdout, "connected %s -> %s (project %s, branch %s)\n", res.Repository, res.RepoDir, res.Slug, res.StagingBranch)
	return nil
}

func cmdRepoInit(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	nameFlag := set.String("name", "", "project slug (for example bakery-blog)")
	typeFlag := set.String("type", "web-app", "project type (web-app, web-blog, web-3d or freeform)")
	repoFlag := set.String("repo", "", "optional GitHub repository (owner/repo or URL)")
	byFlag := set.String("by", "", "who initialized the project")
	asJSON := set.Bool("json", false, "print JSON output")
	if err := parse(set, args, "name"); err != nil {
		return err
	}
	if set.NArg() > 0 {
		set.Usage()
		return errUsage
	}
	h, err := e.openHome(*home)
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
		}
		return err
	}
	res, err := devops.InitLocalProject(h, devops.InitOptions{
		Slug:        *nameFlag,
		ProjectType: *typeFlag,
		Repository:  *repoFlag,
		Actor:       *byFlag,
	})
	if err != nil {
		if *asJSON {
			writeJSONError(e, err)
		} else {
			fmt.Fprintf(e.stderr, "t12: %v\n", err)
		}
		if errors.Is(err, devops.ErrBadInput) {
			return errUsage
		}
		return err
	}
	out := toRepoConnectResult(res)
	if *asJSON {
		return writeJSON(e, out)
	}
	fmt.Fprintf(e.stdout, "initialized %s (project %s, branches %s, %s)\n", out.RepoDir, out.Slug, out.DefaultBranch, out.StagingBranch)
	return nil
}

func resolveRepoMeta(e env, ref ghrepo.RepoRef, branchOverride string) (ghrepo.RepoRef, ghrepo.Repo, string, error) {
	if branchOverride != "" {
		if err := ghrepo.ValidateBranchName(branchOverride); err != nil {
			return ghrepo.RepoRef{}, ghrepo.Repo{}, "", err
		}
		return ref, ghrepo.Repo{
			FullName:      ref.Slug(),
			Owner:         ref.Owner,
			Name:          ref.Name,
			DefaultBranch: branchOverride,
		}, branchOverride, nil
	}
	meta, err := e.getGitHubRepo(ref.Slug())
	if err != nil {
		return ghrepo.RepoRef{}, ghrepo.Repo{}, "", err
	}
	repoSlug := cmp.Or(strings.TrimSpace(meta.FullName), ref.Slug())
	if canon, perr := ghrepo.ParseRepoRef(repoSlug); perr == nil {
		ref = canon
	}
	defaultBranch := cmp.Or(strings.TrimSpace(meta.DefaultBranch), project.DefaultMainBranch)
	if err := ghrepo.ValidateBranchName(defaultBranch); err != nil {
		return ghrepo.RepoRef{}, ghrepo.Repo{}, "", err
	}
	return ref, meta, defaultBranch, nil
}

func connectRepoRef(e env, h record.Home, ref ghrepo.RepoRef, slugOverride, projectType, actor string) (repoConnectResult, error) {
	if err := devops.ValidateOptionalSlug(slugOverride); err != nil {
		return repoConnectResult{}, err
	}
	if err := devops.ValidateProjectType(projectType); err != nil {
		return repoConnectResult{}, err
	}
	resolvedRef, meta, defaultBranch, err := resolveRepoMeta(e, ref, "")
	if err != nil {
		return repoConnectResult{}, err
	}
	return connectRepoResolved(e, h, resolvedRef, meta, defaultBranch, slugOverride, projectType, actor)
}

func connectRepoResolved(e env, h record.Home, ref ghrepo.RepoRef, meta ghrepo.Repo, defaultBranch, slugOverride, projectType, actor string) (repoConnectResult, error) {
	res, err := devops.ConnectRepo(h, devops.ConnectOptions{
		Ref:           ref,
		Meta:          meta,
		DefaultBranch: defaultBranch,
		SlugOverride:  slugOverride,
		ProjectType:   projectType,
		Actor:         actor,
		CloneOrSync:   e.cloneOrSyncRepo,
	})
	if err != nil {
		return repoConnectResult{}, err
	}
	return toRepoConnectResult(res), nil
}

func toRepoConnectResult(res devops.ConnectResult) repoConnectResult {
	return repoConnectResult{
		Slug:          res.Slug,
		RepoDir:       res.RepoDir,
		Repository:    res.Repository,
		DefaultBranch: res.DefaultBranch,
		StagingBranch: res.StagingBranch,
		StagingCommit: res.StagingCommit,
		Adopted:       res.Adopted,
		Created:       res.Created,
		ProjectType:   res.ProjectType,
		Stack:         res.Stack,
	}
}

func cmdRepoIssues(e env, set *flag.FlagSet, args []string) error {
	homeFlag := set.String("home", "", "state home (optional, reads connected project issue limits)")
	repoFlag := set.String("repo", "", "GitHub repository (owner/repo or URL)")
	state := set.String("state", "open", "issue state filter: open, closed, or all")
	search := set.String("search", "", "filter issues by number, title, label, or author")
	limit := set.Int("limit", ghrepo.DefaultLimit, "maximum number of issues to return")
	asJSON := set.Bool("json", false, "print JSON output")
	if err := parse(set, args, "repo"); err != nil {
		return err
	}
	if set.NArg() > 0 || *limit < 0 {
		set.Usage()
		return errUsage
	}
	ref, err := ghrepo.ParseRepoRef(*repoFlag)
	if err != nil {
		fmt.Fprintf(e.stderr, "t12: %v\n", err)
		return errUsage
	}
	var homeDir record.Home
	if *homeFlag != "" {
		var herr error
		if homeDir, herr = e.openHome(*homeFlag); herr != nil {
			return herr
		}
	} else if d, derr := e.openHome(""); derr == nil {
		homeDir = d
	}
	maxIssues := resolveCLIMaxIssues(homeDir, "", ref.Slug())
	issues, err := e.listGitHubIssues(ref.Slug(), *state, *search, *limit)
	if err != nil {
		if *asJSON {
			auth := true
			var ierr *ghissue.Error
			if errors.As(err, &ierr) && ierr.Kind == ghissue.KindAuth {
				auth = false
			}
			_ = writeJSON(e, map[string]any{
				"authenticated": auth,
				"repository":    ref.Slug(),
				"max_issues":    maxIssues,
				"error":         err.Error(),
				"issues":        []ghissue.IssueSummary{},
			})
			return exitCodeError{code: 1}
		}
		return err
	}
	if *asJSON {
		return writeJSON(e, map[string]any{
			"authenticated": true,
			"repository":    ref.Slug(),
			"max_issues":    maxIssues,
			"issues":        issues,
		})
	}
	if len(issues) == 0 {
		fmt.Fprintf(e.stdout, "no %s issues found in %s\n", *state, ref.Slug())
		return nil
	}
	for _, iss := range issues {
		fmt.Fprintf(e.stdout, "#%d\t%s\t%s\t%s\t%s\n", iss.Number, iss.State, iss.Title, strings.Join(iss.Labels, ","), iss.URL)
	}
	return nil
}
