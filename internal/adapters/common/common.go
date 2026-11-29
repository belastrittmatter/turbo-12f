// Package common holds what the delivery, intake and job adapters share. Adapters are
// programs that run outside the factory core, hold the host's credentials and talk to
// the network; the core never imports this package.
//
// Outcome rules (from the original Turbo's integration lessons):
//   - A failed READ is always `uncertain`. The adapter could not establish the remote
//     state: a 401/403 or a 5xx on a read is not a denial and not a rejection.
//   - A failed MUTATION is `denied` on 403 (permission or policy), `rejected` on 404, 422
//     and other definite 4xx (the remote said no), and `uncertain` on 5xx, timeouts and
//     transport errors (the mutation may or may not have landed).
//   - An adapter exits 0 when it wrote a report, whatever the outcome. A non-zero exit
//     means the adapter itself could not run (missing token, missing run record, bad
//     arguments) and no report exists.
package common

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
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Env is everything an adapter reads from outside itself, so a test can pass fakes:
// the process environment, the streams, the HTTP client and `git remote get-url origin`.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	// HTTP is nil for http.DefaultClient. A test passes a client whose Transport answers in-process.
	HTTP *http.Client
	// Git runs `git -C dir args...` and returns stdout; a non-zero exit is an error.
	Git func(dir string, args ...string) (string, error)
	Now func() time.Time
	// Open binds the database and the state home's scratch directory dir. nil is OpenHome (DATABASE_URL); a test
	// passes one on its own schema.
	Open func(dir string) (record.Home, error)
}

// OpenHome opens the database named by DATABASE_URL, applies the schema it lacks and binds it with the scratch
// directory dir.
func OpenHome(dir string) (record.Home, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return record.Home{}, err
	}
	client, err := schema.Open(context.Background())
	if err != nil {
		return record.Home{}, err
	}
	return record.Open(client, abs)
}

// Home is the state home for the scratch directory dir, opened through Open.
func (e Env) Home(dir string) (record.Home, error) {
	open := e.Open
	if open == nil {
		open = OpenHome
	}
	return open(dir)
}

// OSEnv is the real process environment.
func OSEnv() Env {
	return Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Git: runGit, Now: time.Now}
}

func runGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return string(out), err
}

