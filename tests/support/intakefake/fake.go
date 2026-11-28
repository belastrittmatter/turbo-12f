// Package intakefake is a fake forge for the intake adapters: the issues endpoints of
// GitHub and GitLab and the project, task and sub-task endpoints of Asana, as http.Handlers.
// The unit tier serves them in-process (httpfake.Client), the integration and e2e tiers
// behind httptest.NewServer.
package intakefake

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Request is one call the adapter made: the decoded path and the first value of each query key.
type Request struct {
	Method, Path string
	Query        map[string]string
}

type recorder struct {
	mu       sync.Mutex
	requests []Request
}

func (r *recorder) record(req *http.Request) url.Values {
	query := req.URL.Query()
	flat := map[string]string{}
	for k, v := range query {
		flat[k] = v[0]
	}
	r.mu.Lock()
	r.requests = append(r.requests, Request{Method: req.Method, Path: req.URL.Path, Query: flat})
	r.mu.Unlock()
	return query
}

// Requests are the calls made so far, in order.
func (r *recorder) Requests() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Request(nil), r.requests...)
}

func send(w http.ResponseWriter, status int, body any) {
	data, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(data)
}

func intParam(query url.Values, key string, fallback int) int {
	if v, err := strconv.Atoi(query.Get(key)); err == nil {
		return v
	}
	return fallback
}

func window(items []any, start, size int) []any {
	if start > len(items) {
		start = len(items)
	}
	end := min(start+size, len(items))
	return append([]any{}, items[start:end]...)
}

// Issues is the issues endpoint of GitHub (/repos/o/r/issues, with the dependency listing of
// each issue under it) and of GitLab (/api/v4/projects/g/sub/p/issues).
type Issues struct {
	recorder
	// Items are the listed issues, as the forge would return them.
	Items []any
	// Status, when not zero, is the answer to every call; FailPage answers 500 for that page.
	Status, FailPage int
	// BlockedBy is the dependency listing of an issue number.
	BlockedBy map[string][]any
}

var blockedByPath = regexp.MustCompile(`^/repos/o/r/issues/(\d+)/dependencies/blocked_by$`)

func (f *Issues) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	query := f.record(r)
	page := intParam(query, "page", 1)
	status := f.Status
	if f.FailPage == page {
		status = 500
	}
	if status != 0 {
		send(w, status, map[string]any{"message": "boom"})
		return
	}
	if m := blockedByPath.FindStringSubmatch(r.URL.Path); m != nil {
		if list, ok := f.BlockedBy[m[1]]; ok {
			send(w, 200, list)
			return
		}
	}
	if r.URL.Path == "/repos/o/r/issues" || r.URL.Path == "/api/v4/projects/g/sub/p/issues" {
		size := intParam(query, "per_page", 30)
		send(w, 200, window(f.Items, (page-1)*size, size))
		return
	}
	send(w, 404, map[string]any{"message": "not found"})
}

// Asana is the project task list, the sub-task lists and the task endpoints of Asana, for
// project P1. Asana pages by offset; a call with a page parameter is refused.
type Asana struct {
	recorder
	mu    sync.Mutex
	Tasks []any
	// Subtasks are the children of a task gid.
	Subtasks map[string][]any
	// FailOffset, when not nil, answers 500 for the page that starts at that offset.
	FailOffset *int
	// Status, when not zero, is the answer to every call.
	Status int
}

func (f *Asana) page(items []any, query url.Values) (int, any) {
	size := intParam(query, "limit", 20)
	start := intParam(query, "offset", 0)
	if f.FailOffset != nil && start == *f.FailOffset {
		return 500, map[string]any{"errors": []any{map[string]any{"message": "boom"}}}
	}
	body := map[string]any{"data": window(items, start, size), "next_page": nil}
	if start+size < len(items) {
		body["next_page"] = map[string]any{"offset": strconv.Itoa(start + size)}
	}
	return 200, body
}

func (f *Asana) every() []any {
	all := append([]any(nil), f.Tasks...)
	for _, children := range f.Subtasks {
		all = append(all, children...)
	}
	return all
}

func (f *Asana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	query := f.record(r)
	notFound := map[string]any{"errors": []any{map[string]any{"message": "not found"}}}
	if query.Has("page") {
		send(w, 400, map[string]any{"errors": []any{map[string]any{"message": "Asana pages by offset"}}})
		return
	}
	if f.Status != 0 {
		send(w, f.Status, map[string]any{"errors": []any{map[string]any{"message": "no"}}})
		return
	}
	_, path, _ := strings.Cut(r.URL.Path, "/api/1.0")
	var segs []string
	for s := range strings.SplitSeq(path, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	switch {
	case r.Method == "GET" && len(segs) == 3 && segs[0] == "projects" && segs[2] == "tasks":
		if segs[1] != "P1" {
			send(w, 404, notFound)
			return
		}
		status, body := f.page(f.Tasks, query)
		send(w, status, body)
		return
	case r.Method == "GET" && len(segs) == 3 && segs[0] == "tasks" && segs[2] == "subtasks":
		status, body := f.page(f.Subtasks[segs[1]], query)
		send(w, status, body)
		return
	}
	var found map[string]any
	for _, raw := range f.every() {
		if task, ok := raw.(map[string]any); ok && len(segs) >= 2 && task["gid"] == segs[1] {
			found = task
			break
		}
	}
	switch {
	case r.Method == "GET" && len(segs) == 2 && found != nil:
		send(w, 200, map[string]any{"data": found})
	case r.Method == "POST" && len(segs) == 3 && segs[2] == "stories":
		send(w, 201, map[string]any{"data": map[string]any{"gid": "s1"}})
	case r.Method == "PUT" && len(segs) == 2 && found != nil:
		found["completed"] = true
		send(w, 200, map[string]any{"data": found})
	default:
		send(w, 404, notFound)
	}
}
