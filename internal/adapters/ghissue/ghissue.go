package ghissue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
)

const (
	DefaultMaxIssues = 5
	MaxIssuesCap     = 20
	MaxIssuesEnv     = "T12_MAX_ISSUE_INPUTS"
	MaxComments      = 30
	MaxTotalBytes    = 64 * 1024
	perPage          = 100
	maxPages         = 10
	fetchTimeout     = 30 * time.Second
)

type ErrorKind = ghcli.ErrorKind

const (
	KindInvalid     = ghcli.KindInvalid
	KindPullRequest = ghcli.KindPullRequest
	KindAuth        = ghcli.KindAuth
	KindNotFound    = ghcli.KindNotFound
	KindRateLimit   = ghcli.KindRateLimit
	KindForbidden   = ghcli.KindForbidden
	KindUnavailable = ghcli.KindUnavailable
)

type Error = ghcli.Error

type Ref struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

func (r Ref) Slug() string    { return r.Owner + "/" + r.Repo }
func (r Ref) String() string  { return fmt.Sprintf("%s/%s#%d", r.Owner, r.Repo, r.Number) }
func (r Ref) HTMLURL() string { return fmt.Sprintf("https://github.com/%s/%s/issues/%d", r.Owner, r.Repo, r.Number) }

type Comment struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at,omitempty"`
}

type Issue struct {
	Ref              string    `json:"ref"`
	URL              string    `json:"url"`
	Repo             string    `json:"repo"`
	Number           int       `json:"number"`
	Title            string    `json:"title"`
	Body             string    `json:"body"`
	State            string    `json:"state"`
	StateReason      string    `json:"state_reason,omitempty"`
	Author           string    `json:"author"`
	Labels           []string  `json:"labels,omitempty"`
	Comments         []Comment `json:"comments,omitempty"`
	TotalComments    int       `json:"total_comments"`
	Truncated        bool      `json:"truncated,omitempty"`
	TruncationReason string    `json:"truncation_reason,omitempty"`
	FetchedAt        string    `json:"fetched_at,omitempty"`
}

type RunFunc = ghcli.RunFunc

type IssueSummary struct {
	Ref       string   `json:"ref"`
	Owner     string   `json:"owner"`
	Repo      string   `json:"repo"`
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	URL       string   `json:"url"`
	Author    string   `json:"author,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

func MaxIssues(override int) int {
	if override > 0 {
		return min(override, MaxIssuesCap)
	}
	if raw := strings.TrimSpace(os.Getenv(MaxIssuesEnv)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return min(n, MaxIssuesCap)
		}
	}
	return DefaultMaxIssues
}

var ErrTooManyIssues = errors.New("too many GitHub issues")

func ValidateCount(count, maxAllowed int) error {
	if maxAllowed <= 0 {
		maxAllowed = MaxIssues(0)
	}
	if count > maxAllowed {
		return &Error{Kind: KindInvalid, Msg: fmt.Sprintf("too many GitHub issues (%d); maximum allowed is %d", count, maxAllowed), Err: ErrTooManyIssues}
	}
	return nil
}

func parseAndDedupe[In any, Out any](
	items []In,
	defaultRepo string,
	maxAllowed int,
	rawOf func(In) (raw string, skip bool, err error),
	apply func(In, Ref) Out,
) ([]Out, error) {
	out := make([]Out, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		raw, skip, err := rawOf(item)
		if err != nil {
			return nil, err
		}
		if skip {
			continue
		}
		ref, err := ParseRefInRepo(raw, defaultRepo)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(ref.String())
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, apply(item, ref))
	}
	if err := ValidateCount(len(out), maxAllowed); err != nil {
		return nil, err
	}
	return out, nil
}

func ParseRefs(raws []string, defaultRepo string, maxAllowed int) ([]Ref, error) {
	return parseAndDedupe(
		raws,
		defaultRepo,
		maxAllowed,
		func(raw string) (string, bool, error) {
			if strings.TrimSpace(raw) == "" {
				return "", true, nil
			}
			return raw, false, nil
		},
		func(_ string, ref Ref) Ref { return ref },
	)
}

func NormalizeIssues(raw []Issue, defaultRepo string, maxAllowed int) ([]Issue, error) {
	return parseAndDedupe(
		raw,
		defaultRepo,
		maxAllowed,
		func(iss Issue) (string, bool, error) {
			ref := strings.TrimSpace(iss.Ref)
			if ref == "" {
				ref = strings.TrimSpace(iss.URL)
			}
			if ref == "" {
				return "", false, &Error{Kind: KindInvalid, Msg: "issue input is missing a reference"}
			}
			return ref, false, nil
		},
		func(iss Issue, ref Ref) Issue {
			iss.Ref = ref.String()
			iss.Repo = ref.Slug()
			iss.Number = ref.Number
			if iss.URL == "" {
				iss.URL = ref.HTMLURL()
			}
			if iss.State == "" {
				iss.State = "open"
			}
			return iss
		},
	)
}

var (
	positiveInt = regexp.MustCompile(`^[1-9][0-9]*$`)
	shortRefRe  = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)#([1-9][0-9]*)$`)
)

