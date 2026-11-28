package jobs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

var adapterBin string

// TestMain builds the program the tests run: t12-adapter, called `<adapter> job --job JSON ...`.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-jobs-e2e-")
	if err != nil {
		panic(err)
	}
	adapterBin = filepath.Join(dir, "t12-adapter")
	if out, err := exec.Command("go", "build", "-o", adapterBin, "../../../cmd/t12-adapter").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// run starts the built adapter. extraEnv entries replace the same names of the test's own
// environment; PATH is prepended to when given as "PATH+=dir".
func run(t *testing.T, extraEnv []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(adapterBin, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	for _, kv := range extraEnv {
		if dir, ok := strings.CutPrefix(kv, "PATH+="); ok {
			cmd.Env[0] = "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, out.String(), errb.String()
}

func jobJSON(t *testing.T, job any) string {
	t.Helper()
	data, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func titles(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Findings []struct{ Title string } `json:"findings"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	var got []string
	for _, f := range file.Findings {
		got = append(got, f.Title)
	}
	return got
}

func TestSonarqubeProgramWithoutBaseURLExitsOneNamingItAndWritesNoFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.json")
	code, _, stderr := run(t, []string{"SONAR_TOKEN=tok"}, "sonarqube", "job", "--job", "{}", "--out", out)
	if code != 1 || !strings.Contains(stderr, "base_url") || exists(out) {
		t.Fatalf("exit %d, stderr %q, findings file %v", code, stderr, exists(out))
	}
}

func TestSonarqubeProgramWritesTheFindingsFileThePythonAdapterWrote(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "{}", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"issues": []any{map[string]any{"key": "AX1", "message": "Message AX1", "rule": "python:S1481", "component": "web:src/app.py", "line": 7}},
			"paging": map[string]any{"total": 1}})
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "findings.json")
	job := map[string]any{"name": "sonar", "adapter": "sonarqube", "config": map[string]any{"base_url": server.URL, "project_key": "web"}}
	code, _, stderr := run(t, []string{"SONAR_TOKEN=tok"}, "sonarqube", "job", "--job", jobJSON(t, job),
		"--repo", "acme/web", "--commit", "abc123", "--home", t.TempDir(), "--out", out)
	got, _ := os.ReadFile(out)
	want := `{"findings":[{"fingerprint":"sonar:AX1","title":"Message AX1","detail":"python:S1481\nweb:src/app.py\n7","url":"` +
		server.URL + `/project/issues?id=web&open=AX1"}]}`
	if code != 0 || string(got) != want {
		t.Fatalf("exit %d (%s), file %s", code, stderr, got)
	}
}

func TestSonarqubeProgramWithTheWrongTokenExitsOneAndWritesNoFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "{}", http.StatusUnauthorized)
	}))
	defer server.Close()
	out := filepath.Join(t.TempDir(), "findings.json")
	job := map[string]any{"name": "sonar", "adapter": "sonarqube", "config": map[string]any{"base_url": server.URL, "project_key": "web"}}
	code, _, stderr := run(t, []string{"SONAR_TOKEN=wrong"}, "sonarqube", "job", "--job", jobJSON(t, job), "--out", out)
	if code != 1 || !strings.Contains(stderr, "401") || exists(out) {
		t.Fatalf("exit %d, stderr %q, findings file %v", code, stderr, exists(out))
	}
}

func TestSentryProgramWithoutATokenOrAnOrgExitsOneAndWritesNoFile(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "findings.json")
	for name, c := range map[string]struct {
		config map[string]any
		env    []string
		stderr string
	}{
		"no token": {map[string]any{"org": "acme", "project_id": 42, "min_events": 3}, nil, "SENTRY_TOKEN"},
		"no org":   {map[string]any{"project_id": 42, "min_events": 3}, []string{"SENTRY_TOKEN=tok"}, "org"},
	} {
		job := map[string]any{"name": "errors", "adapter": "sentry", "config": c.config}
		code, _, stderr := run(t, c.env, "sentry", "job", "--job", jobJSON(t, job), "--repo", dir, "--commit", "abc123", "--home", dir, "--out", out)
		if code != 1 || !strings.Contains(stderr, c.stderr) || exists(out) {
			t.Errorf("%s: exit %d, stderr %q, findings file %v", name, code, stderr, exists(out))
		}
	}
}

func TestProgramUsageErrorsExitTwoAndMissingArgumentsExitOne(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		args []string
		want int
	}{
		"unknown adapter": {[]string{"nothing", "job"}, 2},
		"unknown flag":    {[]string{"sonarqube", "job", "--bogus", "x"}, 2},
		"no subcommand":   {[]string{"sentry"}, 2},
		"no --job":        {[]string{"cubic", "job", "--out", filepath.Join(dir, "o")}, 1},
		"no --out":        {[]string{"sentry", "job", "--job", "{}"}, 1},
	} {
		if code, _, stderr := run(t, nil, c.args...); code != c.want {
			t.Errorf("%s: exit %d, want %d (%s)", name, code, c.want, stderr)
		}
	}
}

