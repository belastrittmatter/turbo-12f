package rolecontext_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const request = "I want a blog for my bakery"

const answerText = "My customers read it and I write posts. A home page and one page per post. A customer opens a post from the home page. Warm colors, like a bakery. No online shop."

const turn1 = `{
  "message": "You want a blog for your bakery. I chose sensible defaults for the rest, and you can change any of them.",
  "must_haves": {"goal": {"text": "A blog for the bakery", "quote": "I want a blog for my bakery"}},
  "questions": [],
  "defaults_used": ["rss", "performance-html"],
  "change": {
    "id": "bakery-blog",
    "title": "A blog for the bakery",
    "project": "Bakery blog",
    "why": "Customers can read the bakery's news and recipes.",
    "capabilities": [
      {
        "name": "posts",
        "story": "As a customer, I want to read the bakery's posts, so that I know what is new.",
        "type": "feature",
        "requirements": [
          {
            "id": "BLOG-REQ-001", "title": "List posts", "priority": "must", "source": "said", "turn": 1,
            "text": "The blog SHALL list every published post, newest first.",
            "scenarios": [{
              "id": "BLOG-SC-001", "name": "Newest first",
              "given": ["3 posts published on 1, 2 and 3 May"],
              "when": ["a customer opens the home page"],
              "then": ["the 3 May post is listed first"]
            }, {
              "id": "BLOG-SC-002", "name": "No posts yet", "error": true,
              "given": ["no post is published"],
              "when": ["a customer opens the home page"],
              "then": ["the page says No posts yet"]
            }]
          },
          {
            "id": "BLOG-REQ-002", "title": "Feed", "priority": "could", "source": "decided for you", "decision": "rss",
            "text": "The blog SHALL offer an RSS feed of the 20 newest posts.",
            "scenarios": []
          }
        ]
      },
      {
        "name": "quality",
        "story": "As a customer, I want pages to open fast, so that I do not give up.",
        "type": "feature",
        "requirements": [{
          "id": "QUAL-REQ-001", "title": "Page speed", "priority": "should", "source": "decided for you", "decision": "performance-html",
          "text": "Pages SHALL arrive in at most 800 ms for 95 of 100 visits.",
          "scenarios": []
        }]
      }
    ],
    "glossary": [{"term": "post", "meaning": "one article the bakery publishes"}]
  }
}`

const turn2Musts = `{
  "users": {"text": "Customers read, the owner writes", "quote": "My customers read it and I write posts"},
  "pages": {"text": "A home page listing the posts; one page per post", "quote": "A home page and one page per post"},
  "core_journey": {"text": "A customer opens a post from the home page", "quote": "A customer opens a post from the home page"},
  "look": {"text": "Warm colors that feel like a bakery", "quote": "Warm colors, like a bakery"},
  "out_of_scope": {"text": "No online shop", "quote": "No online shop"}
}`

func args(t *testing.T, raw string, edits ...func(map[string]any)) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	for _, e := range edits {
		e(m)
	}
	return m
}

func withMustHaves(t *testing.T, raw string) func(map[string]any) {
	var extra map[string]any
	if err := json.Unmarshal([]byte(raw), &extra); err != nil {
		t.Fatal(err)
	}
	return func(m map[string]any) {
		mh := m["must_haves"].(map[string]any)
		maps.Copy(mh, extra)
	}
}

func set(key string, v any) func(map[string]any) { return func(m map[string]any) { m[key] = v } }

type fakeHarness struct {
	t            *testing.T
	turns        [][]map[string]any
	specs        []omprpc.Spec
	messages     [][]string
	failWith     string
	gateFailWith string
	gate         []string
	judgeFails   int
	mu           sync.Mutex
}

func (f *fakeHarness) session(spec omprpc.Spec) omprpc.Outcome {
	if tool, args := f.gateAnswer(spec.Prompt); tool != "" {
		f.mu.Lock()
		f.gate = append(f.gate, tool)
		f.mu.Unlock()
		if f.gateFailWith != "" {
			return omprpc.Outcome{Status: omprpc.StatusError, Detail: f.gateFailWith, Calls: []omprpc.Call{}}
		}
		if ok, msg, _ := spec.OnCall(tool, args); !ok {
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg, Calls: []omprpc.Call{}}
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1, Calls: []omprpc.Call{}, Usage: []omprpc.ModelUsage{{Model: "fake", Input: 10, Output: 5}}}
	}
	f.specs = append(f.specs, spec)
	n := len(f.specs) - 1
	if f.failWith != "" {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: f.failWith, Calls: []omprpc.Call{}}
	}
	if n >= len(f.turns) {
		f.t.Fatalf("session %d was not expected", n+1)
	}
	var msgs []string
	for _, a := range f.turns[n] {
		ok, msg, _ := spec.OnCall(rolecontext.ToolName, a)
		msgs = append(msgs, msg)
		if ok {
			f.messages = append(f.messages, msgs)
			return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1, Calls: []omprpc.Call{}, Usage: []omprpc.ModelUsage{{Model: "fake", Input: 100, Output: 50, CostUSD: 0.01}}}
		}
	}
	f.messages = append(f.messages, msgs)
	return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msgs[len(msgs)-1], Calls: []omprpc.Call{}}
}

func (f *fakeHarness) gateAnswer(prompt string) (string, map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	start, end := strings.Index(prompt, "<requirements>\n"), strings.Index(prompt, "\n</requirements>")
	if !strings.HasPrefix(prompt, "<change>") || start < 0 || end < start {
		return "", nil
	}
	var ids []string
	for line := range strings.SplitSeq(prompt[start+len("<requirements>\n"):end], "\n") {
		ids = append(ids, strings.SplitN(line, ":", 2)[0])
	}
	var items []any
	if strings.Contains(prompt, "`"+rolecontext.JudgeToolName+"`") {
		for i, id := range ids {
			item := map[string]any{"id": id, "verdict": "pass"}
			if i == 0 && f.judgeFails > 0 {
				item = map[string]any{"id": id, "verdict": "fail", "characteristic": "unambiguous", "reason": "say how many posts the page shows"}
			}
			items = append(items, item)
		}
		if f.judgeFails > 0 {
			f.judgeFails--
		}
		return rolecontext.JudgeToolName, map[string]any{"requirements": items, "set": map[string]any{"verdict": "pass"}}
	}
	return "", nil
}

func (f *fakeHarness) opts(harness string) rolecontext.Options {
	return rolecontext.Options{Harness: harness, Session: f.session, BunBin: "bun", RealHome: f.t.TempDir()}
}

func newHome(t *testing.T) record.Home {
	t.Helper()
	return recordtest.New(t)
}

// requestFilePaths lists every file the request holds, whatever folder it is under.
func requestFilePaths(t *testing.T, h record.Home, req string) []string {
	t.Helper()
	res, err := h.DB.Query(context.Background(), `SELECT path FROM files WHERE scope = $1 ORDER BY path`, record.RequestScope(req))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := db.Collect(res, func(r db.Row) (string, error) {
		var p string
		return p, r.Scan(&p)
	})
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func eventTypes(t *testing.T, h record.Home, req string) []string {
	t.Helper()
	evs, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_AUTHOR_NAME=x", "GIT_AUTHOR_EMAIL=x@x", "GIT_COMMITTER_NAME=x", "GIT_COMMITTER_EMAIL=x@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func projectRepo(t *testing.T, checkedOut string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("bakery\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "README.md")
	git(t, dir, "commit", "-q", "-m", "init")
	git(t, dir, "branch", "staging")
	git(t, dir, "checkout", "-q", checkedOut)
	return dir
}
