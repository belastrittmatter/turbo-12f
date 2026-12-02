package ghapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
)

type Milestone struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	Description string `json:"description"`
	HTMLURL     string `json:"html_url"`
}

type BoardIssue struct {
	Number          int
	Ref             string
	Body            string
	Title           string
	State           string
	URL             string
	Labels          []string
	Assignees       []string
	Milestone       string
	MilestoneNumber int
	UpdatedAt       string
}

type IssueUpdateOptions struct {
	State     string
	Title     string
	Body      string
	Labels    []string
	Assignees []string
	Milestone int
}

type PullRequest struct {
	Number   int
	Title    string
	State    string
	Draft    bool
	Merged   bool
	MergedAt string
	URL      string
	Head     string
	Base     string
}

type PullRequestCreateOptions struct {
	Title string
	Body  string
	Head  string
	Base  string
	Draft bool
}

type apiBoardIssue struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	State       string     `json:"state"`
	HTMLURL     string     `json:"html_url"`
	UpdatedAt   string     `json:"updated_at"`
	Labels      []apiLabel `json:"labels"`
	Assignees   []apiUser  `json:"assignees"`
	Milestone   *Milestone `json:"milestone"`
	PullRequest *struct {
		URL string `json:"url"`
	} `json:"pull_request"`
}

type apiPullRequest struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Draft    bool   `json:"draft"`
	Merged   bool   `json:"merged"`
	MergedAt string `json:"merged_at"`
	HTMLURL  string `json:"html_url"`
	Head     struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (c *Client) EnsureMilestone(ctx context.Context, repoSlug, title, description string) (Milestone, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return Milestone{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Milestone{}, errors.New("milestone title is required")
	}
	basePath := fmt.Sprintf("/repos/%s/%s/milestones", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	var existing []Milestone
	if err := c.do(ctx, http.MethodGet, basePath+"?state=all&per_page=100", nil, &existing); err != nil {
		return Milestone{}, err
	}
	for _, m := range existing {
		if strings.EqualFold(strings.TrimSpace(m.Title), title) {
			return m, nil
		}
	}
	payload := map[string]any{"title": title}
	if strings.TrimSpace(description) != "" {
		payload["description"] = strings.TrimSpace(description)
	}
	var created Milestone
	if err := c.do(ctx, http.MethodPost, basePath, payload, &created); err != nil {
		return Milestone{}, err
	}
	return created, nil
}

func (c *Client) UpdateIssue(ctx context.Context, repoSlug string, number int, opts IssueUpdateOptions) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), number)
	payload := map[string]any{}
	if strings.TrimSpace(opts.State) != "" {
		payload["state"] = strings.TrimSpace(opts.State)
	}
	if strings.TrimSpace(opts.Title) != "" {
		payload["title"] = strings.TrimSpace(opts.Title)
	}
	if opts.Body != "" {
		payload["body"] = opts.Body
	}
	if opts.Labels != nil {
		payload["labels"] = opts.Labels
	}
	if len(opts.Assignees) > 0 {
		payload["assignees"] = opts.Assignees
	}
	if opts.Milestone > 0 {
		payload["milestone"] = opts.Milestone
	}
	if len(payload) == 0 {
		return nil
	}
	err = c.do(ctx, http.MethodPatch, path, payload, nil)
	if err == nil {
		return nil
	}
	var gerr *ghcli.Error
	if errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
		if _, has := payload["assignees"]; has {
			delete(payload, "assignees")
			if len(payload) > 0 {
				err = c.do(ctx, http.MethodPatch, path, payload, nil)
			}
		}
		if err != nil && errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
			if _, has := payload["milestone"]; has {
				delete(payload, "milestone")
				if len(payload) > 0 {
					err = c.do(ctx, http.MethodPatch, path, payload, nil)
				}
			}
		}
		if err != nil && errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
			if _, has := payload["labels"]; has {
				delete(payload, "labels")
				if len(payload) > 0 {
					err = c.do(ctx, http.MethodPatch, path, payload, nil)
				}
			}
		}
	}
	return err
}

