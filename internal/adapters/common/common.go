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

type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	HTTP           *http.Client
	Git            func(dir string, args ...string) (string, error)
	Now            func() time.Time
	Open           func(dir string) (record.Home, error)
}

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

func (e Env) Home(dir string) (record.Home, error) {
	open := e.Open
	if open == nil {
		open = OpenHome
	}
	return open(dir)
}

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

func (e Env) OriginURL(dir string) string {
	out, err := e.Git(dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (e Env) Printf(format string, args ...any) { fmt.Fprintf(e.Stdout, format+"\n", args...) }
func (e Env) Errorf(format string, args ...any) { fmt.Fprintf(e.Stderr, format+"\n", args...) }

type Fatal struct {
	Code int
	Msg  string
}

func (f Fatal) Error() string { return f.Msg }

func Die(format string, args ...any) error { return Fatal{Code: 1, Msg: fmt.Sprintf(format, args...)} }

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

type Response struct {
	Status int
	Body   any
	Err    string
	Header http.Header
}

const DefaultTimeout = 10 * time.Second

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

func ReadOutcome(r Response) (outcome, detail string) {
	if r.Err != "" {
		return "uncertain", r.Err
	}
	if r.Status == 401 || r.Status == 403 {
		return "uncertain", fmt.Sprintf("read returned %d (could not establish remote state)", r.Status)
	}
	return "uncertain", fmt.Sprintf("read returned %d", r.Status)
}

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

func Str(v any) string {
	s, _ := v.(string)
	return s
}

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

func Head12(v any) string { return cut(Text(v), 12) }

func Ref(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

type Report struct {
	Adapter   string  `json:"adapter"`
	CheckedAt float64 `json:"checked_at"`
	Detail    string  `json:"detail"`
	Head      string  `json:"head"`
	Outcome   string  `json:"outcome"`
	Ref       *string `json:"ref"`
	TaskID    string  `json:"task_id"`
}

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

func Candidate(run map[string]any) (string, error) {
	commit := Str(Dig(run, "candidate", "commit"))
	if commit == "" {
		return "", Die("error: run has no staged candidate")
	}
	return commit, nil
}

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

func ManifestText(h record.Home, taskID string) (string, error) {
	data, err := h.ReadFile(model.RunScope(taskID), "manifest.txt")
	if errors.Is(err, record.ErrNoFile) {
		return "", nil
	}
	return string(data), err
}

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