func validPart(s string) bool {
	return ghcli.ValidNamePart(s)
}

func isPullURLParts(parts []string) bool {
	return len(parts) >= 3 && (parts[2] == "pull" || parts[2] == "pulls") && validPart(parts[0]) && validPart(parts[1])
}

func isPullHTMLURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return isPullURLParts(strings.Split(strings.Trim(u.Path, "/"), "/"))
}

func ParseRef(raw string) (Ref, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Ref{}, &Error{Kind: KindInvalid, Msg: "GitHub issue reference is empty; pass owner/repo#N or https://github.com/owner/repo/issues/N"}
	}
	if m := shortRefRe.FindStringSubmatch(s); m != nil {
		if !validPart(m[1]) || !validPart(m[2]) {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository in %q; expected owner/repo#N", raw)}
		}
		n, err := strconv.Atoi(m[3])
		if err != nil || n <= 0 {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub issue number in %q", raw)}
		}
		return Ref{Owner: m[1], Repo: m[2], Number: n}, nil
	}
	if strings.Contains(s, "://") || strings.HasPrefix(strings.ToLower(s), "github.com/") || strings.HasPrefix(strings.ToLower(s), "www.github.com/") {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.User != nil {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub issue URL %q; expected https://github.com/owner/repo/issues/N", raw)}
		}
		host := strings.ToLower(u.Host)
		if host != "github.com" && host != "www.github.com" {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("unsupported host %q; only https://github.com/owner/repo/issues/N is supported", u.Host)}
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if isPullURLParts(parts) {
			return Ref{}, &Error{Kind: KindPullRequest, Msg: fmt.Sprintf("pull requests are not supported (%q); pass a GitHub issue URL or owner/repo#N", raw)}
		}
		if len(parts) != 4 || parts[2] != "issues" || !validPart(parts[0]) || !validPart(parts[1]) || !positiveInt.MatchString(parts[3]) {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub issue URL %q; expected https://github.com/owner/repo/issues/N", raw)}
		}
		n, err := strconv.Atoi(parts[3])
		if err != nil || n <= 0 {
			return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub issue number in %q", raw)}
		}
		return Ref{Owner: parts[0], Repo: parts[1], Number: n}, nil
	}
	return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub issue reference %q; expected owner/repo#N or https://github.com/owner/repo/issues/N", raw)}
}

func ParseRefInRepo(raw, defaultRepo string) (Ref, error) {
	s := strings.TrimSpace(raw)
	targetRepo := strings.TrimSpace(defaultRepo)
	if targetRepo != "" {
		numCandidate := strings.TrimPrefix(s, "#")
		if positiveInt.MatchString(numCandidate) {
			parts := strings.Split(targetRepo, "/")
			if len(parts) != 2 || !validPart(parts[0]) || !validPart(parts[1]) {
				return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid repository %q", defaultRepo)}
			}
			s = parts[0] + "/" + parts[1] + "#" + numCandidate
		}
	}
	ref, err := ParseRef(s)
	if err != nil {
		return Ref{}, err
	}
	if targetRepo != "" && !strings.EqualFold(ref.Slug(), targetRepo) {
		return Ref{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("issue %s belongs to %s, not selected repository %s", ref.String(), ref.Slug(), targetRepo)}
	}
	return ref, nil
}

