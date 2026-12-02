package board

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type GitHub interface {
	CreateIssue(ctx context.Context, repo string, in IssueInput) (GHIssue, error)
	UpdateIssue(ctx context.Context, repo string, number int, in IssueInput) (GHIssue, error)
	ListChanged(ctx context.Context, repo string, q ListQuery) (ListPage, error)
	PullRequest(ctx context.Context, repo string, number int) (GHPull, error)
	Checks(ctx context.Context, repo, sha string) (GHChecks, error)
	PullComments(ctx context.Context, repo string, number int, since time.Time) ([]GHComment, error)
	CommentIssue(ctx context.Context, repo string, number int, body string) error
}

type IssueInput struct {
	Title     string
	Body      string
	Labels    []string
	Assignees []string
	State     string
}

type GHIssue struct {
	Number    int
	NodeID    string
	Title     string
	Body      string
	State     string
	Labels    []string
	Assignees []string
	URL       string
	UpdatedAt time.Time
}

// ListQuery pages through changed issues. ETag is only valid for the same Since and page 1.
type ListQuery struct {
	Since time.Time
	ETag  string
	Page  int
}

type ListPage struct {
	Issues      []GHIssue
	NotModified bool
	ETag        string
	NextPage    int
	Rate        Rate
}

type Rate struct {
	Known     bool
	Remaining int
	Reset     time.Time
}

type RateLimitError struct {
	RetryAfter time.Time
	Msg        string
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("github rate limit: %s (retry after %s)", e.Msg, e.RetryAfter.UTC().Format(time.RFC3339))
}

type GHPull struct {
	Number  int
	URL     string
	State   string
	Merged  bool
	Draft   bool
	HeadSHA string
}

type GHCheck struct {
	Name  string
	State string
	URL   string
}

type GHChecks struct {
	Checks []GHCheck
}

func (c GHChecks) Counts() (passed, total int) {
	for _, k := range c.Checks {
		total++
		if k.State == "passed" {
			passed++
		}
	}
	return passed, total
}

func (c GHChecks) Failed() []GHCheck {
	var out []GHCheck
	for _, k := range c.Checks {
		if k.State == "failed" {
			out = append(out, k)
		}
	}
	return out
}

type GHComment struct {
	ID     int64
	Author string
	Body   string
	URL    string
	Path   string
	At     time.Time
}

type HTTPGitHub struct {
	Token   func(ctx context.Context) (string, error)
	BaseURL string
	Client  *http.Client
}

func EnvToken(ctx context.Context) (string, error) {
	for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v, nil
		}
	}
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return "", errors.New("GitHub is not connected: set GITHUB_TOKEN, or sign in with `gh auth login`")
	}
	if tok := strings.TrimSpace(string(out)); tok != "" {
		return tok, nil
	}
	return "", errors.New("GitHub is not connected: set GITHUB_TOKEN, or sign in with `gh auth login`")
}

func NewHTTPGitHub() *HTTPGitHub { return &HTTPGitHub{Token: EnvToken} }

func (g *HTTPGitHub) base() string {
	if b := strings.TrimRight(strings.TrimSpace(g.BaseURL), "/"); b != "" {
		return b
	}
	return "https://api.github.com"
}

func (g *HTTPGitHub) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (g *HTTPGitHub) do(ctx context.Context, method, path string, in any, etag string) (response, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return response{}, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.base()+path, body)
	if err != nil {
		return response{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "turbo-12f-board")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if g.Token != nil {
		tok, err := g.Token(ctx)
		if err != nil {
			return response{}, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := g.client().Do(req)
	if err != nil {
		return response{}, fmt.Errorf("github: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return response{}, fmt.Errorf("github: %w", err)
	}
	out := response{status: resp.StatusCode, header: resp.Header, body: raw}
	if resp.StatusCode == http.StatusNotModified || resp.StatusCode < 400 {
		return out, nil
	}
	return out, apiError(out)
}

type StatusError struct {
	Status int
	Msg    string
}

func (e *StatusError) Error() string { return fmt.Sprintf("github: HTTP %d: %s", e.Status, e.Msg) }

func apiError(r response) error {
	var b struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(r.body, &b)
	msg := strings.TrimSpace(b.Message)
	if msg == "" {
		msg = http.StatusText(r.status)
	}
	limited := r.status == http.StatusTooManyRequests ||
		(r.status == http.StatusForbidden && (r.header.Get("X-RateLimit-Remaining") == "0" || r.header.Get("Retry-After") != "" || strings.Contains(strings.ToLower(msg), "rate limit")))
	if limited {
		return &RateLimitError{RetryAfter: retryAfter(r.header), Msg: msg}
	}
	return &StatusError{Status: r.status, Msg: msg}
}

func retryAfter(h http.Header) time.Time {
	if v := h.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil {
			return time.Now().Add(time.Duration(secs) * time.Second)
		}
	}
	if v := h.Get("X-RateLimit-Reset"); v != "" {
		if unix, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.Unix(unix, 0)
		}
	}
	return time.Now().Add(time.Minute)
}

func rateOf(h http.Header) Rate {
	rem, err1 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	reset, err2 := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err1 != nil || err2 != nil {
		return Rate{}
	}
	return Rate{Known: true, Remaining: rem, Reset: time.Unix(reset, 0)}
}

func repoPath(repo string) (string, error) {
	owner, name, ok := strings.Cut(strings.TrimSpace(repo), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", invalid("repository %q is not owner/name", repo)
	}
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name), nil
}

