package jobs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
	"github.com/huyle-gradion/turbo-12f/tests/support/httpfake"
)

const sentryBase = "https://sentry.io/api/0/organizations/acme/issues/"

type seen struct{ method, url, auth string }

// fakeSentry answers the nth request (1-based; the last answer repeats) and records each.
type fakeSentry struct {
	mu      sync.Mutex
	seen    []seen
	answers []sentryAnswer
}

type sentryAnswer struct {
	status int
	body   any
	link   string
}

func (f *fakeSentry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.seen = append(f.seen, seen{r.Method, r.URL.String(), r.Header.Get("Authorization")})
	answer := f.answers[min(len(f.seen), len(f.answers))-1]
	f.mu.Unlock()
	if answer.link != "" {
		w.Header().Set("Link", answer.link)
	}
	w.WriteHeader(answer.status)
	if answer.body != nil {
		json.NewEncoder(w).Encode(answer.body)
	}
}

func (f *fakeSentry) urls() []string {
	var urls []string
	for _, s := range f.seen {
		urls = append(urls, s.url)
	}
	return urls
}

func sentryIssue(id, count string) map[string]any {
	return map[string]any{"id": id, "title": "Error " + id, "count": count,
		"permalink": fmt.Sprintf("https://sentry.io/organizations/acme/issues/%s/", id)}
}

func sentryLink(next string) string {
	return fmt.Sprintf(`<%s?cursor=0:0:1>; rel="previous"; results="false"; cursor="0:0:1", `+
		`<%s?cursor=0:100:0>; rel="next"; results="%s"; cursor="0:100:0"`, sentryBase, sentryBase, next)
}

func sentryJob(config map[string]any) map[string]any {
	return map[string]any{"name": "errors", "adapter": "sentry", "config": config}
}

type sentryResult struct {
	code     int
	stderr   string
	findings []map[string]any
	wrote    bool
}

func runSentry(t *testing.T, f *fakeSentry, job map[string]any, vars map[string]string) sentryResult {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "findings.json")
	env, stderr := testEnv(vars, httpfake.Client(f))
	code := adapter.Main("sentry", jobArgs(job, dir, "abc123", dir, out), env)
	findings, wrote := readFindings(t, out)
	return sentryResult{code, stderr.String(), findings, wrote}
}

var withToken = map[string]string{"SENTRY_TOKEN": "tok"}

func fingerprints(findings []map[string]any) []any {
	var ids []any
	for _, f := range findings {
		ids = append(ids, f["fingerprint"])
	}
	return ids
}

func TestIssueOverThresholdBecomesTheOnlyFinding(t *testing.T) {
	t.Parallel()
	first, second := sentryIssue("101", "5"), sentryIssue("102", "1")
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{first, second}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
	if res.code != 0 || len(res.findings) != 1 {
		t.Fatalf("code %d, findings %v", res.code, res.findings)
	}
	got := res.findings[0]
	want := map[string]any{"fingerprint": "sentry:101", "title": "Error 101", "detail": "5 events", "url": first["permalink"]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("finding %v, want %v", got, want)
	}
}

func TestIssuesOfEveryPageLinkedByNextResultsTrueAreReturned(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{
		{200, []any{sentryIssue("101", "5")}, sentryLink("true")},
		{200, []any{sentryIssue("201", "9")}, sentryLink("false")},
	}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
	if !reflect.DeepEqual(fingerprints(res.findings), []any{"sentry:101", "sentry:201"}) {
		t.Fatalf("findings %v", res.findings)
	}
}

func TestFirstURLRequestedIsBuiltFromOrgProjectAndPeriod(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{}, ""}}}
	runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "period": "7d"}), withToken)
	want := sentryBase + "?project=42&query=is:unresolved&statsPeriod=7d&limit=100"
	if len(f.seen) != 1 || f.seen[0].url != want {
		t.Fatalf("requests %v, want %s", f.urls(), want)
	}
}

func TestStatus401Exits1NamesStatusAndWritesNoOutFile(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{401, []any{}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
	if res.code != 1 || !strings.Contains(res.stderr, "401") || res.wrote {
		t.Fatalf("code %d, stderr %q, wrote %v", res.code, res.stderr, res.wrote)
	}
}

func TestConfigWithoutOrgExits1BeforeAnyRequest(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"project_id": 42, "min_events": 3}), withToken)
	if res.code != 1 || len(f.seen) != 0 || !strings.Contains(res.stderr, "org") {
		t.Fatalf("code %d, requests %v, stderr %q", res.code, f.urls(), res.stderr)
	}
}

func TestMissingSentryTokenExits1BeforeAnyRequest(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), nil)
	if res.code != 1 || len(f.seen) != 0 || !strings.Contains(res.stderr, "SENTRY_TOKEN") {
		t.Fatalf("code %d, requests %v, stderr %q", res.code, f.urls(), res.stderr)
	}
}

func TestRequestSendsBearerGetToTheIssuesURLAndWritesFindings(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{sentryIssue("101", "5")}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}),
		map[string]string{"SENTRY_TOKEN": "tok-123"})
	want := []seen{{"GET", sentryBase + "?project=42&query=is:unresolved&statsPeriod=14d&limit=100", "Bearer tok-123"}}
	if !reflect.DeepEqual(f.seen, want) || !reflect.DeepEqual(fingerprints(res.findings), []any{"sentry:101"}) {
		t.Fatalf("requests %v, findings %v", f.seen, res.findings)
	}
}

