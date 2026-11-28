package jobs

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
	"github.com/huyle-gradion/turbo-12f/tests/support/httpfake"
)

// fakeSonar answers each request from answer(page) and records the requests.
type fakeSonar struct {
	mu     sync.Mutex
	seen   []seen
	answer func(page int) (int, any)
}

func (f *fakeSonar) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("p"))
	f.mu.Lock()
	f.seen = append(f.seen, seen{r.Method, r.URL.String(), r.Header.Get("Authorization")})
	f.mu.Unlock()
	status, body := f.answer(page)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func (f *fakeSonar) urls() []string {
	var urls []string
	for _, s := range f.seen {
		urls = append(urls, s.url)
	}
	return urls
}

func sonarIssue(key string) map[string]any {
	return map[string]any{"key": key, "message": "Message " + key, "rule": "python:S1481",
		"component": "web:src/app.py", "line": 7}
}

func sonarPage(total int, issues ...any) map[string]any {
	return map[string]any{"issues": issues, "paging": map[string]any{"pageIndex": 1, "pageSize": 100, "total": total}}
}

func sonarJob(config map[string]any) map[string]any {
	job := map[string]any{"name": "sonar", "adapter": "sonarqube"}
	if config != nil {
		job["config"] = config
	}
	return job
}

var sonarConfig = map[string]any{"base_url": "https://sq.example", "project_key": "web"}

func sonarWithout(key string) map[string]any {
	config := map[string]any{}
	for k, v := range sonarConfig {
		if k != key {
			config[k] = v
		}
	}
	return config
}

func runSonar(t *testing.T, f *fakeSonar, job map[string]any, vars map[string]string) sentryResult {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "findings.json")
	env, stderr := testEnv(vars, httpfake.Client(f))
	code := adapter.Main("sonarqube", jobArgs(job, "acme/web", "abc123", dir, out), env)
	findings, wrote := readFindings(t, out)
	return sentryResult{code, stderr.String(), findings, wrote}
}

var withSonarToken = map[string]string{"SONAR_TOKEN": "tok"}

func twoIssues() *fakeSonar {
	return &fakeSonar{answer: func(int) (int, any) {
		return 200, sonarPage(2, sonarIssue("AX1"), sonarIssue("AX2"))
	}}
}

func TestOnePageOfTwoIssuesBecomesTwoFindingsFingerprintedByKey(t *testing.T) {
	t.Parallel()
	res := runSonar(t, twoIssues(), sonarJob(sonarConfig), withSonarToken)
	if res.code != 0 || !reflect.DeepEqual(fingerprints(res.findings), []any{"sonar:AX1", "sonar:AX2"}) {
		t.Fatalf("code %d, findings %v", res.code, res.findings)
	}
}

func TestFindingsCarryTheIssueMessagesAsTitles(t *testing.T) {
	t.Parallel()
	res := runSonar(t, twoIssues(), sonarJob(sonarConfig), withSonarToken)
	var titles []any
	for _, f := range res.findings {
		titles = append(titles, f["title"])
	}
	if !reflect.DeepEqual(titles, []any{"Message AX1", "Message AX2"}) {
		t.Fatalf("titles %v", titles)
	}
}

func TestFindingDetailAndURLNameTheRuleComponentLineAndIssue(t *testing.T) {
	t.Parallel()
	res := runSonar(t, twoIssues(), sonarJob(sonarConfig), withSonarToken)
	got := res.findings[0]
	if got["detail"] != "python:S1481\nweb:src/app.py\n7" || got["url"] != "https://sq.example/project/issues?id=web&open=AX1" {
		t.Fatalf("finding %v", got)
	}
}

func TestTotalOf150RequestsPageOneAndPageTwoAndNoPageThree(t *testing.T) {
	t.Parallel()
	var pages []int
	f := &fakeSonar{answer: func(page int) (int, any) {
		pages = append(pages, page)
		return 200, sonarPage(150, sonarIssue("AX"+strconv.Itoa(page)))
	}}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if !reflect.DeepEqual(pages, []int{1, 2}) || len(res.findings) != 2 {
		t.Fatalf("pages %v, findings %v", pages, res.findings)
	}
}

func TestTotalOfExactlyOnePageRequestsNoSecondPage(t *testing.T) {
	t.Parallel()
	var pages []int
	f := &fakeSonar{answer: func(page int) (int, any) {
		pages = append(pages, page)
		return 200, sonarPage(100, sonarIssue("AX"+strconv.Itoa(page)))
	}}
	runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if !reflect.DeepEqual(pages, []int{1}) {
		t.Fatalf("pages %v", pages)
	}
}

func TestMoreIssuesThanTenPagesHoldFailsTheRunInsteadOfAPartialList(t *testing.T) {
	t.Parallel()
	var pages []int
	f := &fakeSonar{answer: func(page int) (int, any) {
		pages = append(pages, page)
		return 200, sonarPage(5000, sonarIssue("AX"+strconv.Itoa(page)))
	}}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if len(pages) != 10 || pages[9] != 10 || res.code != 1 || res.wrote || !strings.Contains(res.stderr, "more than 1000 issues") {
		t.Fatalf("pages %v, code %d, wrote %v, stderr %q", pages, res.code, res.wrote, res.stderr)
	}
}

func TestExactlyTenFullPagesAreAllReported(t *testing.T) {
	t.Parallel()
	f := &fakeSonar{answer: func(page int) (int, any) {
		return 200, sonarPage(1000, sonarIssue("AX"+strconv.Itoa(page)))
	}}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if res.code != 0 || len(res.findings) != 10 {
		t.Fatalf("code %d, findings %d, stderr %q", res.code, len(res.findings), res.stderr)
	}
}