type apiIssue struct {
	Number    int    `json:"number"`
	NodeID    string `json:"node_id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	State     string `json:"state"`
	HTMLURL   string `json:"html_url"`
	UpdatedAt string `json:"updated_at"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	PullRequest *struct{} `json:"pull_request"`
}

func (a apiIssue) issue() GHIssue {
	g := GHIssue{Number: a.Number, NodeID: a.NodeID, Title: a.Title, Body: a.Body, State: a.State, URL: a.HTMLURL, Labels: []string{}, Assignees: []string{}}
	g.UpdatedAt, _ = time.Parse(time.RFC3339, a.UpdatedAt)
	for _, l := range a.Labels {
		g.Labels = append(g.Labels, l.Name)
	}
	for _, u := range a.Assignees {
		g.Assignees = append(g.Assignees, u.Login)
	}
	return g
}

func issuePayload(in IssueInput, create bool) map[string]any {
	p := map[string]any{"title": in.Title, "body": in.Body}
	if in.Labels != nil {
		p["labels"] = in.Labels
	}
	if in.Assignees != nil {
		p["assignees"] = in.Assignees
	}
	if !create && in.State != "" {
		p["state"] = in.State
	}
	return p
}

func isInvalid(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusUnprocessableEntity
}

func (g *HTTPGitHub) send(ctx context.Context, method, path string, in IssueInput, create bool) (GHIssue, error) {
	payload := issuePayload(in, create)
	var last error
	for _, drop := range []string{"", "assignees", "labels"} {
		if drop != "" {
			if _, has := payload[drop]; !has {
				continue
			}
			delete(payload, drop)
		}
		r, err := g.do(ctx, method, path, payload, "")
		if err == nil {
			var a apiIssue
			if err := json.Unmarshal(r.body, &a); err != nil {
				return GHIssue{}, fmt.Errorf("github: %w", err)
			}
			return a.issue(), nil
		}
		last = err
		if !isInvalid(err) {
			break
		}
	}
	return GHIssue{}, last
}

func (g *HTTPGitHub) CreateIssue(ctx context.Context, repo string, in IssueInput) (GHIssue, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return GHIssue{}, err
	}
	return g.send(ctx, http.MethodPost, rp+"/issues", in, true)
}

func (g *HTTPGitHub) CommentIssue(ctx context.Context, repo string, number int, body string) error {
	rp, err := repoPath(repo)
	if err != nil {
		return err
	}
	_, err = g.do(ctx, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", rp, number), map[string]string{"body": body}, "")
	return err
}

func (g *HTTPGitHub) UpdateIssue(ctx context.Context, repo string, number int, in IssueInput) (GHIssue, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return GHIssue{}, err
	}
	return g.send(ctx, http.MethodPatch, fmt.Sprintf("%s/issues/%d", rp, number), in, false)
}

func (g *HTTPGitHub) ListChanged(ctx context.Context, repo string, q ListQuery) (ListPage, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return ListPage{}, err
	}
	page := max(q.Page, 1)
	v := url.Values{"state": {"all"}, "sort": {"updated"}, "direction": {"asc"}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}
	if !q.Since.IsZero() {
		v.Set("since", q.Since.UTC().Format(time.RFC3339))
	}
	etag := ""
	if page == 1 {
		etag = q.ETag
	}
	r, err := g.do(ctx, http.MethodGet, rp+"/issues?"+v.Encode(), nil, etag)
	if err != nil {
		return ListPage{}, err
	}
	out := ListPage{Rate: rateOf(r.header), ETag: r.header.Get("ETag")}
	if r.status == http.StatusNotModified {
		out.NotModified = true
		return out, nil
	}
	var raw []apiIssue
	if err := json.Unmarshal(r.body, &raw); err != nil {
		return ListPage{}, fmt.Errorf("github: %w", err)
	}
	for _, a := range raw {
		if a.PullRequest == nil {
			out.Issues = append(out.Issues, a.issue())
		}
	}
	if strings.Contains(r.header.Get("Link"), `rel="next"`) {
		out.NextPage = page + 1
	}
	return out, nil
}