func OSRun(ctx context.Context, args ...string) (string, string, error) {
	return ghcli.Run(ctx, fetchTimeout, args...)
}

func Read(raw string) (Issue, error) {
	return ReadWith(context.Background(), OSRun, time.Now, raw)
}

type rawUser struct {
	Login string `json:"login"`
}

type rawLabel struct {
	Name string `json:"name"`
}

type rawIssue struct {
	Number      int             `json:"number"`
	HTMLURL     string          `json:"html_url"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	State       string          `json:"state"`
	StateReason string          `json:"state_reason"`
	User        rawUser         `json:"user"`
	Labels      []rawLabel      `json:"labels"`
	Comments    *int            `json:"comments"`
	UpdatedAt   string          `json:"updated_at"`
	PullRequest json.RawMessage `json:"pull_request"`
}

func ListIssues(repoSlug, state, query string, limit int) ([]IssueSummary, error) {
	return ListIssuesWith(context.Background(), OSRun, repoSlug, state, query, limit)
}

func ListIssuesWith(ctx context.Context, run RunFunc, repoSlug, state, query string, limit int) ([]IssueSummary, error) {
	parts := strings.Split(strings.TrimSpace(repoSlug), "/")
	if len(parts) != 2 || !validPart(parts[0]) || !validPart(parts[1]) {
		return nil, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository %q; expected owner/repo", repoSlug)}
	}
	owner, repo := parts[0], parts[1]
	state = strings.ToLower(strings.TrimSpace(state))
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" && state != "all" {
		return nil, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid issue state %q; expected open, closed, or all", state)}
	}
	if limit <= 0 || limit > perPage {
		limit = perPage
	}
	if run == nil {
		run = OSRun
	}
	const maxIssuePages = 3
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]IssueSummary, 0, limit)
	for page := 1; page <= maxIssuePages && len(out) < limit; page++ {
		path := fmt.Sprintf("repos/%s/%s/issues?state=%s&per_page=%d&sort=updated&direction=desc&page=%d", owner, repo, url.QueryEscape(state), perPage, page)
		stdout, stderr, err := run(ctx, "api", "-H", "Accept: application/vnd.github+json", path)
		if err != nil {
			return nil, classifyError(Ref{Owner: owner, Repo: repo}, stdout, stderr, err)
		}
		var raw []rawIssue
		if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
			return nil, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode GitHub issues for %s/%s: %v", owner, repo, err), Err: err}
		}
		for _, ri := range raw {
			prRaw := bytes.TrimSpace(ri.PullRequest)
			if (len(prRaw) > 0 && string(prRaw) != "null") || isPullHTMLURL(ri.HTMLURL) {
				continue
			}
			if ri.Number <= 0 {
				continue
			}
			ref := Ref{Owner: owner, Repo: repo, Number: ri.Number}
			issueURL := ref.HTMLURL()
			if strings.HasPrefix(ri.HTMLURL, "https://github.com/") || strings.HasPrefix(ri.HTMLURL, "https://www.github.com/") {
				issueURL = ri.HTMLURL
			}
			labels := make([]string, 0, len(ri.Labels))
			for _, lb := range ri.Labels {
				if name := strings.TrimSpace(lb.Name); name != "" {
					labels = append(labels, name)
				}
			}
			st := strings.ToLower(strings.TrimSpace(ri.State))
			if st == "" {
				st = "open"
			}
			summary := IssueSummary{
				Ref:       ref.String(),
				Owner:     owner,
				Repo:      repo,
				Number:    ri.Number,
				Title:     strings.TrimSpace(ri.Title),
				State:     st,
				URL:       issueURL,
				Author:    strings.TrimSpace(ri.User.Login),
				Labels:    labels,
				UpdatedAt: strings.TrimSpace(ri.UpdatedAt),
			}
			if q != "" {
				haystack := strings.ToLower(fmt.Sprintf("%d #%d %s %s %s", summary.Number, summary.Number, summary.Title, strings.Join(summary.Labels, " "), summary.Author))
				if !strings.Contains(haystack, q) {
					continue
				}
			}
			out = append(out, summary)
			if len(out) >= limit {
				break
			}
		}
		if len(raw) < perPage {
			break
		}
	}
	return out, nil
}

type rawComment struct {
	ID        int64   `json:"id"`
	User      rawUser `json:"user"`
	Body      string  `json:"body"`
	CreatedAt string  `json:"created_at"`
}

func ReadWith(ctx context.Context, run RunFunc, now func() time.Time, raw string) (Issue, error) {
	ref, err := ParseRef(raw)
	if err != nil {
		return Issue{}, err
	}
	if run == nil {
		run = OSRun
	}
	if now == nil {
		now = time.Now
	}

	issuePath := fmt.Sprintf("repos/%s/%s/issues/%d", ref.Owner, ref.Repo, ref.Number)
	stdout, stderr, err := run(ctx, "api", "-H", "Accept: application/vnd.github+json", issuePath)
	if err != nil {
		return Issue{}, classifyError(ref, stdout, stderr, err)
	}
	var ri rawIssue
	if err := json.Unmarshal([]byte(stdout), &ri); err != nil {
		return Issue{}, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode GitHub issue %s: %v", ref, err), Err: err}
	}
	prRaw := bytes.TrimSpace(ri.PullRequest)
	if (len(prRaw) > 0 && string(prRaw) != "null") || isPullHTMLURL(ri.HTMLURL) {
		return Issue{}, &Error{Kind: KindPullRequest, Msg: fmt.Sprintf("%s is a pull request, not an issue; pass an issue reference instead", ref)}
	}

	url := ref.HTMLURL()
	if strings.HasPrefix(ri.HTMLURL, "https://github.com/") || strings.HasPrefix(ri.HTMLURL, "https://www.github.com/") {
		url = ri.HTMLURL
	}
	labels := make([]string, 0, len(ri.Labels))
	for _, lb := range ri.Labels {
		if name := strings.TrimSpace(lb.Name); name != "" {
			labels = append(labels, name)
		}
	}
	state := strings.ToLower(strings.TrimSpace(ri.State))
	if state == "" {
		state = "open"
	}

	issue := Issue{
		Ref:         ref.String(),
		URL:         url,
		Repo:        ref.Slug(),
		Number:      ref.Number,
		Title:       strings.TrimSpace(ri.Title),
		Body:        normalizeText(ri.Body),
		State:       state,
		StateReason: strings.TrimSpace(ri.StateReason),
		Author:      strings.TrimSpace(ri.User.Login),
		Labels:      labels,
		FetchedAt:   now().UTC().Format(time.RFC3339),
	}
	if issue.Title == "" {
		issue.Title = ref.String()
	} else if len(issue.Title) > 512 {
		issue.Title = truncateMarkdown(issue.Title, 512)
	}

	if ri.Comments == nil || *ri.Comments > 0 {
		startPage := 1
		if ri.Comments != nil && *ri.Comments > MaxComments {
			startPage = max(1, (*ri.Comments-MaxComments-1)/perPage+1)
		}
		var fetched []Comment
		pagesRead := 0
		hasMore := false
		for page := startPage; page < startPage+maxPages; page++ {
			commentsPath := fmt.Sprintf("repos/%s/%s/issues/%d/comments?per_page=%d&page=%d", ref.Owner, ref.Repo, ref.Number, perPage, page)
			cOut, cErrOut, cErr := run(ctx, "api", "-H", "Accept: application/vnd.github+json", commentsPath)
			if cErr != nil {
				return Issue{}, classifyError(ref, cOut, cErrOut, cErr)
			}
			var batch []rawComment
			if err := json.Unmarshal([]byte(cOut), &batch); err != nil {
				return Issue{}, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode comments for %s: %v", ref, err), Err: err}
			}
			pagesRead++
			for _, rc := range batch {
				fetched = append(fetched, Comment{
					ID:        rc.ID,
					Author:    strings.TrimSpace(rc.User.Login),
					Body:      normalizeText(rc.Body),
					CreatedAt: strings.TrimSpace(rc.CreatedAt),
				})
			}
			if len(batch) < perPage {
				break
			}
			if pagesRead == maxPages {
				hasMore = true
			}
		}
		total := (startPage-1)*perPage + len(fetched)
		if ri.Comments != nil && *ri.Comments > total {
			total = *ri.Comments
		}
		issue.TotalComments = total
		if len(fetched) > MaxComments {
			fetched = fetched[len(fetched)-MaxComments:]
			issue.Truncated = true
		}
		if startPage > 1 || hasMore || total > len(fetched) {
			issue.Truncated = true
		}
		issue.Comments = fetched
	}

	applyBounds(&issue)
	return issue, nil
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func errorTarget(ref Ref) string {
	if ref.Number > 0 {
		return "GitHub issue " + ref.String()
	}
	return "GitHub repository " + ref.Slug()
}

func classifyError(ref Ref, stdout, stderr string, err error) error {
	target := errorTarget(ref)
	return ghcli.ClassifyError(ghcli.ClassifySpec{
		Target:          target,
		TimeoutAction:   "reading " + target,
		RateLimitAction: "reading " + target,
		NotFoundPattern: "could not resolve to an issue",
		NotFoundMessage: fmt.Sprintf("%s was not found or belongs to an inaccessible private repository (check the reference and `gh auth status`)", target),
		DefaultAction:   "could not read " + target,
	}, stdout, stderr, err)
}

func applyBounds(issue *Issue) {
	applyBoundsWithLimit(issue, MaxTotalBytes)
}

func applyBoundsWithLimit(issue *Issue, maxBytes int) {
	if maxBytes <= 0 {
		maxBytes = MaxTotalBytes
	}
	headerLen := len(formatHeader(*issue))
	reserve := min(512, maxBytes/4)
	minBody := min(256, max(64, maxBytes/8))
	budget := max(minBody, maxBytes-headerLen-reserve)

	totalComments := max(issue.TotalComments, len(issue.Comments))
	limitDesc := "the 64 KiB limit"
	limitShort := "64 KiB"
	if maxBytes < MaxTotalBytes {
		limitDesc = "the shared 64 KiB limit"
		limitShort = "shared 64 KiB"
	}

	if issue.Truncated && issue.TruncationReason == "" {
		issue.TruncationReason = fmt.Sprintf("showing latest %d of %d comments (older comments omitted; limited to %d comments)", len(issue.Comments), totalComments, MaxComments)
	}

	if len(issue.Body) > budget {
		issue.Body = truncateMarkdown(issue.Body, budget)
		issue.Comments = nil
		issue.Truncated = true
		if totalComments > 0 {
			issue.TruncationReason = fmt.Sprintf("issue body truncated and %d comment(s) omitted to stay within %s", totalComments, limitDesc)
		} else {
			issue.TruncationReason = fmt.Sprintf("issue body truncated to stay within %s", limitDesc)
		}
		return
	}

	remaining := budget - len(issue.Body)
	if len(issue.Comments) == 0 {
		return
	}

	kept := make([]Comment, 0, len(issue.Comments))
	droppedBySize := false
	for i := len(issue.Comments) - 1; i >= 0; i-- {
		c := issue.Comments[i]
		cost := len(formatComment(c)) + 2
		if cost <= remaining {
			kept = append(kept, c)
			remaining -= cost
			continue
		}
		if len(kept) == 0 && remaining > 128 {
			prefix := formatCommentHeader(c)
			if avail := remaining - len(prefix) - 32; avail > 64 {
				c.Body = truncateMarkdown(c.Body, avail) + "\n\n[comment truncated]"
				kept = append(kept, c)
				droppedBySize = true
			}
		} else {
			droppedBySize = true
		}
		break
	}

	for l, r := 0, len(kept)-1; l < r; l, r = l+1, r-1 {
		kept[l], kept[r] = kept[r], kept[l]
	}

	if droppedBySize || len(kept) < len(issue.Comments) {
		issue.Truncated = true
		if len(kept) == 0 {
			issue.TruncationReason = fmt.Sprintf("%d comment(s) omitted to stay within %s", totalComments, limitDesc)
		} else {
			issue.TruncationReason = fmt.Sprintf("showing latest %d of %d comments (older comments omitted; limited to %d comments and %s)", len(kept), totalComments, MaxComments, limitShort)
		}
	}
	issue.Comments = kept
}

func truncateMarkdown(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	// Reserve 4 bytes so an unclosed code fence can be closed without crossing maxBytes.
	limit := max(0, maxBytes-4)
	end := 0
	for i := range s {
		if i > limit {
			break
		}
		end = i
	}
	if end == 0 && len(s) > 0 {
		_, size := utf8.DecodeRuneInString(s)
		if size <= limit {
			end = size
		}
	}
	cut := strings.TrimRight(s[:end], " \t\n")
	if unclosedFence(cut) {
		cut += "\n```"
	}
	return cut
}

