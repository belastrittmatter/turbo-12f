package intake

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestAnIssueIsTakenKeptCurrentAndWithdrawnFromTheQueue(t *testing.T) {
	t.Parallel()
	forge := newIssues(issue(12, goodBody), issue(13, "no criteria here"))
	base := serve(t, forge)
	tmp := t.TempDir()
	h := recordtest.New(t)
	out, home := filepath.Join(tmp, "queue"), h.Dir
	env := append([]string{"GITHUB_TOKEN=t"}, recordtest.Env(h)...)
	intake := func() result {
		t.Helper()
		res := adapter(t, "", env, "github-issues", "intake", "--out-dir", out, "--home", home,
			"--api-base", base, "--repo", "o/r", "--label", "factory")
		if res.code != 0 {
			t.Fatal(res)
		}
		return res
	}

	res := intake()
	path := filepath.Join(out, "gh-12.json")
	got := strings.Split(strings.TrimSpace(res.stdout), "\n")
	wantSkip := "skipped gh-13: no \"Acceptance criteria\" heading with a \"- \" list under it; " +
		"Touches must list relative paths inside the repo, got none"
	if len(got) != 2 || got[0] != "wrote gh-12: "+path || got[1] != wantSkip {
		t.Errorf("stdout = %q", got)
	}
	if !reflect.DeepEqual(files(t, out), []string{"gh-12.json"}) {
		t.Errorf("files = %v", files(t, out))
	}
	var task map[string]any
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &task); err != nil || task["id"] != "gh-12" || !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("task file %q: %v", data, err)
	}

	if res := intake(); !strings.Contains(res.stdout, "unchanged gh-12") {
		t.Errorf("rerun: %s", res)
	}

	// The run starts: the task is left alone even when the issue goes away.
	if err := model.SaveRun(h, model.Run{"version": model.Version, "task_id": "gh-12", "phase": "ready"}); err != nil {
		t.Fatal(err)
	}
	forge.Items = nil
	if res := intake(); !strings.Contains(res.stdout, "has-run gh-12: no longer listed, left alone") ||
		len(files(t, out)) != 1 {
		t.Errorf("a started run: %s", res)
	}
	if _, err := h.DB.ExecIdem(context.Background(), `DELETE FROM runs WHERE id = $1`, "gh-12"); err != nil {
		t.Fatal(err)
	}
	if res := intake(); !strings.Contains(res.stdout, "withdrawn gh-12: "+path) || len(files(t, out)) != 0 {
		t.Errorf("withdrawal: %s", res)
	}
}

func TestAFailedListingExits1AndWritesNothing(t *testing.T) {
	t.Parallel()
	forge := newIssues(issue(1, goodBody))
	forge.Status = 500
	base := serve(t, forge)
	out := filepath.Join(t.TempDir(), "queue")
	res := adapter(t, "", []string{"GITHUB_TOKEN=t"}, "github-issues", "intake", "--out-dir", out,
		"--api-base", base, "--repo", "o/r", "--label", "factory")
	if res.code != 1 || !strings.Contains(res.stderr, "returned 500") || !strings.Contains(res.stderr, "nothing written") {
		t.Errorf("%s", res)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("the queue directory exists: %v", err)
	}
}

func TestTheAdapterCannotRunExits2(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "queue")
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"no token", nil, []string{"github-issues", "intake", "--out-dir", out, "--repo", "o/r", "--label", "factory"}, "GITHUB_TOKEN is not set"},
		{"no label", []string{"GITHUB_TOKEN=t"}, []string{"github-issues", "intake", "--out-dir", out, "--repo", "o/r"}, "without a label"},
		{"no out-dir", []string{"GITHUB_TOKEN=t"}, []string{"github-issues", "intake", "--repo", "o/r", "--label", "x"}, "out-dir"},
		{"an unknown flag", []string{"GITHUB_TOKEN=t"}, []string{"github-issues", "intake", "--out-dir", out, "--nope"}, "nope"},
		{"no command", nil, []string{"github-issues"}, "intake"},
		{"another command", nil, []string{"github-issues", "sync", "--out-dir", out}, "intake"},
		{"no asana project", []string{"ASANA_TOKEN=t"}, []string{"asana-tasks", "intake", "--out-dir", out, "--tag", "x"}, "--project and --tag"},
		{"no gitlab token", nil, []string{"gitlab-issues", "intake", "--out-dir", out, "--repo", "g/p", "--label", "x"}, "GITLAB_TOKEN is not set"},
		{"a profile that names another adapter", []string{"GITHUB_TOKEN=t"}, []string{"github-issues", "intake", "--out-dir", out, "--repo-config", writeProfile(t, "gitlab-issues")}, "does not name 'github-issues'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := adapter(t, "", tc.env, tc.args...)
			if res.code != 2 || !strings.Contains(res.stderr, tc.want) || res.stdout != "" {
				t.Errorf("%s\nwant exit 2 and %q", res, tc.want)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("the queue directory exists")
			}
		})
	}
}

