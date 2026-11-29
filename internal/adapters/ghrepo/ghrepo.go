package ghrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

const (
	DefaultLimit = 100
	MaxLimit     = 100
	maxRepoPages = 10
	apiTimeout   = 30 * time.Second
	cloneTimeout = 5 * time.Minute
)

type ErrorKind = ghcli.ErrorKind

const (
	KindInvalid     = ghcli.KindInvalid
	KindAuth        = ghcli.KindAuth
	KindNotFound    = ghcli.KindNotFound
	KindRateLimit   = ghcli.KindRateLimit
	KindForbidden   = ghcli.KindForbidden
	KindUnavailable = ghcli.KindUnavailable
)

type Error = ghcli.Error

type RepoRef struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

func (r RepoRef) Slug() string     { return r.Owner + "/" + r.Name }
func (r RepoRef) HTMLURL() string  { return fmt.Sprintf("https://github.com/%s/%s", r.Owner, r.Name) }
func (r RepoRef) CloneURL() string { return fmt.Sprintf("https://github.com/%s/%s.git", r.Owner, r.Name) }

type AuthStatus struct {
	Authenticated bool   `json:"authenticated"`
	Login         string `json:"login,omitempty"`
	Name          string `json:"name,omitempty"`
	Host          string `json:"host"`
	Error         string `json:"error,omitempty"`
}

type Repo struct {
	FullName      string     `json:"fullName"`
	Owner         string     `json:"owner"`
	Name          string     `json:"name"`
	Description   string     `json:"description,omitempty"`
	DefaultBranch string     `json:"defaultBranch"`
	HTMLURL       string     `json:"htmlUrl"`
	Language      string     `json:"language,omitempty"`
	PushedAt      string     `json:"pushedAt,omitempty"`
	Private       bool       `json:"private"`
	Archived      bool       `json:"archived,omitempty"`
	CanPush       bool       `json:"canPush,omitempty"`
	Languages     []Language `json:"languages,omitempty"`
}

type RunFunc = ghcli.RunFunc
type GitRunFunc func(ctx context.Context, dir string, args ...string) (stdout, stderr string, err error)

var (
	shortRefRe = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)$`)
	sshRefRe   = regexp.MustCompile(`^git@github\.com:([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
)

func validPart(s string) bool {
	return ghcli.ValidNamePart(s)
}

func ValidateBranchName(branch string) error {
	if branch == "" || branch == "." || branch == ".." ||
		strings.HasPrefix(branch, "-") ||
		strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") ||
		strings.HasSuffix(branch, ".lock") ||
		strings.Contains(branch, "..") ||
		strings.Contains(branch, "//") ||
		strings.Contains(branch, "@{") ||
		strings.ContainsAny(branch, " \t\r\n:~^?*[]\\") {
		return &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid git branch name %q", branch)}
	}
	for i := 0; i < len(branch); i++ {
		if branch[i] < 0x20 || branch[i] == 0x7f {
			return &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid git branch name %q", branch)}
		}
	}
	return nil
}

func stripGitSuffix(s string) string {
	return strings.TrimSuffix(s, ".git")
}

func ParseRepoRef(raw string) (RepoRef, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return RepoRef{}, &Error{Kind: KindInvalid, Msg: "GitHub repository is empty; enter owner/repo or https://github.com/owner/repo"}
	}
	if m := sshRefRe.FindStringSubmatch(s); m != nil {
		owner, name := m[1], stripGitSuffix(m[2])
		if !validPart(owner) || !validPart(name) {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository %q; expected owner/repo or https://github.com/owner/repo", raw)}
		}
		return RepoRef{Owner: owner, Name: name}, nil
	}
	lower := strings.ToLower(s)
	if strings.Contains(s, "://") || strings.HasPrefix(lower, "github.com/") || strings.HasPrefix(lower, "www.github.com/") {
		target := s
		if !strings.Contains(s, "://") {
			target = "https://" + s
		}
		u, err := url.Parse(target)
		if err != nil || u.Scheme != "https" || u.User != nil {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository URL %q; expected https://github.com/owner/repo", raw)}
		}
		host := strings.ToLower(u.Host)
		if host != "github.com" && host != "www.github.com" {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("unsupported host %q; only https://github.com/owner/repo is supported", u.Host)}
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 3 && (parts[2] == "issues" || parts[2] == "pull" || parts[2] == "pulls") && validPart(parts[0]) && validPart(parts[1]) {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("enter a GitHub repository URL or owner/repo, not an issue or pull request URL (%q)", raw)}
		}
		if len(parts) != 2 {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository URL %q; expected https://github.com/owner/repo", raw)}
		}
		owner, name := parts[0], stripGitSuffix(parts[1])
		if !validPart(owner) || !validPart(name) {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository URL %q; expected https://github.com/owner/repo", raw)}
		}
		return RepoRef{Owner: owner, Name: name}, nil
	}
	clean := stripGitSuffix(strings.TrimSuffix(s, "/"))
	if m := shortRefRe.FindStringSubmatch(clean); m != nil {
		if !validPart(m[1]) || !validPart(m[2]) {
			return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository %q; expected owner/repo or https://github.com/owner/repo", raw)}
		}
		return RepoRef{Owner: m[1], Name: m[2]}, nil
	}
	return RepoRef{}, &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository %q; expected owner/repo or https://github.com/owner/repo", raw)}
}