func unclosedFence(s string) bool {
	inFence := false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
	}
	return inFence
}

func formatHeader(issue Issue) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From GitHub issue [%s](%s): %s\n\n", issue.Ref, issue.URL, issue.Title)
	if issue.Author != "" {
		fmt.Fprintf(&b, "- Author: @%s\n", issue.Author)
	}
	if strings.EqualFold(issue.State, "closed") {
		reason := ""
		if issue.StateReason != "" {
			reason = " (" + issue.StateReason + ")"
		}
		fmt.Fprintf(&b, "- State: closed%s (note: this GitHub issue is already closed; treat it as historical context or work to revisit/reproduce)\n", reason)
	} else {
		fmt.Fprintf(&b, "- State: %s\n", issue.State)
	}
	if len(issue.Labels) > 0 {
		fmt.Fprintf(&b, "- Labels: %s\n", strings.Join(issue.Labels, ", "))
	}
	return b.String()
}

func formatCommentHeader(c Comment) string {
	author := c.Author
	if author == "" {
		author = "unknown"
	}
	if c.CreatedAt != "" {
		return fmt.Sprintf("**@%s** (%s):\n", author, c.CreatedAt)
	}
	return fmt.Sprintf("**@%s**:\n", author)
}

func formatComment(c Comment) string {
	return formatCommentHeader(c) + c.Body
}