func (g *HTTPGitHub) PullRequest(ctx context.Context, repo string, number int) (GHPull, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return GHPull{}, err
	}
	r, err := g.do(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", rp, number), nil, "")
	if err != nil {
		return GHPull{}, err
	}
	var a struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		State   string `json:"state"`
		Merged  bool   `json:"merged"`
		Draft   bool   `json:"draft"`
		Head    struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.Unmarshal(r.body, &a); err != nil {
		return GHPull{}, fmt.Errorf("github: %w", err)
	}
	return GHPull{Number: a.Number, URL: a.HTMLURL, State: a.State, Merged: a.Merged, Draft: a.Draft, HeadSHA: a.Head.SHA}, nil
}

func (g *HTTPGitHub) Checks(ctx context.Context, repo, sha string) (GHChecks, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return GHChecks{}, err
	}
	var out GHChecks
	r, err := g.do(ctx, http.MethodGet, fmt.Sprintf("%s/commits/%s/check-runs?per_page=100", rp, url.PathEscape(sha)), nil, "")
	if err != nil {
		return GHChecks{}, err
	}
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(r.body, &runs); err != nil {
		return GHChecks{}, fmt.Errorf("github: %w", err)
	}
	for _, c := range runs.CheckRuns {
		state := "pending"
		if c.Status == "completed" {
			switch c.Conclusion {
			case "success", "neutral", "skipped":
				state = "passed"
			default:
				state = "failed"
			}
		}
		out.Checks = append(out.Checks, GHCheck{Name: c.Name, State: state, URL: c.HTMLURL})
	}
	r, err = g.do(ctx, http.MethodGet, fmt.Sprintf("%s/commits/%s/status?per_page=100", rp, url.PathEscape(sha)), nil, "")
	if err != nil {
		return GHChecks{}, err
	}
	var st struct {
		Statuses []struct {
			Context   string `json:"context"`
			State     string `json:"state"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	if err := json.Unmarshal(r.body, &st); err != nil {
		return GHChecks{}, fmt.Errorf("github: %w", err)
	}
	for _, s := range st.Statuses {
		state := "pending"
		switch s.State {
		case "success":
			state = "passed"
		case "failure", "error":
			state = "failed"
		}
		out.Checks = append(out.Checks, GHCheck{Name: s.Context, State: state, URL: s.TargetURL})
	}
	return out, nil
}

func (g *HTTPGitHub) PullComments(ctx context.Context, repo string, number int, since time.Time) ([]GHComment, error) {
	rp, err := repoPath(repo)
	if err != nil {
		return nil, err
	}
	q := "?per_page=100"
	if !since.IsZero() {
		q += "&since=" + url.QueryEscape(since.UTC().Format(time.RFC3339))
	}
	var out []GHComment
	for _, path := range []string{fmt.Sprintf("%s/pulls/%d/comments%s", rp, number, q), fmt.Sprintf("%s/issues/%d/comments%s", rp, number, q)} {
		r, err := g.do(ctx, http.MethodGet, path, nil, "")
		if err != nil {
			return nil, err
		}
		var raw []struct {
			ID      int64  `json:"id"`
			Body    string `json:"body"`
			HTMLURL string `json:"html_url"`
			Path    string `json:"path"`
			Created string `json:"created_at"`
			User    struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"user"`
		}
		if err := json.Unmarshal(r.body, &raw); err != nil {
			return nil, fmt.Errorf("github: %w", err)
		}
		for _, c := range raw {
			if c.User.Type == "Bot" || strings.Contains(c.Body, markerPrefix) {
				continue
			}
			at, _ := time.Parse(time.RFC3339, c.Created)
			if !since.IsZero() && !at.After(since) {
				continue
			}
			out = append(out, GHComment{ID: c.ID, Author: c.User.Login, Body: c.Body, URL: c.HTMLURL, Path: c.Path, At: at})
		}
	}
	return out, nil
}