func TestLinkHeadersAreReadSoTheNextPageIsRequested(t *testing.T) {
	t.Parallel()
	next := sentryBase + "?cursor=0:100:0"
	f := &fakeSentry{answers: []sentryAnswer{
		{200, []any{sentryIssue("101", "5")}, fmt.Sprintf(`<%s>; rel="next"; results="true"; cursor="0:100:0"`, next)},
		{200, []any{sentryIssue("201", "7")}, fmt.Sprintf(`<%s>; rel="next"; results="false"; cursor="0:200:0"`, next)},
	}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}),
		map[string]string{"SENTRY_TOKEN": "tok-123"})
	if len(f.seen) != 2 || f.seen[1].url != next || f.seen[1].auth != "Bearer tok-123" ||
		!reflect.DeepEqual(fingerprints(res.findings), []any{"sentry:101", "sentry:201"}) {
		t.Fatalf("requests %v, findings %v", f.seen, res.findings)
	}
}

func TestNextPageIsRequestedAtTheRelNextLinkWithItsCursor(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{
		{200, []any{sentryIssue("101", "5")}, sentryLink("true")},
		{200, []any{sentryIssue("201", "9")}, sentryLink("false")},
	}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "period": "7d", "min_events": 3}), withToken)
	want := []string{sentryBase + "?project=42&query=is:unresolved&statsPeriod=7d&limit=100", sentryBase + "?cursor=0:100:0"}
	if !reflect.DeepEqual(f.urls(), want) || !reflect.DeepEqual(fingerprints(res.findings), []any{"sentry:101", "sentry:201"}) {
		t.Fatalf("requests %v, findings %v", f.urls(), res.findings)
	}
}

func TestHTTP401FromTheServerExits1NamesStatusAndWritesNoOutFile(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{401, map[string]any{"detail": "Invalid token"}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
	if res.code != 1 || !strings.Contains(res.stderr, "401") || res.wrote {
		t.Fatalf("code %d, stderr %q, wrote %v", res.code, res.stderr, res.wrote)
	}
}

func TestCountsAreComparedAsNumbersWhetherTextOrNumeric(t *testing.T) {
	t.Parallel()
	numeric := sentryIssue("2", "0")
	numeric["count"] = 12
	f := &fakeSentry{answers: []sentryAnswer{{200, []any{sentryIssue("1", "9"), sentryIssue("3", "10"), numeric}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 10}), withToken)
	if !reflect.DeepEqual(fingerprints(res.findings), []any{"sentry:3", "sentry:2"}) {
		t.Fatalf("findings %v", res.findings)
	}
}

func TestIssueMissingItsCountOrAMinEventsThresholdFailsTheRunWithoutFindings(t *testing.T) {
	t.Parallel()
	noCount := sentryIssue("1", "5")
	delete(noCount, "count")
	for name, c := range map[string]struct {
		issue  any
		config map[string]any
	}{
		"no count":      {noCount, map[string]any{"org": "acme", "project_id": 42, "min_events": 3}},
		"no min_events": {sentryIssue("1", "5"), map[string]any{"org": "acme", "project_id": 42}},
		"text count":    {map[string]any{"id": "1", "count": "many", "permalink": "p"}, map[string]any{"org": "acme", "project_id": 42, "min_events": 3}},
		"no permalink":  {map[string]any{"id": "1", "count": "5"}, map[string]any{"org": "acme", "project_id": 42, "min_events": 3}},
	} {
		f := &fakeSentry{answers: []sentryAnswer{{200, []any{c.issue}, ""}}}
		res := runSentry(t, f, sentryJob(c.config), withToken)
		if res.code != 1 || res.wrote {
			t.Errorf("%s: code %d, wrote %v", name, res.code, res.wrote)
		}
	}
}

func TestResponseThatIsNotAListOfIssuesFailsTheRun(t *testing.T) {
	t.Parallel()
	f := &fakeSentry{answers: []sentryAnswer{{200, map[string]any{"detail": "surprise"}, ""}}}
	res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
	if res.code != 1 || res.wrote {
		t.Fatalf("code %d, wrote %v", res.code, res.wrote)
	}
}

// The bearer token goes only to the host of the first request: a next link on another host,
// scheme or port (or with no host) fails the run, and that page is never requested.
func TestNextLinkOnAnotherHostSchemeOrPortFailsTheRunAndIsNeverRequested(t *testing.T) {
	t.Parallel()
	for _, next := range []string{
		"https://evil.example/api/0/organizations/acme/issues/?cursor=0:100:0",
		"http://sentry.io/api/0/organizations/acme/issues/?cursor=0:100:0",
		"https://sentry.io:8443/api/0/organizations/acme/issues/?cursor=0:100:0",
		"https://sentry.io.evil.example/x",
		"/api/0/organizations/acme/issues/?cursor=0:100:0",
	} {
		link := fmt.Sprintf(`<%s>; rel="next"; results="true"; cursor="0:100:0"`, next)
		f := &fakeSentry{answers: []sentryAnswer{{200, []any{sentryIssue("101", "5")}, link}, {200, []any{}, ""}}}
		res := runSentry(t, f, sentryJob(map[string]any{"org": "acme", "project_id": 42, "min_events": 3}), withToken)
		if res.code != 1 || res.wrote || len(f.seen) != 1 || !strings.Contains(res.stderr, "first request") {
			t.Errorf("next %q: code %d, wrote %v, requests %v, stderr %q", next, res.code, res.wrote, f.urls(), res.stderr)
		}
	}
}
