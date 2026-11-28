// Package forgefake is a fake GitHub, GitLab, Bitbucket and Asana API, one http.Handler each,
// that records the requests it gets. The delivery tests serve the same handlers three ways:
// in-process through httpfake (unit), behind httptest.NewServer (integration) and behind a
// real listener for the built binary (e2e).
package forgefake

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Candidate is the commit the run staged; OtherHead is another commit.
var (
	Candidate = strings.Repeat("a", 40)
	OtherHead = strings.Repeat("b", 40)
)

// Request is one call the fake got. Payload is the decoded JSON body, nil when it had none.
type Request struct {
	Method, Path string
	// Query is the raw query string; Auth the Authorization header.
	Query, Auth string
	Payload     map[string]any
}

// Fake is a handler that remembers its requests.
type Fake interface {
	http.Handler
	// Requests are the calls so far, in order.
	Requests() []Request
	// Hangs reports whether the fake would answer r only after Scenario.CreateDelay, so a
	// harness with no real clock can fail the call as a timeout would.
	Hangs(r *http.Request) bool
}

// Existing is a change request the forge already has for the branch. Target is the base
// the forge lists it under (default main).
type Existing struct {
	Number int
	Head   string
	Target string
}

// Scenario shapes a GitHub, GitLab or Bitbucket fake. The zero value is a forge where the
// branch is pushed and no change request exists.
type Scenario struct {
	BranchMissing  bool
	ProjectMissing bool
	// BranchStatus is the status reading the branch answers with instead of 200 or 404.
	BranchStatus int
	// ListGarbage makes the list of change requests answer 200 with a JSON string.
	ListGarbage bool
	// ListStatus is the status the list of change requests answers with instead of 200.
	ListStatus int
	Existing   *Existing
	// Target is the base branch the forge shows on a change request (default main).
	Target string
	// ReadbackStatus is the status reading a change request answers with instead of 200.
	ReadbackStatus int
	// ReadbackHead is the head the forge shows on a new change request (default the candidate;
	// Bitbucket shows its first 12 characters).
	ReadbackHead string
	// CreateStatus is the status of creating a change request (default 201).
	CreateStatus int
	// CreateDelay is how long creating takes.
	CreateDelay time.Duration
	// BranchTip is the head Bitbucket shows on the branch (default the candidate).
	BranchTip string
}

func (s Scenario) target() string {
	if s.Target == "" {
		return "main"
	}
	return s.Target
}

func (e Existing) target() string {
	if e.Target == "" {
		return "main"
	}
	return e.Target
}

type recorder struct {
	mu       sync.Mutex
	requests []Request
}

func (r *recorder) Requests() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Request(nil), r.requests...)
}

// record stores the call and returns its decoded body.
func (r *recorder) record(req *http.Request, path string) map[string]any {
	var payload map[string]any
	if req.Body != nil {
		_ = json.NewDecoder(req.Body).Decode(&payload)
	}
	r.mu.Lock()
	r.requests = append(r.requests, Request{Method: req.Method, Path: path, Payload: payload,
		Query: req.URL.RawQuery, Auth: req.Header.Get("Authorization")})
	r.mu.Unlock()
	return payload
}

