package ghcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var namePartRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func ValidNamePart(s string) bool {
	return namePartRe.MatchString(s) && !strings.HasPrefix(s, "-") && s != "." && s != ".."
}

type ErrorKind string

const (
	KindInvalid     ErrorKind = "invalid"
	KindPullRequest ErrorKind = "pull_request"
	KindAuth        ErrorKind = "auth"
	KindNotFound    ErrorKind = "not_found"
	KindRateLimit   ErrorKind = "rate_limit"
	KindForbidden   ErrorKind = "forbidden"
	KindUnavailable ErrorKind = "unavailable"
)

type Error struct {
	Kind ErrorKind
	Msg  string
	Err  error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

type RunFunc func(ctx context.Context, args ...string) (stdout, stderr string, err error)

type ClassifySpec struct {
	Target          string
	TimeoutAction   string
	RateLimitAction string
	NotFoundPattern string
	NotFoundMessage string
	DefaultAction   string
}

func Run(ctx context.Context, timeout time.Duration, args ...string) (string, string, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return stdout.String(), stderr.String(), ctx.Err()
	}
	return stdout.String(), stderr.String(), err
}

func ClassifyError(spec ClassifySpec, stdout, stderr string, err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return &Error{Kind: KindAuth, Msg: "GitHub CLI (`gh`) is not installed; install `gh` and run `gh auth login` (or set `GH_TOKEN`)", Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("timed out %s; check network access and try again", spec.TimeoutAction), Err: err}
	}
	apiMsg := apiErrorMessage(stdout)
	combined := strings.ToLower(stderr + "\n" + stdout + "\n" + err.Error())
	switch {
	case strings.Contains(combined, "not logged into") ||
		strings.Contains(combined, "gh auth login") ||
		strings.Contains(combined, "authentication required") ||
		strings.Contains(combined, "authentication failed") ||
		strings.Contains(combined, "authentication token") ||
		strings.Contains(combined, "failed to authenticate") ||
		strings.Contains(combined, "bad credentials") ||
		strings.Contains(combined, "http 401") ||
		strings.Contains(combined, "requires authentication"):
		return &Error{Kind: KindAuth, Msg: "GitHub authentication is missing or expired; run `gh auth login` (or set `GH_TOKEN`) and try again", Err: err}
	case strings.Contains(combined, "rate limit") || strings.Contains(combined, "http 429"):
		return &Error{Kind: KindRateLimit, Msg: fmt.Sprintf("GitHub API rate limit exceeded while %s; wait a few minutes and try again", spec.RateLimitAction), Err: err}
	case strings.Contains(combined, "http 404") || strings.Contains(combined, "not found") || (spec.NotFoundPattern != "" && strings.Contains(combined, spec.NotFoundPattern)):
		return &Error{Kind: KindNotFound, Msg: spec.NotFoundMessage, Err: err}
	case strings.Contains(combined, "http 403") || strings.Contains(combined, "forbidden") || strings.Contains(combined, "saml"):
		return &Error{Kind: KindForbidden, Msg: fmt.Sprintf("GitHub denied access to %s; check repository access or run `gh auth refresh`", spec.Target), Err: err}
	default:
		detail := apiMsg
		if detail == "" {
			detail = strings.TrimSpace(stderr)
		}
		if detail == "" {
			detail = err.Error()
		}
		return &Error{Kind: KindUnavailable, Msg: fmt.Sprintf("%s: %s", spec.DefaultAction, detail), Err: err}
	}
}

func apiErrorMessage(stdout string) string {
	var body struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(stdout), &body) == nil {
		return strings.TrimSpace(body.Message)
	}
	return ""
}
