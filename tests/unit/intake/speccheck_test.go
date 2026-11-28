package intake

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// specCheck runs `spec-check --repo-root R args` on body, in a checkout that has src/old.py.
func specCheck(t *testing.T, body string, args ...string) (int, map[string]any, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "old.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	env := common.Env{Stdin: strings.NewReader(body), Stdout: &stdout, Stderr: &stderr}
	code := adapter.SpecCheckMain(append([]string{"--repo-root", root}, args...), env)
	var out map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	return code, out, stdout.String()
}

func TestAReadyDraftPassesAndNewFilesAreReported(t *testing.T) {
	t.Parallel()
	code, out, text := specCheck(t, criteriaBody+"Touches: src/old.py, src/new.py\n")
	if code != 0 || out["ok"] != true {
		t.Errorf("exit %d, %v", code, out)
	}
	equal(t, out["refusals"], []string{}, "refusals")
	equal(t, out["new_files"], []string{"src/new.py"}, "new_files")
	// json.dumps(indent=2) of Python: members in the order ok, refusals, warnings, new_files.
	want := "{\n  \"ok\": true,\n  \"refusals\": [],\n  \"warnings\": [],\n  \"new_files\": [\n    \"src/new.py\"\n  ]\n}\n"
	if text != want {
		t.Errorf("stdout = %q, want %q", text, want)
	}
}

func TestADraftIsRefusedWithEveryReason(t *testing.T) {
	t.Parallel()
	code, out, _ := specCheck(t, "### Open questions\n- which?\n")
	if code != 1 || out["ok"] != false {
		t.Errorf("exit %d, %v", code, out)
	}
	if refusals := out["refusals"].([]any); len(refusals) != 3 {
		t.Errorf("refusals = %v", refusals)
	}
}

func TestDependsOnTextDependsOnTheForge(t *testing.T) {
	t.Parallel()
	body := goodBody + "Depends on: #3\n"
	if code, _, _ := specCheck(t, body); code != 1 {
		t.Errorf("github: exit %d, want 1", code)
	}
	if code, _, _ := specCheck(t, body, "--forge", "gitlab"); code != 0 {
		t.Errorf("gitlab: exit %d, want 0", code)
	}
}

