package jobs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestExecRunnerReportsStatusOutputDirectoryAndEnvironment(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	code, stdout, stderr := adapter.ExecRunner(
		[]string{"sh", "-c", `echo "out $PWD $T12_PROBE"; echo err >&2; exit 3`}, dir, []string{"T12_PROBE=yes", "PATH=" + os.Getenv("PATH")})
	real, _ := filepath.EvalSymlinks(dir)
	if code != 3 || strings.TrimSpace(stdout) != "out "+real+" yes" || strings.TrimSpace(stderr) != "err" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestExecRunnerReportsMinusOneForACommandThatCannotStart(t *testing.T) {
	t.Parallel()
	code, _, stderr := adapter.ExecRunner([]string{filepath.Join(t.TempDir(), "absent")}, "", os.Environ())
	if code != -1 || !strings.Contains(stderr, "absent") {
		t.Fatalf("code %d, stderr %q", code, stderr)
	}
}

// rewriteHost sends every request to server, whatever host the adapter named.
type rewriteHost struct{ to *url.URL }

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme, clone.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func runAdapter(t *testing.T, name string, job map[string]any, vars map[string]string, client *http.Client) (code int, stderr string, findings []map[string]any) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "findings.json")
	data, _ := json.Marshal(job)
	var stderrBuf bytes.Buffer
	env := common.Env{Stdout: &bytes.Buffer{}, Stderr: &stderrBuf, HTTP: client,
		Getenv: func(key string) string { return vars[key] }}
	code = adapter.Main(name, []string{"job", "--job", string(data), "--repo", dir, "--commit", "abc123", "--home", dir, "--out", out}, env)
	raw, err := os.ReadFile(out)
	if err == nil {
		var file struct {
			Findings []map[string]any `json:"findings"`
		}
		if err := json.Unmarshal(raw, &file); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		findings = file.Findings
	}
	return code, stderrBuf.String(), findings
}