func (i Issue) FormatInput(extraText string) string {
	var b strings.Builder
	b.WriteString(formatHeader(i))
	b.WriteString("\n### Description\n\n")
	if strings.TrimSpace(i.Body) == "" {
		b.WriteString("(No issue description provided.)\n")
	} else {
		b.WriteString(i.Body)
		b.WriteString("\n")
	}
	if len(i.Comments) > 0 {
		if i.Truncated && i.TruncationReason != "" {
			fmt.Fprintf(&b, "\n### Discussion comments (%s)\n\n", i.TruncationReason)
		} else {
			fmt.Fprintf(&b, "\n### Discussion comments (%d)\n\n", len(i.Comments))
		}
		for idx, c := range i.Comments {
			if idx > 0 {
				b.WriteString("\n")
			}
			b.WriteString(formatComment(c))
			b.WriteString("\n")
		}
	} else if i.Truncated && i.TruncationReason != "" {
		fmt.Fprintf(&b, "\n### Note\n\n%s.\n", i.TruncationReason)
	}
	if extra := strings.TrimSpace(extraText); extra != "" {
		fmt.Fprintf(&b, "\n### Additional notes\n\n%s\n", extra)
	}
	return strings.TrimSpace(b.String())
}

func FormatInputs(issues []Issue, extraText string) string {
	return FormatInputsWithBudget(issues, extraText, MaxTotalBytes)
}

