// Package contextcreator holds the end-to-end tests of t12-cc: the built binaries (t12-cc, t12, the fake omp
// and the fake model that answers it), a real git repo with a .t12/project.json, and no network.
package contextcreator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
	"github.com/huyle-gradion/turbo-12f/tests/support/verifyskill"
)

var bins struct{ cc, t12, fakeomp, delegate string }

func TestMain(m *testing.M) {
	// The state homes of the tests are made under the private temp folder; the binaries are not.
	dir, err := os.MkdirTemp("", "t12-e2e-cc-")
	if err != nil {
		panic(err)
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", dir,
		"github.com/huyle-gradion/turbo-12f/cmd/t12", "github.com/huyle-gradion/turbo-12f/cmd/t12-cc",
		"github.com/huyle-gradion/turbo-12f/tests/support/bin/fakeomp", "github.com/huyle-gradion/turbo-12f/tests/support/bin/ccdelegate")
	if out, err := build.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("go build: %v\n%s", err, out))
	}
	bins.cc, bins.t12 = filepath.Join(dir, "t12-cc"), filepath.Join(dir, "t12")
	bins.fakeomp, bins.delegate = filepath.Join(dir, "fakeomp"), filepath.Join(dir, "ccdelegate")
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// project is a project repo of the project chatbridge (paths chatbridge/**), a state home bound to it with
// `t12 init`, and a fake omp whose model is tests/support/ccfake.
type project struct {
	t     *testing.T
	Root  string
	Repo  string
	Home  string
	H     record.Home
	Queue string
	Log   string
	Fake  string
	env   []string
}

func newProject(t *testing.T, knobs ...string) *project {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := recordtest.New(t)
	p := &project{t: t, Root: root, Repo: filepath.Join(root, "repo"), Home: h.Dir, H: h, Queue: filepath.Join(root, "queue"),
		Log: filepath.Join(root, "omp.log"), Fake: filepath.Join(root, "ccfake")}
	if err := os.MkdirAll(p.Fake, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main", p.Repo)
	git(t, p.Repo, "config", "user.name", "Opener")
	git(t, p.Repo, "config", "user.email", "opener@example.com")
	profileJSON, _ := json.Marshal(map[string]any{"version": 3, "name": "toy", "projects": map[string]any{
		"chatbridge": map[string]any{"paths": []any{"chatbridge/**"},
			"tiers":  map[string]any{"unit": map[string]any{"command": []any{"true"}, "globs": []any{"chatbridge/tests/**"}}},
			"static": []any{map[string]any{"name": "ok", "command": []any{"true"}}}},
	}})
	write(t, filepath.Join(p.Repo, ".t12/project.json"), string(profileJSON))
	write(t, filepath.Join(p.Repo, "chatbridge/README.md"), "chatbridge\n")
	prof, err := profile.Parse(profileJSON)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.Repo, filepath.FromSlash(verifyskill.Path)), verifyskill.Text)
	write(t, filepath.Join(p.Repo, filepath.FromSlash(prof.VerifySkillDir(prof.Projects["chatbridge"].Paths)), "SKILL.md"), verifyskill.Text)
	git(t, p.Repo, "add", ".")
	git(t, p.Repo, "commit", "-qm", "base")
	p.env = append(append(os.Environ(), recordtest.Env(h)...), "FAKE_OMP_DELEGATE="+bins.delegate, "FAKE_OMP_LOG="+p.Log, "FAKE_OMP_COST=0.01", "CCFAKE_DIR="+p.Fake,
		"T12_TIMED_LOCK="+filepath.Join(root, "timed.lock"), "USER=someone")
	p.env = append(p.env, knobs...)
	p.run(bins.t12, "", "init", "--repo", p.Repo, "--home", p.Home)
	return p
}

// result is one command's outcome.
type result struct {
	Code           int
	Stdout, Stderr string
}

func (r result) out() string { return r.Stdout + r.Stderr }

func (p *project) exec(program, stdin string, args ...string) result {
	p.t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = p.Root
	cmd.Env = p.env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		p.t.Fatal(err)
	}
	return result{code, stdout.String(), stderr.String()}
}

// run runs a program and fails the test when it does not exit 0.
func (p *project) run(program, stdin string, args ...string) result {
	p.t.Helper()
	r := p.exec(program, stdin, args...)
	if r.Code != 0 {
		p.t.Fatalf("%s %v exited %d:\n%s", filepath.Base(program), args, r.Code, r.out())
	}
	return r
}

// cc runs t12-cc with the shared flags: the state home and the fake omp.
func (p *project) cc(stdin string, args ...string) result {
	p.t.Helper()
	return p.run(bins.cc, stdin, p.ccArgs(args)...)
}

func (p *project) ccArgs(args []string) []string {
	return append(args, "--home", p.Home, "--omp-cmd", bins.fakeomp)
}

func (p *project) conversation() string {
	p.t.Helper()
	docs, err := p.H.DB.ListDocs(context.Background(), contextcreator.StateKind, "")
	if err != nil || len(docs) != 1 {
		p.t.Fatalf("conversations: %d %v", len(docs), err)
	}
	return docs[0].Key
}

// state is the conversation's state document.
func (p *project) state(id string) map[string]any {
	p.t.Helper()
	doc, err := p.H.DB.GetDoc(context.Background(), contextcreator.StateKind, id)
	if err != nil {
		p.t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(doc.Data, &st); err != nil {
		p.t.Fatal(err)
	}
	return st
}

// setenv sets (or, with "", clears) one variable for the commands that follow.
func (p *project) setenv(key, value string) {
	p.env = append(p.env, key+"="+value)
}

// events reads the conversation's event log.
func (p *project) events(id string) []map[string]any {
	p.t.Helper()
	lines, err := p.H.DB.ReadLog(context.Background(), "context:"+id+":events", 0, 0)
	if err != nil {
		p.t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range lines {
		var ev map[string]any
		if err := json.Unmarshal(l.Line, &ev); err != nil {
			p.t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}
