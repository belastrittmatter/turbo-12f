package ghapi

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
)

type apiUser struct {
	Login string `json:"login"`
	Name  string `json:"name"`
}

type apiRepo struct {
	FullName      string  `json:"full_name"`
	Name          string  `json:"name"`
	Owner         apiUser `json:"owner"`
	Description   string  `json:"description"`
	DefaultBranch string  `json:"default_branch"`
	HTMLURL       string  `json:"html_url"`
	Language      string  `json:"language"`
	PushedAt      string  `json:"pushed_at"`
	Private       bool    `json:"private"`
	Archived      bool    `json:"archived"`
	Permissions   *struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

type apiLabel struct {
	Name string `json:"name"`
}

type apiIssue struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	State       string     `json:"state"`
	StateReason string     `json:"state_reason"`
	HTMLURL     string     `json:"html_url"`
	UpdatedAt   string     `json:"updated_at"`
	Comments    int        `json:"comments"`
	User        apiUser    `json:"user"`
	Labels      []apiLabel `json:"labels"`
	PullRequest *struct {
		URL string `json:"url"`
	} `json:"pull_request"`
}

type apiComment struct {
	ID        int64   `json:"id"`
	User      apiUser `json:"user"`
	Body      string  `json:"body"`
	CreatedAt string  `json:"created_at"`
}

type apiContent struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

func (c *Client) CheckAuth(ctx context.Context) (ghrepo.AuthStatus, error) {
	if strings.TrimSpace(c.Token) == "" {
		return ghrepo.AuthStatus{Authenticated: false, Host: "github.com", Error: "GITHUB_TOKEN is not set"}, nil
	}
	var u apiUser
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		var gerr *ghcli.Error
		if errors.As(err, &gerr) && (gerr.Kind == ghcli.KindAuth || gerr.Kind == ghcli.KindForbidden) {
			return ghrepo.AuthStatus{Authenticated: false, Host: "github.com", Error: gerr.Msg}, nil
		}
		return ghrepo.AuthStatus{}, err
	}
	return ghrepo.AuthStatus{
		Authenticated: u.Login != "",
		Login:         u.Login,
		Name:          u.Name,
		Host:          "github.com",
	}, nil
}

// RepoTargets is where the token's person can put a new repository. A GitHub App user token acts only where the App is
// installed, and a repository that does not exist yet is reachable only by an installation on all repositories.
type RepoTargets struct {
	// Orgs are the organisations with such an installation.
	Orgs []string
	// OwnReady says the person's own account has one; true when GitHub cannot tell (a token that is not a GitHub
	// App user token), so nothing is refused on a guess.
	OwnReady bool
	// AppSlug names the App (for its install page) when any installation is visible.
	AppSlug string
}