// sentryServer serves two pages of issues; the second is found only through the first
// page's Link header, and every request must carry the bearer token.
func sentryServer(t *testing.T) (*httptest.Server, func() []string) {
	cagehost.SkipInside(t, "the fake forge listens on loopback")
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.RequestURI())
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" || r.Method != "GET" {
			http.Error(w, `{"detail": "nope"}`, http.StatusUnauthorized)
			return
		}
		base := "https://sentry.io/api/0/organizations/acme/issues/"
		issue := func(id, count string) map[string]any {
			return map[string]any{"id": id, "title": "Error " + id, "count": count, "permalink": "https://sentry.io/organizations/acme/issues/" + id + "/"}
		}
		if r.URL.Query().Get("cursor") == "" {
			w.Header().Set("Link", fmt.Sprintf(`<%s?cursor=0:100:0>; rel="next"; results="true"; cursor="0:100:0"`, base))
			json.NewEncoder(w).Encode([]any{issue("101", "5"), issue("102", "1")})
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s?cursor=0:200:0>; rel="next"; results="false"; cursor="0:200:0"`, base))
		json.NewEncoder(w).Encode([]any{issue("201", "9")})
	}))
	t.Cleanup(server.Close)
	return server, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, seen...) }
}

func TestSentryFollowsLinkHeadersOverARealConnection(t *testing.T) {
	t.Parallel()
	server, seen := sentryServer(t)
	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteHost{target}}
	job := map[string]any{"name": "errors", "adapter": "sentry", "config": map[string]any{"org": "acme", "project_id": 42, "min_events": 3}}
	code, stderr, findings := runAdapter(t, "sentry", job, map[string]string{"SENTRY_TOKEN": "tok"}, client)
	var ids []any
	for _, f := range findings {
		ids = append(ids, f["fingerprint"])
	}
	wantSeen := []string{"/api/0/organizations/acme/issues/?project=42&query=is:unresolved&statsPeriod=14d&limit=100",
		"/api/0/organizations/acme/issues/?cursor=0:100:0"}
	if code != 0 || !reflect.DeepEqual(ids, []any{"sentry:101", "sentry:201"}) || !reflect.DeepEqual(seen(), wantSeen) {
		t.Fatalf("exit %d (%s), findings %v, requests %v", code, stderr, findings, seen())
	}
}

func TestSentryWithTheWrongTokenExitsOneAndWritesNothing(t *testing.T) {
	t.Parallel()
	server, _ := sentryServer(t)
	target, _ := url.Parse(server.URL)
	job := map[string]any{"name": "errors", "adapter": "sentry", "config": map[string]any{"org": "acme", "project_id": 42, "min_events": 3}}
	code, stderr, findings := runAdapter(t, "sentry", job, map[string]string{"SENTRY_TOKEN": "wrong"}, &http.Client{Transport: rewriteHost{target}})
	if code != 1 || !strings.Contains(stderr, "401") || findings != nil {
		t.Fatalf("exit %d (%s), findings %v", code, stderr, findings)
	}
}

func TestSonarqubePagesOverARealConnectionAndSendsTheBearerToken(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "the fake forge listens on loopback")
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		page, _ := strconv.Atoi(r.URL.Query().Get("p"))
		json.NewEncoder(w).Encode(map[string]any{
			"issues": []any{map[string]any{"key": "AX" + strconv.Itoa(page), "message": "M", "rule": "r", "component": "c", "line": 7}},
			"paging": map[string]any{"total": 150}})
	}))
	defer server.Close()
	job := map[string]any{"name": "sonar", "adapter": "sonarqube", "config": map[string]any{"base_url": server.URL, "project_key": "web"}}
	code, stderr, findings := runAdapter(t, "sonarqube", job, map[string]string{"SONAR_TOKEN": "tok"}, nil)
	want := []string{
		"/api/issues/search?componentKeys=web&issueStatuses=OPEN,CONFIRMED&impactSeverities=HIGH,BLOCKER&ps=100&p=1 Bearer tok",
		"/api/issues/search?componentKeys=web&issueStatuses=OPEN,CONFIRMED&impactSeverities=HIGH,BLOCKER&ps=100&p=2 Bearer tok",
	}
	if code != 0 || len(findings) != 2 || !reflect.DeepEqual(seen, want) {
		t.Fatalf("exit %d (%s), findings %v, requests %v", code, stderr, findings, seen)
	}
	if findings[1]["url"] != server.URL+"/project/issues?id=web&open=AX2" {
		t.Fatalf("finding %v", findings[1])
	}
}

func TestSonarqubeServerErrorExitsOneAndWritesNothing(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "the fake forge listens on loopback")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer server.Close()
	job := map[string]any{"name": "sonar", "adapter": "sonarqube", "config": map[string]any{"base_url": server.URL, "project_key": "web"}}
	code, stderr, findings := runAdapter(t, "sonarqube", job, map[string]string{"SONAR_TOKEN": "tok"}, nil)
	if code != 1 || !strings.Contains(stderr, "502") || findings != nil {
		t.Fatalf("exit %d (%s), findings %v", code, stderr, findings)
	}
}

func TestSonarqubeUnreachableServerExitsOneAndWritesNothing(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	base := server.URL
	server.Close()
	job := map[string]any{"name": "sonar", "adapter": "sonarqube", "config": map[string]any{"base_url": base, "project_key": "web"}}
	code, stderr, findings := runAdapter(t, "sonarqube", job, map[string]string{"SONAR_TOKEN": "tok"}, nil)
	if code != 1 || !strings.Contains(stderr, "transport") || findings != nil {
		t.Fatalf("exit %d (%s), findings %v", code, stderr, findings)
	}
}

func TestOSExecReturnsStdoutWhateverTheExitStatus(t *testing.T) {
	t.Parallel()
	out, err := fbreport.OSExec{}.Run([]string{"sh", "-c", "echo partial; exit 4"}, "", 5*time.Second)
	if err != nil || out != "partial\n" {
		t.Fatalf("out %q, err %v", out, err)
	}
}

func TestOSExecRunsInTheGivenDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out, err := fbreport.OSExec{}.Run([]string{"pwd", "-P"}, dir, 5*time.Second)
	real, _ := filepath.EvalSymlinks(dir)
	if err != nil || strings.TrimSpace(out) != real {
		t.Fatalf("out %q, err %v", out, err)
	}
}

// Not parallel: the fake binaries are found through PATH.
func TestAttemptReportsThroughTheFactorybenchBinaryAndConfigVersionReadsGitAndOmp(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "emitted.log")
	script := func(name, body string) {
		if err := exefile.Write(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("factorybench", `echo "$@" >> '`+log+`'`)
	script("omp", `echo "omp/9.9.9"`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main", root)
	if err := os.WriteFile(filepath.Join(root, "f"), []byte("f"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "one")
	short := git(t, root, "rev-parse", "--short", "HEAD")

	version := fbreport.ConfigVersion(fbreport.OSExec{}, []string{"omp"}, root)
	if version != "turbo-12f@"+short+"+omp@9.9.9" {
		t.Fatalf("version %q", version)
	}
	events := func() [][]byte { return [][]byte{[]byte("opened https://github.com/acme/web/pull/3")} }
	send := fbreport.NewSender(fbreport.OSExec{}, dbtest.New(t))
	a := fbreport.NewAttempt(map[string]any{"source": map[string]any{"ref": "acme/web#8"}}, version, events, send)
	a.Start()
	a.Finish("done", "")
	send.Wait(30 * time.Second)
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	prefixes := []string{"emit attempt.started --attempt " + a.ID + " --key started --json ",
		"emit pr.linked --attempt " + a.ID + " --key pr --json ",
		"emit attempt.finished --attempt " + a.ID + " --key finished --json "}
	if len(lines) != 3 {
		t.Fatalf("factorybench calls %v", lines)
	}
	for i, prefix := range prefixes {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("call %d: %q does not start with %q", i, lines[i], prefix)
		}
	}
	if !strings.HasSuffix(lines[1], `{"pr_url":"https://github.com/acme/web/pull/3"}`) {
		t.Errorf("pr.linked payload: %q", lines[1])
	}
}