func TestConfiguredSeveritiesShapeTheFirstRequestedURL(t *testing.T) {
	t.Parallel()
	f := &fakeSonar{answer: func(int) (int, any) { return 200, sonarPage(0) }}
	config := map[string]any{"base_url": "https://sq.example", "project_key": "web", "severities": []any{"BLOCKER"}}
	runSonar(t, f, sonarJob(config), withSonarToken)
	want := "https://sq.example/api/issues/search?componentKeys=web&issueStatuses=OPEN,CONFIRMED&impactSeverities=BLOCKER&ps=100&p=1"
	if len(f.seen) == 0 || f.seen[0].url != want {
		t.Fatalf("requests %v, want %s", f.urls(), want)
	}
}

func forbidden() *fakeSonar {
	return &fakeSonar{answer: func(int) (int, any) {
		return 403, map[string]any{"errors": []any{map[string]any{"msg": "forbidden"}}}
	}}
}

func TestForbiddenStatusExitsOneAndNamesTheStatusOnStderr(t *testing.T) {
	t.Parallel()
	res := runSonar(t, forbidden(), sonarJob(sonarConfig), withSonarToken)
	if res.code != 1 || !strings.Contains(res.stderr, "403") {
		t.Fatalf("code %d, stderr %q", res.code, res.stderr)
	}
}

func TestForbiddenStatusWritesNoOutFile(t *testing.T) {
	t.Parallel()
	res := runSonar(t, forbidden(), sonarJob(sonarConfig), withSonarToken)
	if res.wrote {
		t.Fatal("a findings file was written after a 403")
	}
}

func neverCalled(t *testing.T) *fakeSonar {
	return &fakeSonar{answer: func(int) (int, any) {
		t.Error("the adapter made a request")
		return 200, sonarPage(0)
	}}
}

func TestConfigWithoutProjectKeyExitsOneAndNeverCallsFetch(t *testing.T) {
	t.Parallel()
	f := neverCalled(t)
	res := runSonar(t, f, sonarJob(sonarWithout("project_key")), withSonarToken)
	if res.code != 1 || len(f.seen) != 0 || !strings.Contains(res.stderr, "project_key") {
		t.Fatalf("code %d, requests %v, stderr %q", res.code, f.urls(), res.stderr)
	}
}

func TestMissingSonarTokenExitsOneAndNeverCallsFetch(t *testing.T) {
	t.Parallel()
	f := neverCalled(t)
	res := runSonar(t, f, sonarJob(sonarConfig), nil)
	if res.code != 1 || len(f.seen) != 0 || !strings.Contains(res.stderr, "SONAR_TOKEN") {
		t.Fatalf("code %d, requests %v, stderr %q", res.code, f.urls(), res.stderr)
	}
}

func TestOKBodyWithoutAnIssuesListExitsOneInsteadOfRaising(t *testing.T) {
	t.Parallel()
	f := &fakeSonar{answer: func(int) (int, any) {
		return 200, map[string]any{"paging": map[string]any{"pageIndex": 1, "pageSize": 100, "total": 0}}
	}}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if res.code != 1 || res.wrote {
		t.Fatalf("code %d, wrote %v", res.code, res.wrote)
	}
}

func TestConfigWithoutBaseURLExitsOneAndNeverCallsFetch(t *testing.T) {
	t.Parallel()
	f := neverCalled(t)
	res := runSonar(t, f, sonarJob(sonarWithout("base_url")), withSonarToken)
	if res.code != 1 || len(f.seen) != 0 || !strings.Contains(res.stderr, "base_url") {
		t.Fatalf("code %d, requests %v, stderr %q", res.code, f.urls(), res.stderr)
	}
}

func TestJobWithoutAConfigKeyExitsOneAndNeverCallsFetch(t *testing.T) {
	t.Parallel()
	f := neverCalled(t)
	res := runSonar(t, f, sonarJob(nil), withSonarToken)
	if res.code != 1 || len(f.seen) != 0 {
		t.Fatalf("code %d, requests %v", res.code, f.urls())
	}
}

func TestRequestIsABearerGetToTheSearchURLThroughTheEnvClient(t *testing.T) {
	t.Parallel()
	f := &fakeSonar{answer: func(int) (int, any) { return 200, sonarPage(1, sonarIssue("AX1")) }}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	first := "https://sq.example/api/issues/search?componentKeys=web&issueStatuses=OPEN,CONFIRMED&impactSeverities=HIGH,BLOCKER&ps=100&p=1"
	if !reflect.DeepEqual(f.seen, []seen{{"GET", first, "Bearer tok"}}) || !res.wrote {
		t.Fatalf("requests %v, wrote %v", f.seen, res.wrote)
	}
}

func TestIssueWithoutAKeyFailsTheRunWithoutFindings(t *testing.T) {
	t.Parallel()
	f := &fakeSonar{answer: func(int) (int, any) { return 200, sonarPage(1, map[string]any{"message": "no key"}) }}
	res := runSonar(t, f, sonarJob(sonarConfig), withSonarToken)
	if res.code != 1 || res.wrote {
		t.Fatalf("code %d, wrote %v", res.code, res.wrote)
	}
}

func TestUnknownFlagIsAUsageErrorAndMissingJobAndOutFail(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]int{
		"job --bogus x":      2,
		"job --out f":        1,
		"job --job {}":       1,
		"job --job [] --out": 2,
		"nonsense":           2,
	} {
		env, _ := testEnv(withSonarToken, nil)
		if got := adapter.Main("sonarqube", strings.Fields(args), env); got != want {
			t.Errorf("%q exited %d, want %d", args, got, want)
		}
	}
}