// RepoTargets reads GET /user/installations for login, the token's person. A token that cannot list installations
// lists the person's organisations instead (GET /user/orgs).
func (c *Client) RepoTargets(ctx context.Context, login string) (RepoTargets, error) {
	var installs struct {
		Installations []struct {
			AppSlug             string `json:"app_slug"`
			RepositorySelection string `json:"repository_selection"`
			Account             struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"account"`
		} `json:"installations"`
	}
	var t RepoTargets
	if err := c.do(ctx, http.MethodGet, "/user/installations?per_page=100", nil, &installs); err == nil {
		for _, in := range installs.Installations {
			t.AppSlug = cmp.Or(t.AppSlug, strings.TrimSpace(in.AppSlug))
			acct := strings.TrimSpace(in.Account.Login)
			if acct == "" || in.RepositorySelection != "all" {
				continue
			}
			switch {
			case strings.EqualFold(acct, login):
				t.OwnReady = true
			case strings.EqualFold(in.Account.Type, "Organization"):
				t.Orgs = append(t.Orgs, acct)
			}
		}
		return t, nil
	}
	var member []apiUser
	if err := c.do(ctx, http.MethodGet, "/user/orgs?per_page=100", nil, &member); err != nil {
		return RepoTargets{}, err
	}
	t.OwnReady = true
	for _, o := range member {
		if l := strings.TrimSpace(o.Login); l != "" && !strings.EqualFold(l, login) {
			t.Orgs = append(t.Orgs, l)
		}
	}
	return t, nil
}

func toRepo(r apiRepo) ghrepo.Repo {
	branch := strings.TrimSpace(r.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	canPush := r.Permissions != nil && r.Permissions.Push
	return ghrepo.Repo{
		FullName:      r.FullName,
		Owner:         r.Owner.Login,
		Name:          r.Name,
		Description:   strings.TrimSpace(r.Description),
		DefaultBranch: branch,
		HTMLURL:       r.HTMLURL,
		Language:      strings.TrimSpace(r.Language),
		PushedAt:      strings.TrimSpace(r.PushedAt),
		Private:       r.Private,
		Archived:      r.Archived,
		CanPush:       canPush,
	}
}

func (c *Client) ListRepos(ctx context.Context, query string, limit int) ([]ghrepo.Repo, error) {
	if limit <= 0 {
		limit = ghrepo.DefaultLimit
	}
	if limit > ghrepo.MaxLimit {
		limit = ghrepo.MaxLimit
	}
	var raw []apiRepo
	if err := c.do(ctx, http.MethodGet, "/user/repos?sort=updated&per_page=100", nil, &raw); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ghrepo.Repo, 0, min(len(raw), limit))
	for _, r := range raw {
		repo := toRepo(r)
		if q != "" {
			hay := strings.ToLower(repo.FullName + "\n" + repo.Description + "\n" + repo.Language)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, repo)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (c *Client) GetRepo(ctx context.Context, ref string) (ghrepo.Repo, error) {
	parsed, err := ghrepo.ParseRepoRef(ref)
	if err != nil {
		return ghrepo.Repo{}, err
	}
	var raw apiRepo
	path := fmt.Sprintf("/repos/%s/%s", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return ghrepo.Repo{}, err
	}
	return toRepo(raw), nil
}

func (c *Client) CreateRepo(ctx context.Context, owner, name string, private, autoInit bool) (ghrepo.Repo, error) {
	payload := map[string]any{
		"name":      name,
		"private":   private,
		"auto_init": autoInit,
	}
	endpoint := "/user/repos"
	if owner = strings.TrimSpace(owner); owner != "" {
		st, err := c.CheckAuth(ctx)
		if err != nil {
			return ghrepo.Repo{}, err
		}
		if st.Login != "" && !strings.EqualFold(st.Login, owner) {
			endpoint = fmt.Sprintf("/orgs/%s/repos", url.PathEscape(owner))
		}
	}
	var raw apiRepo
	if err := c.do(ctx, http.MethodPost, endpoint, payload, &raw); err != nil {
		return ghrepo.Repo{}, err
	}
	repo := toRepo(raw)
	// GitHub can leave Actions off on a new repository, so the CI workflow DevOps pushes would never run. Turning it
	// on needs the administration permission the create just used; a failure must not orphan the repository made.
	_ = c.EnableActions(ctx, repo.FullName)
	return repo, nil
}

// EnableActions turns GitHub Actions on for a repository, allowing every action (PUT /repos/{repo}/actions/permissions).
func (c *Client) EnableActions(ctx context.Context, repoSlug string) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/permissions", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	return c.do(ctx, http.MethodPut, path, map[string]any{"enabled": true, "allowed_actions": "all"}, nil)
}

func (c *Client) ListIssues(ctx context.Context, repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	if state == "" {
		state = "open"
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	var raw []apiIssue
	path := fmt.Sprintf("/repos/%s/%s/issues?state=%s&per_page=100",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.QueryEscape(state))
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ghissue.IssueSummary, 0, min(len(raw), limit))
	for _, it := range raw {
		if it.PullRequest != nil {
			continue
		}
		labels := make([]string, 0, len(it.Labels))
		for _, lb := range it.Labels {
			if lb.Name != "" {
				labels = append(labels, lb.Name)
			}
		}
		if q != "" {
			hay := strings.ToLower(fmt.Sprintf("#%d %s %s %s", it.Number, it.Title, it.User.Login, strings.Join(labels, " ")))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, ghissue.IssueSummary{
			Ref:       fmt.Sprintf("%s/%s#%d", parsed.Owner, parsed.Name, it.Number),
			Owner:     parsed.Owner,
			Repo:      parsed.Name,
			Number:    it.Number,
			Title:     it.Title,
			State:     it.State,
			URL:       it.HTMLURL,
			Author:    it.User.Login,
			Labels:    labels,
			UpdatedAt: it.UpdatedAt,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

type IssueCreateOptions struct {
	Title     string
	Body      string
	Labels    []string
	Assignees []string
	Milestone int
}

func (c *Client) CreateIssue(ctx context.Context, repoSlug, title, body string, labels []string) (ghissue.IssueSummary, error) {
	return c.CreateIssueWithOptions(ctx, repoSlug, IssueCreateOptions{
		Title:  title,
		Body:   body,
		Labels: labels,
	})
}

func (c *Client) CreateIssueWithOptions(ctx context.Context, repoSlug string, opts IssueCreateOptions) (ghissue.IssueSummary, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return ghissue.IssueSummary{}, err
	}
	path := fmt.Sprintf("/repos/%s/%s/issues", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	payload := map[string]any{
		"title": strings.TrimSpace(opts.Title),
		"body":  opts.Body,
	}
	if len(opts.Labels) > 0 {
		payload["labels"] = opts.Labels
	}
	if len(opts.Assignees) > 0 {
		payload["assignees"] = opts.Assignees
	}
	if opts.Milestone > 0 {
		payload["milestone"] = opts.Milestone
	}
	var it apiIssue
	if err := c.do(ctx, http.MethodPost, path, payload, &it); err != nil {
		var gerr *ghcli.Error
		if errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
			if _, hasAssignees := payload["assignees"]; hasAssignees {
				delete(payload, "assignees")
				err = c.do(ctx, http.MethodPost, path, payload, &it)
			}
			if err != nil && errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
				if _, hasMilestone := payload["milestone"]; hasMilestone {
					delete(payload, "milestone")
					err = c.do(ctx, http.MethodPost, path, payload, &it)
				}
			}
			if err != nil && errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
				if _, hasLabels := payload["labels"]; hasLabels {
					delete(payload, "labels")
					err = c.do(ctx, http.MethodPost, path, payload, &it)
				}
			}
		}
		if err != nil {
			return ghissue.IssueSummary{}, err
		}
	}
	outLabels := make([]string, 0, len(it.Labels))
	for _, lb := range it.Labels {
		if lb.Name != "" {
			outLabels = append(outLabels, lb.Name)
		}
	}
	return ghissue.IssueSummary{
		Ref:       fmt.Sprintf("%s/%s#%d", parsed.Owner, parsed.Name, it.Number),
		Owner:     parsed.Owner,
		Repo:      parsed.Name,
		Number:    it.Number,
		Title:     it.Title,
		State:     cmp.Or(it.State, "open"),
		URL:       it.HTMLURL,
		Author:    it.User.Login,
		Labels:    outLabels,
		UpdatedAt: it.UpdatedAt,
	}, nil
}

func (c *Client) CreateIssueComment(ctx context.Context, repoSlug string, number int, body string) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), number)
	return c.do(ctx, http.MethodPost, path, map[string]any{"body": body}, nil)
}

func (c *Client) CloseIssue(ctx context.Context, repoSlug string, number int) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), number)
	return c.do(ctx, http.MethodPatch, path, map[string]any{"state": "closed"}, nil)
}

func (c *Client) ReadIssue(ctx context.Context, ref string) (ghissue.Issue, error) {
	parsed, err := ghissue.ParseRef(ref)
	if err != nil {
		return ghissue.Issue{}, err
	}
	var it apiIssue
	base := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Repo), parsed.Number)
	if err := c.do(ctx, http.MethodGet, base, nil, &it); err != nil {
		return ghissue.Issue{}, err
	}
	if it.PullRequest != nil {
		return ghissue.Issue{}, &ghcli.Error{Kind: ghcli.KindPullRequest, Msg: fmt.Sprintf("pull requests are not supported (%q)", ref)}
	}
	labels := make([]string, 0, len(it.Labels))
	for _, lb := range it.Labels {
		if lb.Name != "" {
			labels = append(labels, lb.Name)
		}
	}
	var comments []ghissue.Comment
	var rawComments []apiComment
	if it.Comments > 0 {
		per := min(it.Comments, ghissue.MaxComments)
		if err := c.do(ctx, http.MethodGet, base+"/comments?per_page="+strconv.Itoa(per), nil, &rawComments); err == nil {
			for _, cm := range rawComments {
				comments = append(comments, ghissue.Comment{
					ID:        cm.ID,
					Author:    cm.User.Login,
					Body:      cm.Body,
					CreatedAt: cm.CreatedAt,
				})
			}
		}
	}
	return ghissue.Issue{
		Ref:           parsed.String(),
		URL:           it.HTMLURL,
		Repo:          parsed.Slug(),
		Number:        it.Number,
		Title:         it.Title,
		Body:          it.Body,
		State:         it.State,
		StateReason:   it.StateReason,
		Author:        it.User.Login,
		Labels:        labels,
		Comments:      comments,
		TotalComments: it.Comments,
		FetchedAt:     time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (c *Client) GetFileContent(ctx context.Context, repoSlug, filePath, ref string) ([]byte, bool, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, false, err
	}
	cleanPath := strings.TrimLeft(filePath, "/")
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), escapeFilePath(cleanPath))
	if strings.TrimSpace(ref) != "" {
		apiPath += "?ref=" + url.QueryEscape(strings.TrimSpace(ref))
	}
	var out apiContent
	if err := c.do(ctx, http.MethodGet, apiPath, nil, &out); err != nil {
		var gerr *ghcli.Error
		if errors.As(err, &gerr) && gerr.Kind == ghcli.KindNotFound {
			return nil, false, nil
		}
		return nil, false, err
	}
	if out.Encoding != "" && out.Encoding != "base64" {
		return nil, false, fmt.Errorf("unsupported github content encoding %q", out.Encoding)
	}
	cleanB64 := strings.ReplaceAll(strings.ReplaceAll(out.Content, "\n", ""), "\r", "")
	data, err := base64.StdEncoding.DecodeString(cleanB64)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (c *Client) PutFileContent(ctx context.Context, repoSlug, filePath, branch, message string, content []byte) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	cleanPath := strings.TrimLeft(filePath, "/")
	apiPath := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), escapeFilePath(cleanPath))
	payload := map[string]any{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(content),
	}
	if strings.TrimSpace(branch) != "" {
		payload["branch"] = strings.TrimSpace(branch)
	}
	return c.do(ctx, http.MethodPut, apiPath, payload, nil)
}

func escapeFilePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}