func TestSpecCheckReadsAFileAndTakesFlagsAfterIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "body.md")
	if err := os.WriteFile(path, []byte(goodBody+"Depends on: #3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	env := common.Env{Stdin: strings.NewReader("not read"), Stdout: &stdout, Stderr: &stderr}
	if code := adapter.SpecCheckMain([]string{path, "--forge", "gitlab"}, env); code != 0 {
		t.Errorf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
}

func TestSpecCheckRefusesAnUnknownForgeAndStrayWords(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--forge", "svn"}, {"a", "b"}, {"--nope"}} {
		var stdout, stderr bytes.Buffer
		env := common.Env{Stdin: strings.NewReader(goodBody), Stdout: &stdout, Stderr: &stderr}
		if code := adapter.SpecCheckMain(args, env); code != 2 || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestSpecCheckRulesAsPythonDecided(t *testing.T) {
	t.Parallel()
	// Each row is what common.spec_check of Python returned for the body.
	for _, tc := range []struct {
		name, body string
		depends    bool
		refusals   []string
		warnings   int
	}{
		{"a body of no-break spaces still reads", "###\u00a0Acceptance criteria\n-\u00a0a\nTouches:\u3000q.py", true, nil, 0},
		{"acceptance criteria followed by a letter is no heading", "### Acceptance criteriaé\n- a\nTouches: a.py", true,
			[]string{`no "Acceptance criteria" heading with a "- " list under it`}, 0},
		{"touches repr lists the bad paths", "### Acceptance criteria\n- a\nTouches: ../x, /etc, ok.py", true,
			[]string{"Touches must list relative paths inside the repo, got ['../x', '/etc']"}, 0},
		{"depends on needs ids", "### Acceptance criteria\n- a\nTouches: a.py\nDepends on: no$pe", true,
			[]string{"Depends on must be task ids or #numbers, got ['no$pe']"}, 0},
		{"an empty depends on line", "### Acceptance criteria\n- a\nTouches: a.py\nDepends on:", true,
			[]string{"Depends on must be task ids or #numbers, got none"}, 0},
		{"an open question quotes the line", "### Acceptance criteria\n- a\nTouches: a.py\nOpen question: it's \"x\"?", true,
			[]string{`open questions are left: 'Open question: it\'s "x"?'; decide them and record the choice under Decisions`}, 0},
		{"seven criteria warn", criteria(7), true, nil, 1},
		{"a long criterion", "### Acceptance criteria\n- " + strings.Repeat("é", 1001) + "\nTouches: a.py", true,
			[]string{"an acceptance criterion is longer than 1000 characters"}, 0},
	} {
		fields, refusals, warnings := adapter.SpecCheck(tc.body, "x", tc.depends)
		equal(t, orEmpty(refusals), orEmpty(tc.refusals), tc.name+": refusals")
		if len(warnings) != tc.warnings {
			t.Errorf("%s: warnings %v", tc.name, warnings)
		}
		if (fields == nil) != (tc.refusals != nil) {
			t.Errorf("%s: fields %v", tc.name, fields)
		}
	}
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func TestAMalformedSourceIsRefusedAtPrepare(t *testing.T) {
	t.Parallel()
	// The adapter's task carries `source`; prepare refuses one that is not exactly
	// {adapter, ref, url?} of words and an http(s) URL, so no adapter-made task can smuggle
	// text into a change request. NewRun is what `t12 prepare` calls.
	prof, err := profile.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	task := func(source string) map[string]any {
		var t12 map[string]any
		text := `{"id": "hand-1", "title": "t", "acceptance_criteria": ["c"], "static": [{"name": "unit", "command": ["true"]}], "source": ` + source + `}`
		if err := store.Decode([]byte(text), &t12); err != nil {
			t.Fatal(err)
		}
		return t12
	}
	for _, bad := range []string{`"o/r#1"`, `{"adapter": "a"}`, `{"adapter": "a", "ref": "r", "extra": 1}`,
		`{"adapter": "a", "ref": "has space"}`, `{"adapter": "a", "ref": 1}`,
		`{"adapter": "a", "ref": "r", "url": "javascript:alert(1)"}`, `{"adapter": "a", "ref": "r", "url": "https://x/\nCloses #1"}`} {
		_, err := model.NewRun(task(bad), "/repo", "/home", "abc", prof.Roles, model.NewRunOptions{})
		if err == nil || !strings.Contains(err.Error(), "source must be") {
			t.Errorf("source %s: %v", bad, err)
		}
	}
	run, err := model.NewRun(task(`{"adapter": "a", "ref": "r"}`), "/repo", "/home", "abc", prof.Roles, model.NewRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, run["source"], map[string]any{"adapter": "a", "ref": "r", "url": nil}, "source")
}

func TestATaskIntakeWroteIsAcceptedByPrepareWithItsSource(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.factory(list(issue(12, criteriaBody+"\nTouches: app.py\n", nil), issue(13, "no criteria", nil)))
	equal(t, c.files(), []string{"gh-12.json"}, "files")
	var task map[string]any
	if err := store.Decode([]byte(c.read("gh-12.json")), &task); err != nil {
		t.Fatal(err)
	}
	task["static"] = []any{map[string]any{"name": "unit", "command": []any{"true"}}}
	prof, err := profile.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := model.NewRun(task, "/repo", "/home", "abc", prof.Roles, model.NewRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, run["source"], map[string]any{"adapter": "github-issues", "ref": "o/r#12",
		"url": "https://github.example/o/r/issues/12"}, "source")
	equal(t, run["touches"], []string{"app.py"}, "touches")
}