func writeProfile(t *testing.T, adapterName string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.json")
	text := `{"version": 3, "intake": {"adapter": "` + adapterName + `", "repo": "o/r", "label": "factory"}}`
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheProfileDecidesWhatToListByRepoConfig(t *testing.T) {
	t.Parallel()
	base := serve(t, newIssues(issue(4, goodBody)))
	out := filepath.Join(t.TempDir(), "queue")
	res := adapter(t, "", []string{"GITHUB_TOKEN=t"}, "github-issues", "intake", "--out-dir", out,
		"--api-base", base, "--repo-config", writeProfile(t, "github-issues"))
	if res.code != 0 || !reflect.DeepEqual(files(t, out), []string{"gh-4.json"}) {
		t.Errorf("%s", res)
	}
}

func TestTheProfileDecidesWhatToListByTheCommittedTrunk(t *testing.T) {
	t.Parallel()
	base := serve(t, newIssues(issue(4, goodBody)))
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "project")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(repo, ".t12", "project.json")
	committed := `{"version": 3, "intake": {"adapter": "github-issues", "repo": "o/r", "label": "factory"}}`
	if err := os.WriteFile(profile, []byte(committed), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "-c", "user.email=t@example.com", "-c", "user.name=T", "commit", "-qm", "profile")
	// The working tree says another repo; only the committed profile counts.
	other := `{"version": 3, "intake": {"adapter": "github-issues", "repo": "x/y", "label": "uncommitted"}}`
	if err := os.WriteFile(profile, []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "queue")
	res := adapter(t, "", []string{"GITHUB_TOKEN=t"}, "github-issues", "intake", "--out-dir", out,
		"--api-base", base, "--trunk-repo", repo, "--trunk", "main")
	if res.code != 0 || !reflect.DeepEqual(files(t, out), []string{"gh-4.json"}) {
		t.Errorf("%s", res)
	}
	res = adapter(t, "", []string{"GITHUB_TOKEN=t"}, "github-issues", "intake", "--out-dir", out,
		"--api-base", base, "--trunk-repo", repo, "--trunk", "nope")
	if res.code != 2 || !strings.Contains(res.stderr, "branch 'nope' does not exist in "+repo) {
		t.Errorf("%s", res)
	}
}

func TestAGitLabIssueIsTakenWithItsDependsOnLine(t *testing.T) {
	t.Parallel()
	forge := newIssues()
	forge.Items = []any{map[string]any{"iid": 7, "title": "Fix greet", "description": goodBody + "Depends on: #3, gl-4\n",
		"labels": []any{"factory"}, "web_url": "https://gitlab.example/g/sub/p/-/issues/7"}}
	base := serve(t, forge)
	out := filepath.Join(t.TempDir(), "queue")
	res := adapter(t, "", []string{"GITLAB_TOKEN=t", "GITLAB_URL=" + base + "/"}, "gitlab-issues", "intake",
		"--out-dir", out, "--repo", "g/sub/p", "--label", "factory")
	if res.code != 0 {
		t.Fatal(res)
	}
	var task map[string]any
	data, _ := os.ReadFile(filepath.Join(out, "gl-7.json"))
	if err := json.Unmarshal(data, &task); err != nil || !reflect.DeepEqual(task["depends_on"], []any{"gl-3", "gl-4"}) {
		t.Errorf("task %s: %v", data, err)
	}
}

func TestAnAsanaTaskWithSubTasksIsTakenAsItsSubTasks(t *testing.T) {
	t.Parallel()
	html := func(item string) string {
		return "<body><h2>Acceptance criteria</h2><ul><li>" + item + "</li></ul>Touches: a.py</body>"
	}
	task := func(gid string) map[string]any {
		return map[string]any{"gid": gid, "name": "T" + gid, "html_notes": html("works " + gid), "completed": false,
			"permalink_url": "https://app.asana.example/0/P1/" + gid, "tags": []any{map[string]any{"name": "factory"}}}
	}
	forge := newAsana(task("111"))
	forge.Subtasks = map[string][]any{"111": {task("201"), task("202")}}
	base := serve(t, forge)
	out := filepath.Join(t.TempDir(), "queue")
	res := adapter(t, "", []string{"ASANA_TOKEN=t"}, "asana-tasks", "intake", "--out-dir", out,
		"--project", "P1", "--tag", "factory", "--api-base", base+"/api/1.0")
	if res.code != 0 {
		t.Fatal(res)
	}
	if !strings.Contains(res.stdout, "skipped as-111: it has 2 sub-issue(s)") ||
		!reflect.DeepEqual(files(t, out), []string{"as-201.json", "as-202.json"}) {
		t.Errorf("%s\nfiles %v", res, files(t, out))
	}
	var got map[string]any
	data, _ := os.ReadFile(filepath.Join(out, "as-201.json"))
	if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got["acceptance_criteria"], []any{"works 201"}) {
		t.Errorf("task %s: %v", data, err)
	}
}

func TestSpecCheckJudgesADraftBeforeItIsFiled(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "old.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(goodBody, "Touches: greet.py", "Touches: src/old.py, src/new.py", 1)
	res := adapter(t, body, nil, "spec-check", "--repo-root", root)
	want := "{\n  \"ok\": true,\n  \"refusals\": [],\n  \"warnings\": [],\n  \"new_files\": [\n    \"src/new.py\"\n  ]\n}\n"
	if res.code != 0 || res.stdout != want {
		t.Errorf("a ready draft: %s", res)
	}
	res = adapter(t, "### Open questions\n- which?\n", nil, "spec-check")
	var out struct {
		OK       bool
		Refusals []string
	}
	if err := json.Unmarshal([]byte(res.stdout), &out); err != nil || res.code != 1 || out.OK || len(out.Refusals) != 3 {
		t.Errorf("a refused draft: %s", res)
	}
	path := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(path, []byte(goodBody+"Depends on: #3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := adapter(t, "", nil, "spec-check", path); res.code != 1 {
		t.Errorf("a Depends on line on github: %s", res)
	}
	if res := adapter(t, "", nil, "spec-check", path, "--forge", "gitlab"); res.code != 0 {
		t.Errorf("a Depends on line on gitlab: %s", res)
	}
	if res := adapter(t, "", nil, "spec-check", "--forge", "svn"); res.code != 2 {
		t.Errorf("an unknown forge: %s", res)
	}
}