func (c *Client) ListBoardIssues(ctx context.Context, repoSlug, state string) ([]BoardIssue, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	state = cmp.Or(strings.TrimSpace(state), "all")
	path := fmt.Sprintf("/repos/%s/%s/issues?state=%s&per_page=100",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.QueryEscape(state))
	var raw []apiBoardIssue
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]BoardIssue, 0, len(raw))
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
		assignees := make([]string, 0, len(it.Assignees))
		for _, a := range it.Assignees {
			if a.Login != "" {
				assignees = append(assignees, a.Login)
			}
		}
		var msTitle string
		var msNum int
		if it.Milestone != nil {
			msTitle = it.Milestone.Title
			msNum = it.Milestone.Number
		}
		out = append(out, BoardIssue{
			Number:          it.Number,
			Body:            it.Body,
			Ref:             fmt.Sprintf("%s/%s#%d", parsed.Owner, parsed.Name, it.Number),
			Title:           it.Title,
			State:           it.State,
			URL:             it.HTMLURL,
			Labels:          labels,
			Assignees:       assignees,
			Milestone:       msTitle,
			MilestoneNumber: msNum,
			UpdatedAt:       it.UpdatedAt,
		})
	}
	return out, nil
}

func (c *Client) ListPullRequests(ctx context.Context, repoSlug, state, head, base string) ([]PullRequest, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	state = cmp.Or(strings.TrimSpace(state), "all")
	path := fmt.Sprintf("/repos/%s/%s/pulls?state=%s&per_page=100",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.QueryEscape(state))
	if h := strings.TrimSpace(head); h != "" {
		if !strings.Contains(h, ":") {
			h = parsed.Owner + ":" + h
		}
		path += "&head=" + url.QueryEscape(h)
	}
	if b := strings.TrimSpace(base); b != "" {
		path += "&base=" + url.QueryEscape(b)
	}
	var raw []apiPullRequest
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]PullRequest, 0, len(raw))
	for _, pr := range raw {
		out = append(out, PullRequest{
			Number:   pr.Number,
			Title:    pr.Title,
			State:    pr.State,
			Draft:    pr.Draft,
			Merged:   pr.Merged || pr.MergedAt != "",
			MergedAt: pr.MergedAt,
			URL:      pr.HTMLURL,
			Head:     pr.Head.Ref,
			Base:     pr.Base.Ref,
		})
	}
	return out, nil
}

func (c *Client) CreatePullRequest(ctx context.Context, repoSlug string, opts PullRequestCreateOptions) (PullRequest, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return PullRequest{}, err
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	payload := map[string]any{
		"title": strings.TrimSpace(opts.Title),
		"body":  opts.Body,
		"head":  strings.TrimSpace(opts.Head),
		"base":  strings.TrimSpace(opts.Base),
	}
	if opts.Draft {
		payload["draft"] = true
	}
	var pr apiPullRequest
	if err := c.do(ctx, http.MethodPost, path, payload, &pr); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{
		Number:   pr.Number,
		Title:    pr.Title,
		State:    cmp.Or(pr.State, "open"),
		Draft:    pr.Draft,
		Merged:   pr.Merged || pr.MergedAt != "",
		MergedAt: pr.MergedAt,
		URL:      pr.HTMLURL,
		Head:     cmp.Or(pr.Head.Ref, strings.TrimSpace(opts.Head)),
		Base:     cmp.Or(pr.Base.Ref, strings.TrimSpace(opts.Base)),
	}, nil
}

func (c *Client) UpdatePullRequest(ctx context.Context, repoSlug string, number int, title, body, state string) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	payload := map[string]any{}
	if strings.TrimSpace(title) != "" {
		payload["title"] = strings.TrimSpace(title)
	}
	if body != "" {
		payload["body"] = body
	}
	if strings.TrimSpace(state) != "" {
		payload["state"] = strings.TrimSpace(state)
	}
	if len(payload) == 0 {
		return nil
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), number)
	return c.do(ctx, http.MethodPatch, path, payload, nil)
}