func TestCubicProgramStartsTheRealProcessesFoundOnPath(t *testing.T) {
	report := `{"issues": [{"priority": "P1", "file": "src/a.py", "line": 3, "title": "Null deref", "description": "x is None"}]}`
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	repo := filepath.Join(root, "repo")
	for _, dir := range []string{bin, repo} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"git": "exit 0", "cubic": "echo '" + report + "'\nexit 1"} {
		if err := exefile.Write(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(root, "findings.json")
	job := map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{"since": "abc"}}
	code, _, stderr := run(t, []string{"PATH+=" + bin}, "cubic", "job", "--job", jobJSON(t, job),
		"--repo", repo, "--commit", "def", "--home", root, "--out", out)
	if code != 0 || strings.Join(titles(t, out), "|") != "[P1] Null deref" {
		t.Fatalf("exit %d (%s)", code, stderr)
	}
}

func TestCubicProgramReviewsTwiceOnARealRepoAndSkipsTheCommitItAlreadyReviewed(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		if exists(repo) {
			cmd.Dir = repo
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main", repo)
	var commits []string
	for _, name := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", ".")
		git("commit", "-q", "-m", name)
		commits = append(commits, git("rev-parse", "HEAD"))
	}
	calls := filepath.Join(root, "calls")
	cubic := filepath.Join(root, "cubic")
	script := "#!/bin/sh\necho \"$(git rev-parse \"$3\")\" >> '" + calls + "'\n" +
		`echo '{"issues": [{"priority": "P2", "file": "f.go", "title": "Unused", "description": "d"}]}'` + "\nexit 1\n"
	if err := exefile.Write(cubic, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	out := filepath.Join(root, "findings.json")
	job := jobJSON(t, map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{"since": commits[0], "cubic": cubic}})
	review := func(commit string) {
		t.Helper()
		if code, _, stderr := run(t, nil, "cubic", "job", "--job", job, "--repo", repo, "--commit", commit, "--home", home, "--out", out); code != 0 {
			t.Fatalf("review of %s exited %d: %s", commit, code, stderr)
		}
	}
	review(commits[1])
	review(commits[2])
	review(commits[2])
	data, _ := os.ReadFile(calls)
	if got := strings.Fields(string(data)); len(got) != 2 || got[0] != commits[0] || got[1] != commits[1] {
		t.Fatalf("cubic reviewed against %v, want [%s %s]", got, commits[0], commits[1])
	}
	if got := titles(t, out); len(got) != 0 {
		t.Fatalf("the repeated commit reported %v", got)
	}
	if list := git("worktree", "list"); strings.Count(list, "\n") != 0 {
		t.Fatalf("worktrees left behind:\n%s", list)
	}
	if branches := git("branch", "--list", "t12-job/*"); branches != "" {
		t.Fatalf("base branch left behind: %s", branches)
	}
}

func TestCubicProgramWithoutARecordedCommitOrSinceExitsOneAndWritesNoFile(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "findings.json")
	job := map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{}}
	code, _, stderr := run(t, nil, "cubic", "job", "--job", jobJSON(t, job), "--repo", root, "--commit", "def", "--home", root, "--out", out)
	if code != 1 || exists(out) || exists(filepath.Join(root, "jobs")) {
		t.Fatalf("exit %d (%s), findings file %v", code, stderr, exists(out))
	}
}