func send(w http.ResponseWriter, status int, body any) {
	data, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// wait is the create call taking its time; it ends early when the client gives up.
func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

func (s Scenario) hangs(r *http.Request) bool {
	return r.Method == http.MethodPost && s.CreateDelay > 0
}

// number is the id at the end of a path.
func number(path string) int {
	n, _ := strconv.Atoi(path[strings.LastIndex(path, "/")+1:])
	return n
}

func (s Scenario) readbackHead(def string) string {
	switch {
	case s.Existing != nil:
		return s.Existing.Head
	case s.ReadbackHead != "":
		return s.ReadbackHead
	}
	return def
}

// GitHubURL is the prefix of the html_url the GitHub fake answers with.
const GitHubURL = "https://github.example/pr"

type gitHub struct {
	recorder
	s Scenario
}

// GitHub is a fake of the repository o/r.
func GitHub(s Scenario) Fake { return &gitHub{s: s} }

func (g *gitHub) Hangs(r *http.Request) bool { return g.s.hangs(r) }

func (g *gitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	g.record(r, path)
	s := g.s
	switch {
	case r.Method == http.MethodGet && path == "/repos/o/r":
		if s.ProjectMissing {
			send(w, 404, map[string]any{"message": "Not Found"})
			return
		}
		send(w, 200, map[string]any{"full_name": "o/r"})
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/repos/o/r/branches/"):
		if s.BranchStatus != 0 {
			send(w, s.BranchStatus, map[string]any{"message": "boom"})
			return
		}
		if s.BranchMissing {
			send(w, 404, map[string]any{"message": "Branch not found"})
			return
		}
		send(w, 200, map[string]any{"name": "factory/demo-1", "commit": map[string]any{"sha": Candidate}})
	case r.Method == http.MethodGet && path == "/repos/o/r/pulls":
		if s.ListGarbage {
			send(w, 200, "oops")
			return
		}
		if s.ListStatus != 0 {
			send(w, s.ListStatus, map[string]any{"message": "boom"})
			return
		}
		if e := s.Existing; e != nil && r.URL.Query().Get("base") == e.target() {
			send(w, 200, []any{map[string]any{"number": e.Number, "html_url": GitHubURL + "/" + strconv.Itoa(e.Number)}})
			return
		}
		send(w, 200, []any{})
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/repos/o/r/pulls/"):
		n := number(path)
		if s.ReadbackStatus != 0 {
			send(w, s.ReadbackStatus, map[string]any{"message": "boom"})
			return
		}
		send(w, 200, map[string]any{"number": n, "html_url": GitHubURL + "/" + strconv.Itoa(n),
			"head": map[string]any{"sha": s.readbackHead(Candidate)},
			"base": map[string]any{"ref": s.target()}})
	case r.Method == http.MethodPost && path == "/repos/o/r/pulls":
		if !wait(r.Context(), s.CreateDelay) {
			return
		}
		if s.CreateStatus != 0 && s.CreateStatus != 201 {
			send(w, s.CreateStatus, map[string]any{"message": "boom"})
			return
		}
		send(w, 201, map[string]any{"number": 7, "html_url": GitHubURL + "/7"})
	default:
		send(w, 404, map[string]any{"message": "not found"})
	}
}

// GitLabURL is the prefix of the web_url the GitLab fake answers with.
const GitLabURL = "https://gitlab.example/g/sub/n/-/merge_requests"

const gitLabProject = "/api/v4/projects/g%2Fsub%2Fn"

type gitLab struct {
	recorder
	s Scenario
}

// GitLab is a fake of the project g/sub/n.
func GitLab(s Scenario) Fake { return &gitLab{s: s} }

func (g *gitLab) Hangs(r *http.Request) bool { return g.s.hangs(r) }

func (g *gitLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	g.record(r, path)
	s := g.s
	switch {
	case r.Method == http.MethodGet && path == gitLabProject:
		if s.ProjectMissing {
			send(w, 404, map[string]any{"message": "404 Project Not Found"})
			return
		}
		send(w, 200, map[string]any{"path_with_namespace": "g/sub/n"})
	case r.Method == http.MethodGet && path == gitLabProject+"/repository/branches/factory%2Fdemo-1":
		if s.BranchStatus != 0 {
			send(w, s.BranchStatus, map[string]any{"message": "boom"})
			return
		}
		if s.BranchMissing {
			send(w, 404, map[string]any{"message": "404 Branch Not Found"})
			return
		}
		send(w, 200, map[string]any{"name": "factory/demo-1", "commit": map[string]any{"id": Candidate}})
	case r.Method == http.MethodGet && path == gitLabProject+"/merge_requests":
		if s.ListGarbage {
			send(w, 200, "oops")
			return
		}
		if s.ListStatus != 0 {
			send(w, s.ListStatus, map[string]any{"message": "boom"})
			return
		}
		q := r.URL.Query()
		if e := s.Existing; e != nil && q.Get("source_branch") == "factory/demo-1" && q.Get("target_branch") == e.target() {
			send(w, 200, []any{map[string]any{"iid": e.Number}})
			return
		}
		send(w, 200, []any{})
	case r.Method == http.MethodGet && strings.HasPrefix(path, gitLabProject+"/merge_requests/"):
		n := number(path)
		if s.ReadbackStatus != 0 {
			send(w, s.ReadbackStatus, map[string]any{"message": "boom"})
			return
		}
		send(w, 200, map[string]any{"iid": n, "sha": s.readbackHead(Candidate),
			"web_url": GitLabURL + "/" + strconv.Itoa(n), "target_branch": s.target()})
	case r.Method == http.MethodPost && path == gitLabProject+"/merge_requests":
		if !wait(r.Context(), s.CreateDelay) {
			return
		}
		if s.CreateStatus != 0 && s.CreateStatus != 201 {
			send(w, s.CreateStatus, map[string]any{"message": "boom"})
			return
		}
		send(w, 201, map[string]any{"iid": 7, "web_url": GitLabURL + "/7"})
	default:
		send(w, 404, map[string]any{"message": "404 Not Found"})
	}
}

// BitbucketURL is the prefix of the html link the Bitbucket fake answers with.
const BitbucketURL = "https://bitbucket.example/ws/slug/pull-requests"

const bitbucketRepo = "/2.0/repositories/ws/slug"

type bitbucket struct {
	recorder
	s Scenario
}

// Bitbucket is a fake of the repository ws/slug, API base /2.0.
func Bitbucket(s Scenario) Fake { return &bitbucket{s: s} }

func (b *bitbucket) Hangs(r *http.Request) bool { return b.s.hangs(r) }

func (b *bitbucket) pr(n int, hash string) map[string]any {
	return map[string]any{"id": n,
		"links":       map[string]any{"html": map[string]any{"href": BitbucketURL + "/" + strconv.Itoa(n)}},
		"source":      map[string]any{"commit": map[string]any{"hash": hash}},
		"destination": map[string]any{"branch": map[string]any{"name": b.s.target()}}}
}

func bitbucketError(message string) map[string]any {
	return map[string]any{"type": "error", "error": map[string]any{"message": message}}
}

func (b *bitbucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	b.record(r, path)
	s := b.s
	switch {
	case r.Method == http.MethodGet && path == bitbucketRepo:
		if s.ProjectMissing {
			send(w, 404, bitbucketError("Repository not found"))
			return
		}
		send(w, 200, map[string]any{"full_name": "ws/slug"})
	case r.Method == http.MethodGet && path == bitbucketRepo+"/refs/branches/factory/demo-1":
		if s.BranchStatus != 0 {
			send(w, s.BranchStatus, bitbucketError("boom"))
			return
		}
		if s.BranchMissing {
			send(w, 404, bitbucketError("No branch"))
			return
		}
		tip := s.BranchTip
		if tip == "" {
			tip = Candidate
		}
		send(w, 200, map[string]any{"name": "factory/demo-1", "target": map[string]any{"hash": tip}})
	case r.Method == http.MethodGet && path == bitbucketRepo+"/pullrequests":
		if s.ListGarbage {
			send(w, 200, "oops")
			return
		}
		if s.ListStatus != 0 {
			send(w, s.ListStatus, bitbucketError("boom"))
			return
		}
		q := r.URL.Query().Get("q")
		if e := s.Existing; e != nil && strings.Contains(q, `source.branch.name="factory/demo-1"`) &&
			(!strings.Contains(q, "destination.branch.name") ||
				strings.Contains(q, `destination.branch.name="`+e.target()+`"`)) {
			send(w, 200, map[string]any{"values": []any{map[string]any{"id": e.Number}}})
			return
		}
		send(w, 200, map[string]any{"values": []any{}})
	case r.Method == http.MethodGet && strings.HasPrefix(path, bitbucketRepo+"/pullrequests/"):
		if s.ReadbackStatus != 0 {
			send(w, s.ReadbackStatus, bitbucketError("boom"))
			return
		}
		send(w, 200, b.pr(number(path), s.readbackHead(Candidate[:12])))
	case r.Method == http.MethodPost && path == bitbucketRepo+"/pullrequests":
		if !wait(r.Context(), s.CreateDelay) {
			return
		}
		if s.CreateStatus != 0 && s.CreateStatus != 201 {
			send(w, s.CreateStatus, bitbucketError("boom"))
			return
		}
		send(w, 201, b.pr(7, Candidate[:12]))
	default:
		send(w, 404, bitbucketError("not found"))
	}
}

// AsanaScenario shapes the Asana fake: the task 123, open unless Completed.
type AsanaScenario struct {
	TaskMissing bool
	// ReadStatus is the status reading the task answers with instead of 200.
	ReadStatus int
	Completed  bool
	// ReadbackIncomplete makes the task read incomplete even after a PUT completed it.
	ReadbackIncomplete bool
	// CommentStatus and CompleteStatus replace the 201 of the comment and the 200 of the PUT.
	CommentStatus, CompleteStatus int
}

type asana struct {
	recorder
	state     sync.Mutex
	s         AsanaScenario
	completed bool
}

// Asana is a fake of the task 123. A PUT that completes it makes it read complete
// afterwards, unless the scenario says the read-back stays incomplete.
func Asana(s AsanaScenario) Fake { return &asana{s: s, completed: s.Completed} }

func (a *asana) Hangs(*http.Request) bool { return false }

func asanaError(message string) map[string]any {
	return map[string]any{"errors": []any{map[string]any{"message": message}}}
}

func (a *asana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	a.record(r, path)
	s := a.s
	switch {
	case r.Method == http.MethodGet && path == "/tasks/123":
		if s.TaskMissing {
			send(w, 404, asanaError("task: Not Found"))
			return
		}
		if s.ReadStatus != 0 {
			send(w, s.ReadStatus, asanaError("boom"))
			return
		}
		a.state.Lock()
		completed := a.completed && !s.ReadbackIncomplete || s.Completed
		a.state.Unlock()
		send(w, 200, map[string]any{"data": map[string]any{"gid": "123", "name": "Add greet()",
			"completed": completed, "permalink_url": "https://asana.example/123"}})
	case r.Method == http.MethodPost && path == "/tasks/123/stories":
		if s.CommentStatus != 0 && s.CommentStatus != 201 {
			send(w, s.CommentStatus, asanaError("boom"))
			return
		}
		send(w, 201, map[string]any{"data": map[string]any{"gid": "456"}})
	case r.Method == http.MethodPut && path == "/tasks/123":
		if s.CompleteStatus != 0 && s.CompleteStatus != 200 {
			send(w, s.CompleteStatus, asanaError("boom"))
			return
		}
		a.state.Lock()
		a.completed = true
		a.state.Unlock()
		send(w, 200, map[string]any{"data": map[string]any{"gid": "123", "completed": true}})
	default:
		send(w, 404, asanaError("not found"))
	}
}