// OriginURL is the origin remote of the git checkout at dir, "" when it has none.
func (e Env) OriginURL(dir string) string {
	out, err := e.Git(dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Printf writes to Stdout; Errorf writes to Stderr, each with a trailing newline.
func (e Env) Printf(format string, args ...any) { fmt.Fprintf(e.Stdout, format+"\n", args...) }
func (e Env) Errorf(format string, args ...any) { fmt.Fprintf(e.Stderr, format+"\n", args...) }

// Fatal is an adapter that cannot run: Code is the exit status, Msg goes to stderr.
type Fatal struct {
	Code int
	Msg  string
}

func (f Fatal) Error() string { return f.Msg }

// Die is a Fatal with exit status 1, as Python's `SystemExit("message")`.
func Die(format string, args ...any) error { return Fatal{Code: 1, Msg: fmt.Sprintf(format, args...)} }

// Exit prints err on stderr and returns the exit status it stands for.
func (e Env) Exit(err error) int {
	if err == nil {
		return 0
	}
	code := 1
	if f, ok := err.(Fatal); ok {
		code = f.Code
	}
	fmt.Fprintln(e.Stderr, err.Error())
	return code
}

// Response is one HTTP call's result. Status is 0 on a transport failure (timeout, DNS,
// refused), and then Err says why. Body is parsed JSON (numbers kept as json.Number)
// when the response has any, nil when it is empty, and {"raw": text} when it is not JSON.
type Response struct {
	Status int
	Body   any
	Err    string
	// Header is the response's headers (a paged API links its next page there); nil on a transport failure.
	Header http.Header
}

// DefaultTimeout is one call's limit when the adapter does not pass one.
const DefaultTimeout = 10 * time.Second

// Request is one HTTP call with a bearer token and an optional JSON payload.
func (e Env) Request(method, url, token string, payload any, timeout time.Duration) Response {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	var body io.Reader
	if payload != nil {
		data, err := store.Canonical(payload)
		if err != nil {
			return Response{Err: "transport: " + err.Error()}
		}
		body = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return Response{Err: "transport: " + err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := e.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Response{Err: "transport: " + err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{Err: "transport: " + err.Error()}
	}
	return Response{Status: resp.StatusCode, Body: ParseJSON(raw), Header: resp.Header}
}

// ParseJSON is the response body as data: nil when empty, {"raw": text} when not JSON.
func ParseJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if !json.Valid(raw) || store.Decode(raw, &v) != nil {
		return map[string]any{"raw": strings.ToValidUTF8(string(raw), "\ufffd")}
	}
	return v
}

// ReadOutcome is the outcome for a failed read: always uncertain, since nothing may be
// concluded about the remote state from the failure.
func ReadOutcome(r Response) (outcome, detail string) {
	if r.Err != "" {
		return "uncertain", r.Err
	}
	if r.Status == 401 || r.Status == 403 {
		return "uncertain", fmt.Sprintf("read returned %d (could not establish remote state)", r.Status)
	}
	return "uncertain", fmt.Sprintf("read returned %d", r.Status)
}

// MutationOutcome is the outcome for a failed mutation: denied only when the remote
// refused permission, rejected when it definitively said no, uncertain when the effect
// is unknown.
func MutationOutcome(r Response) (outcome, detail string) {
	switch {
	case r.Err != "":
		return "uncertain", r.Err
	case r.Status == 403:
		return "denied", message(r.Body, fmt.Sprintf("mutation forbidden (%d)", r.Status))
	case r.Status == 404:
		return "rejected", message(r.Body, fmt.Sprintf("mutation target not found (%d)", r.Status))
	case r.Status == 422:
		return "rejected", message(r.Body, fmt.Sprintf("mutation rejected (%d)", r.Status))
	case r.Status >= 500:
		return "uncertain", fmt.Sprintf("mutation returned %d (effect unknown)", r.Status)
	case r.Status >= 400 && r.Status < 500:
		return "rejected", message(r.Body, fmt.Sprintf("mutation rejected (%d)", r.Status))
	}
	return "uncertain", fmt.Sprintf("mutation returned %d", r.Status)
}

func message(body any, fallback string) string {
	obj, ok := body.(map[string]any)
	if !ok {
		return fallback
	}
	if nested, ok := obj["error"].(map[string]any); ok && Truthy(nested["message"]) {
		return cut(Text(nested["message"]), 300)
	}
	for _, key := range []string{"message", "errors"} {
		if Truthy(obj[key]) {
			return cut(Text(obj[key]), 300)
		}
	}
	return fallback
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// Dig reads a nested value: Dig(pr, "head", "sha") is Python's (pr.get("head") or {}).get("sha").
// Anything that is not an object on the way gives nil.
func Dig(v any, keys ...string) any {
	for _, key := range keys {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	return v
}

// Str is v when it is a string, "" otherwise.
func Str(v any) string {
	s, _ := v.(string)
	return s
}

// Truthy is Python's truthiness for decoded JSON.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Text is Python's str() for decoded JSON: None, True, False, numbers and strings as written.
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case json.Number:
		return x.String()
	}
	data, err := store.Canonical(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

// Head12 is the first 12 characters of a hash, or what Text says of a missing one.
func Head12(v any) string { return cut(Text(v), 12) }

// Ref is a report ref: the string, or nil when v is not one.
func Ref(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// Report is what an adapter writes and `t12 deliver` records. The fields are in the order
// of their sorted JSON keys, so the file is the same bytes as the Python adapter wrote.
type Report struct {
	Adapter   string  `json:"adapter"`
	CheckedAt float64 `json:"checked_at"`
	Detail    string  `json:"detail"`
	Head      string  `json:"head"`
	Outcome   string  `json:"outcome"`
	Ref       *string `json:"ref"`
	TaskID    string  `json:"task_id"`
}

// NewReport builds a report stamped with the Env's clock.
func (e Env) NewReport(adapter, taskID, head, outcome string, ref *string, detail string) Report {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	return Report{Adapter: adapter, TaskID: taskID, Head: head, Outcome: outcome, Ref: ref,
		Detail: detail, CheckedAt: float64(now().UnixNano()) / 1e9}
}

// WriteReport stores data as Python's json.dump(indent=2, sort_keys=True) would, through a temp file made
// fresh in the same folder, so a file planted at a guessable name cannot redirect the write.
func WriteReport(path string, data any) error {
	out, err := IndentASCII(data)
	if err != nil {
		return err
	}
	return store.AtomicWrite(path, out, 0o644)
}

// ReadRun is the run record of a task in the state home.
func ReadRun(h record.Home, taskID string) (map[string]any, error) {
	exists, err := model.RunExists(h, taskID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, Die("error: no run record for %s in %s", taskID, h.Dir)
	}
	return model.ReadRun(h, taskID)
}

// Candidate is the commit the run staged for delivery; the adapter refuses a run with none.
func Candidate(run map[string]any) (string, error) {
	commit := Str(Dig(run, "candidate", "commit"))
	if commit == "" {
		return "", Die("error: run has no staged candidate")
	}
	return commit, nil
}

// SourceLines are the lines of a change-request body that link the task's origin. The
// closing keyword is only for an issue in the same repo as the change request; an issue
// elsewhere gets a plain link, never a close. issueAdapter "" never closes.
func SourceLines(source any, issueAdapter, repo string) []string {
	src, ok := source.(map[string]any)
	if !ok || len(src) == 0 {
		return nil
	}
	var lines []string
	ref := Str(src["ref"])
	if m := sourceRefRe.FindStringSubmatch(ref); m != nil && issueAdapter != "" &&
		Str(src["adapter"]) == issueAdapter && strings.EqualFold(m[1], repo) {
		lines = append(lines, "Closes #"+m[2])
	}
	link := Str(src["url"])
	if link == "" {
		link = ref
	}
	return append(lines, "Source: "+link)
}

var sourceRefRe = regexp.MustCompile(`^(.+)#(\d+)$`)

var (
	issueRefRe       = regexp.MustCompile(`#(\p{Nd})`)
	closingKeywordRe = regexp.MustCompile(`(?i)\b(close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b`)
	backtickRunRe    = regexp.MustCompile("`+")
)

// BreakIssueRefs is text that can neither link nor close an issue: a WORD JOINER follows
// each `#` before a digit and splits every closing keyword. Splitting the keyword covers
// every reference form (`#N`, `GH-N`, an issue URL, `owner/repo#N`) at once.
func BreakIssueRefs(text string) string {
	text = closingKeywordRe.ReplaceAllStringFunc(text, func(word string) string {
		r := []rune(word)
		return string(r[:1]) + "\u2060" + string(r[1:])
	})
	return issueRefRe.ReplaceAllString(text, "#\u2060$1")
}

// UntrustedBlock is markdown that shows text as written and can do nothing else: no closing
// keyword, no HTML comment that hides what follows. The fence is longer than any backtick
// run in the text, so no line ends it.
func UntrustedBlock(text string) string {
	text = BreakIssueRefs(strings.TrimRight(text, "\n"))
	longest := 0
	for _, run := range backtickRunRe.FindAllString(text, -1) {
		longest = max(longest, len(run))
	}
	fence := strings.Repeat("`", max(3, 1+longest))
	return fence + "text\n" + text + "\n" + fence + "\n"
}

// ManifestText is the task's evidence manifest, "" when it has none.
func ManifestText(h record.Home, taskID string) (string, error) {
	data, err := h.ReadFile(model.RunScope(taskID), "manifest.txt")
	if errors.Is(err, record.ErrNoFile) {
		return "", nil
	}
	return string(data), err
}

// ChangeRequestBody is the default change-request body. The task's title, criteria and
// manifest may come from an issue author, so they go in as inert text; only the factory's
// own lines can link or close an issue.
func ChangeRequestBody(h record.Home, taskID string, run map[string]any, candidate, issueAdapter, repo string) (string, error) {
	task := []string{Text(run["title"]), "", "Acceptance criteria:"}
	if criteria, ok := run["acceptance_criteria"].([]any); ok {
		for _, c := range criteria {
			task = append(task, "- "+Text(c))
		}
	}
	var b strings.Builder
	b.WriteString("Candidate: " + candidate + "\n")
	for _, line := range SourceLines(run["source"], issueAdapter, repo) {
		b.WriteString(line + "\n")
	}
	b.WriteString("\nThe task as written:\n\n" + UntrustedBlock(strings.Join(task, "\n")))
	manifest, err := ManifestText(h, taskID)
	if err != nil {
		return "", err
	}
	if manifest != "" {
		b.WriteString("\nManifest:\n\n" + UntrustedBlock(manifest))
	}
	return b.String(), nil
}

var scpRemoteRe = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):(.+)$`)

// ParseRemote is (host, path) from an scp-style or URL git remote; ok is false when the
// URL is neither. The path has no leading slash and no .git suffix.
func ParseRemote(remote string) (host, path string, ok bool) {
	if m := scpRemoteRe.FindStringSubmatch(remote); m != nil && !strings.HasPrefix(m[2], "//") {
		host, path = m[1], m[2]
	} else {
		u, err := url.Parse(remote)
		if err != nil || u.Hostname() == "" {
			return "", "", false
		}
		switch u.Scheme {
		case "http", "https", "ssh", "git":
		default:
			return "", "", false
		}
		host, path = u.Hostname(), u.EscapedPath()
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	if path == "" {
		return "", "", false
	}
	return strings.ToLower(host), path, true
}

// MissingBranchOutcome is the outcome of a 404 on the branch read. Forges answer 404 for
// a project the token cannot see too, so the branch is only definitely missing once the
// project itself reads back.
func MissingBranchOutcome(branch string, projectStatus int) (outcome, detail string) {
	if projectStatus == 200 {
		return "rejected", fmt.Sprintf("branch %s is not on the remote; push it first", PyRepr(branch))
	}
	status := "None"
	if projectStatus != 0 {
		status = fmt.Sprint(projectStatus)
	}
	return "uncertain", fmt.Sprintf("branch %s was not found and the project could not be read "+
		"(status %s); check the token and project name", PyRepr(branch), status)
}

// PyRepr is Python's repr() of a string: single quotes unless the text holds one and no
// double quote. The same text the Python adapters put in their details.
func PyRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r):
			// str.isprintable: separators other than a space, controls, format and unassigned.
			switch {
			case r < 0x100:
				fmt.Fprintf(&b, `\x%02x`, r)
			case r < 0x10000:
				fmt.Fprintf(&b, `\u%04x`, r)
			default:
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}
