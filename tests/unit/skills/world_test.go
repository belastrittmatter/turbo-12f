package skills

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

// world is a cache folder, a profile file and a codeload stand-in on a real socket.
type world struct {
	t       *testing.T
	dir     string
	cache   string
	profile string
	server  *httptest.Server
	opt     skills.Options

	mu       sync.Mutex
	archive  []byte // served with 200; nil answers 404
	delay    time.Duration
	gap      time.Duration // between the five pieces of the body, when not zero
	requests atomic.Int32
	lastPath string
	lastUA   string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cagehost.SkipInside(t, "the archive server listens on loopback")
	w := &world{t: t, dir: t.TempDir()}
	w.cache = filepath.Join(w.dir, "cache")
	w.profile = filepath.Join(w.dir, "project.json")
	w.server = httptest.NewServer(http.HandlerFunc(w.serve))
	t.Cleanup(w.server.Close)
	w.opt = skills.Options{URL: w.server.URL + "/{repo}/tar.gz/{rev}"}
	return w
}

func (w *world) serve(rw http.ResponseWriter, r *http.Request) {
	w.requests.Add(1)
	w.mu.Lock()
	data, delay := w.archive, w.delay
	w.lastPath, w.lastUA = r.URL.Path, r.UserAgent()
	w.mu.Unlock()
	if data == nil {
		http.NotFound(rw, r)
		return
	}
	rw.WriteHeader(http.StatusOK)
	rw.(http.Flusher).Flush()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	w.mu.Lock()
	gap := w.gap
	w.mu.Unlock()
	if gap == 0 {
		rw.Write(data)
		return
	}
	const pieces = 5
	for i := range pieces {
		rw.Write(data[i*len(data)/pieces : (i+1)*len(data)/pieces])
		rw.(http.Flusher).Flush()
		select {
		case <-time.After(gap):
		case <-r.Context().Done():
			return
		}
	}
}

func (w *world) serveArchive(data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.archive = data
}

func (w *world) writeProfile(text string) {
	w.t.Helper()
	if err := os.WriteFile(w.profile, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) profileText() string {
	w.t.Helper()
	data, err := os.ReadFile(w.profile)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(data)
}

// pinned is the sha256 the profile holds for the skill, "" when it has none.
func (w *world) pinned(name string) string {
	w.t.Helper()
	doc, err := skills.DecodeJSON([]byte(w.profileText()))
	if err != nil {
		w.t.Fatal(err)
	}
	root := doc.(*skills.Object)
	all, _ := root.Get("skills")
	pin, _ := all.(*skills.Object).Get(name)
	sum, _ := pin.(*skills.Object).Get("sha256")
	text, _ := sum.(string)
	return text
}

func (w *world) sync(update bool) ([]skills.Result, error) {
	return skills.Sync(w.profile, w.cache, update, w.opt)
}

func (w *world) mustSync(update bool) skills.Result {
	w.t.Helper()
	results, err := w.sync(update)
	if err != nil {
		w.t.Fatalf("Sync: %v", err)
	}
	if len(results) != 1 {
		w.t.Fatalf("results = %v", results)
	}
	return results[0]
}

func (w *world) mount() string { return skills.MountDir(w.cache, "vitest", skillfix.Rev) }

func (w *world) skillDir() string { return filepath.Join(w.mount(), "vitest") }

func (w *world) cacheEntries() []string {
	w.t.Helper()
	entries, err := os.ReadDir(w.cache)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (w *world) write(rel, text string) {
	w.t.Helper()
	path := filepath.Join(w.dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