func OSRun(ctx context.Context, args ...string) (string, string, error) {
	timeout := apiTimeout
	if len(args) > 0 && args[0] == "repo" {
		timeout = cloneTimeout
	}
	return ghcli.Run(ctx, timeout, args...)
}

func OSGitRun(ctx context.Context, dir string, args ...string) (string, string, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cloneTimeout)
		defer cancel()
	}
	argv := append(append([]string{}, gitio.Hardened...), args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return stdout.String(), stderr.String(), ctx.Err()
	}
	return stdout.String(), stderr.String(), err
}

type rawOwner struct {
	Login string `json:"login"`
}

type rawRepo struct {
	FullName      string   `json:"full_name"`
	Name          string   `json:"name"`
	Owner         rawOwner `json:"owner"`
	Description   string   `json:"description"`
	DefaultBranch string   `json:"default_branch"`
	HTMLURL       string   `json:"html_url"`
	Language      string   `json:"language"`
	PushedAt      string   `json:"pushed_at"`
	Private       bool     `json:"private"`
	Archived      bool     `json:"archived"`
	Permissions   *struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func toRepo(raw rawRepo, fallback RepoRef) Repo {
	owner := strings.TrimSpace(raw.Owner.Login)
	if owner == "" {
		owner = fallback.Owner
	}
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		name = fallback.Name
	}
	full := strings.TrimSpace(raw.FullName)
	if full == "" && owner != "" && name != "" {
		full = owner + "/" + name
	}
	htmlURL := strings.TrimSpace(raw.HTMLURL)
	if htmlURL == "" && owner != "" && name != "" {
		htmlURL = (RepoRef{Owner: owner, Name: name}).HTMLURL()
	}
	branch := strings.TrimSpace(raw.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	canPush := false
	if raw.Permissions != nil {
		canPush = raw.Permissions.Push
	}
	return Repo{
		FullName:      full,
		Owner:         owner,
		Name:          name,
		Description:   strings.TrimSpace(raw.Description),
		DefaultBranch: branch,
		HTMLURL:       htmlURL,
		Language:      strings.TrimSpace(raw.Language),
		PushedAt:      strings.TrimSpace(raw.PushedAt),
		Private:       raw.Private,
		Archived:      raw.Archived,
		CanPush:       canPush,
	}
}

func CheckAuth() (AuthStatus, error) {
	return CheckAuthWith(context.Background(), OSRun)
}

func CheckAuthWith(ctx context.Context, run RunFunc) (AuthStatus, error) {
	if run == nil {
		run = OSRun
	}
	stdout, stderr, err := run(ctx, "api", "-H", "Accept: application/vnd.github+json", "user")
	if err != nil {
		cerr := classifyError("your GitHub account", stdout, stderr, err)
		var gerr *Error
		if errors.As(cerr, &gerr) && gerr.Kind == KindAuth {
			return AuthStatus{Authenticated: false, Host: "github.com", Error: gerr.Msg}, nil
		}
		return AuthStatus{Authenticated: false, Host: "github.com", Error: cerr.Error()}, cerr
	}
	var user struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal([]byte(stdout), &user); err != nil {
		return AuthStatus{Authenticated: false, Host: "github.com", Error: "could not decode GitHub user response"}, &Error{
			Kind: KindUnavailable,
			Msg:  fmt.Sprintf("could not decode GitHub user response: %v", err),
			Err:  err,
		}
	}
	login := strings.TrimSpace(user.Login)
	if login == "" {
		msg := "GitHub authentication is missing or expired; run `gh auth login` (or set `GH_TOKEN`) and try again"
		return AuthStatus{Authenticated: false, Host: "github.com", Error: msg}, nil
	}
	return AuthStatus{
		Authenticated: true,
		Login:         login,
		Name:          strings.TrimSpace(user.Name),
		Host:          "github.com",
	}, nil
}

func ListRepos(query string, limit int) ([]Repo, error) {
	return ListReposWith(context.Background(), OSRun, query, limit)
}

func ListReposWith(ctx context.Context, run RunFunc, query string, limit int) ([]Repo, error) {
	if run == nil {
		run = OSRun
	}
	if limit <= 0 || limit > MaxLimit {
		limit = DefaultLimit
	}
	var raw []rawRepo
	for page := 1; page <= maxRepoPages; page++ {
		path := fmt.Sprintf("user/repos?sort=pushed&direction=desc&per_page=%d&page=%d&affiliation=owner,collaborator,organization_member", MaxLimit, page)
		stdout, stderr, err := run(ctx, "api", "-H", "Accept: application/vnd.github+json", path)
		if err != nil {
			return nil, classifyError("GitHub repositories", stdout, stderr, err)
		}
		var pageRepos []rawRepo
		if err := json.Unmarshal([]byte(stdout), &pageRepos); err != nil {
			return nil, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode GitHub repositories: %v", err), Err: err}
		}
		raw = append(raw, pageRepos...)
		if len(pageRepos) < MaxLimit || (query == "" && len(raw) >= limit) {
			break
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Repo, 0, min(limit, len(raw)))
	for _, r := range raw {
		repo := toRepo(r, RepoRef{})
		if q != "" {
			haystack := strings.ToLower(repo.FullName + " " + repo.Description + " " + repo.Language)
			if !strings.Contains(haystack, q) {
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

func GetRepo(raw string) (Repo, error) {
	return GetRepoWith(context.Background(), OSRun, raw)
}

func GetRepoWith(ctx context.Context, run RunFunc, raw string) (Repo, error) {
	ref, err := ParseRepoRef(raw)
	if err != nil {
		return Repo{}, err
	}
	if run == nil {
		run = OSRun
	}
	path := fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Name)
	stdout, stderr, err := run(ctx, "api", "-H", "Accept: application/vnd.github+json", path)
	if err != nil {
		return Repo{}, classifyError(ref.Slug(), stdout, stderr, err)
	}
	var rr rawRepo
	if err := json.Unmarshal([]byte(stdout), &rr); err != nil {
		return Repo{}, &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("could not decode GitHub repository %s: %v", ref.Slug(), err), Err: err}
	}
	return toRepo(rr, ref), nil
}

func CloneOrSync(ref RepoRef, targetDir, defaultBranch string) error {
	return CloneOrSyncWith(context.Background(), OSRun, OSGitRun, ref, targetDir, defaultBranch)
}

func CloneOrSyncWith(ctx context.Context, ghRun RunFunc, gitRun GitRunFunc, ref RepoRef, targetDir, defaultBranch string) error {
	if !validPart(ref.Owner) || !validPart(ref.Name) {
		return &Error{Kind: KindInvalid, Msg: fmt.Sprintf("invalid GitHub repository %q", ref.Slug())}
	}
	if defaultBranch != "" {
		if err := ValidateBranchName(defaultBranch); err != nil {
			return err
		}
	}
	if ghRun == nil {
		ghRun = OSRun
	}
	if gitRun == nil {
		gitRun = OSGitRun
	}
	info, err := os.Stat(targetDir)
	if errors.Is(err, os.ErrNotExist) {
		parent := filepath.Dir(targetDir)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
		tmpParent, err := os.MkdirTemp(parent, ".clone-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmpParent)
		stageDir := filepath.Join(tmpParent, filepath.Base(targetDir))
		stdout, stderr, cerr := ghRun(ctx, "repo", "clone", ref.CloneURL(), stageDir)
		if cerr != nil {
			return classifyError(ref.Slug(), stdout, stderr, cerr)
		}
		return os.Rename(stageDir, targetDir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", targetDir)
	}
	if _, _, gerr := gitRun(ctx, targetDir, "rev-parse", "--git-dir"); gerr != nil {
		return fmt.Errorf("%s exists and is not a git repository", targetDir)
	}
	originOut, _, oerr := gitRun(ctx, targetDir, "remote", "get-url", "origin")
	if oerr != nil {
		return fmt.Errorf("%s has no origin remote: %w", targetDir, oerr)
	}
	if !SameOriginRepo(originOut, ref) {
		return fmt.Errorf("%s already points to origin %q, not %s", targetDir, strings.TrimSpace(originOut), ref.Slug())
	}
	if _, _, ferr := gitRun(ctx, targetDir, "fetch", "--prune", "origin"); ferr != nil {
		return fmt.Errorf("fetch %s: %w", ref.Slug(), ferr)
	}
	if defaultBranch == "" {
		return nil
	}
	remoteSHA, _, rerr := gitRun(ctx, targetDir, "rev-parse", "--verify", "refs/remotes/origin/"+defaultBranch)
	if rerr != nil {
		return nil
	}
	cur, _, cerr := gitRun(ctx, targetDir, "branch", "--show-current")
	if cerr == nil && strings.TrimSpace(cur) == defaultBranch {
		statusOut, _, serr := gitRun(ctx, targetDir, "status", "--porcelain")
		if serr != nil {
			return fmt.Errorf("status %s: %w", targetDir, serr)
		}
		if strings.TrimSpace(statusOut) == "" {
			if _, _, merr := gitRun(ctx, targetDir, "merge", "--ff-only", "refs/remotes/origin/"+defaultBranch); merr != nil {
				return fmt.Errorf("fast-forward %s in %s: %w", defaultBranch, targetDir, merr)
			}
		}
		return nil
	}
	localSHA, _, lerr := gitRun(ctx, targetDir, "rev-parse", "--verify", "refs/heads/"+defaultBranch)
	if lerr != nil {
		if _, _, berr := gitRun(ctx, targetDir, "branch", "--", defaultBranch, "refs/remotes/origin/"+defaultBranch); berr != nil {
			return fmt.Errorf("create %s in %s: %w", defaultBranch, targetDir, berr)
		}
		return nil
	}
	if strings.TrimSpace(localSHA) != "" && strings.TrimSpace(localSHA) == strings.TrimSpace(remoteSHA) {
		return nil
	}
	if _, _, aerr := gitRun(ctx, targetDir, "merge-base", "--is-ancestor", "refs/heads/"+defaultBranch, "refs/remotes/origin/"+defaultBranch); aerr != nil {
		return fmt.Errorf("update %s in %s: local branch diverged from origin/%s", defaultBranch, targetDir, defaultBranch)
	}
	if _, _, ferr := gitRun(ctx, targetDir, "branch", "-f", "--", defaultBranch, "refs/remotes/origin/"+defaultBranch); ferr != nil {
		return fmt.Errorf("update %s in %s: %w", defaultBranch, targetDir, ferr)
	}
	return nil
}

func SameOriginRepo(rawOrigin string, want RepoRef) bool {
	origin := strings.TrimSpace(rawOrigin)
	if origin == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(origin), "ssh://git@github.com/") {
		origin = "https://github.com/" + origin[len("ssh://git@github.com/"):]
	}
	parsed, err := ParseRepoRef(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Slug(), want.Slug())
}

func classifyError(target, stdout, stderr string, err error) error {
	return ghcli.ClassifyError(ghcli.ClassifySpec{
		Target:          target,
		TimeoutAction:   "accessing " + target + " on GitHub",
		RateLimitAction: "accessing " + target,
		NotFoundPattern: "could not resolve to a repository",
		NotFoundMessage: fmt.Sprintf("GitHub repository %s was not found or is not accessible (check the URL and `gh auth status`)", target),
		DefaultAction:   "could not access " + target + " on GitHub",
	}, stdout, stderr, err)
}