func FormatInputsWithBudget(issues []Issue, extraText string, totalBytes int) string {
	if totalBytes <= 0 {
		totalBytes = MaxTotalBytes
	}
	switch len(issues) {
	case 0:
		return strings.TrimSpace(extraText)
	case 1:
		bounded := issues[0]
		applyBoundsWithLimit(&bounded, totalBytes)
		return bounded.FormatInput(extraText)
	default:
		perIssue := totalBytes / len(issues)
		var b strings.Builder
		fmt.Fprintf(&b, "Attached %d GitHub issues as starting context (incomplete on their own; ask clarifying questions about missing details):\n", len(issues))
		for idx, iss := range issues {
			bounded := iss
			applyBoundsWithLimit(&bounded, perIssue)
			fmt.Fprintf(&b, "\n---\n\n## Issue %d of %d: %s\n\n%s\n", idx+1, len(issues), bounded.Ref, bounded.FormatInput(""))
		}
		if extra := strings.TrimSpace(extraText); extra != "" {
			fmt.Fprintf(&b, "\n---\n\n### Additional notes\n\n%s\n", extra)
		}
		return strings.TrimSpace(b.String())
	}
}

func (i Issue) SnapshotJSON() ([]byte, error) {
	return json.MarshalIndent(i, "", "  ")
}
