package ghstate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
)

func buildTarball(t *testing.T, root string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for rel, content := range files {
		hdr := &tar.Header{
			Name:     root + "/" + rel,
			Mode:     0o600,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestHydrateTarballCompareAndCommitDiff(t *testing.T) {
	head := "c1"
	tree := "t1"
	refPatchCalls := 0
	var lastTreeEntries []ghapi.TreeEntry
	blobs := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/ref/heads/main":
			_, _ = w.Write([]byte(`{"object":{"sha":"` + head + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/tarball/c1":
			_, _ = w.Write(buildTarball(t, "acme-state-c1", map[string]string{
				"access/access.json": `{"users":[]}`,
				"stale.txt":          "old",
			}))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/state/git/commits/"):
			_, _ = w.Write([]byte(`{"tree":{"sha":"` + tree + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/compare/c1...c2":
			_, _ = w.Write([]byte(`{"status":"ahead","ahead_by":1,"files":[
				{"filename":"access/access.json","status":"modified","sha":"b-acc2"},
				{"filename":"stale.txt","status":"removed"}
			]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/blobs/b-acc2":
			b64 := base64.StdEncoding.EncodeToString([]byte(`{"users":[{"email":"op@example.com"}]}`))
			_, _ = w.Write([]byte(`{"encoding":"base64","content":"` + b64 + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/blobs":
			var req struct {
				Content string `json:"content"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &req)
			sum := sha256.Sum256([]byte(req.Content))
			sha := hex.EncodeToString(sum[:8])
			blobs[sha] = req.Content
			_, _ = w.Write([]byte(`{"sha":"` + sha + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/trees":
			var req struct {
				Tree []ghapi.TreeEntry `json:"tree"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &req)
			lastTreeEntries = req.Tree
			_, _ = w.Write([]byte(`{"sha":"t3"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/commits":
			_, _ = w.Write([]byte(`{"sha":"c3"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/state/git/refs/heads/main":
			refPatchCalls++
			if refPatchCalls == 1 {
				head = "c2"
				tree = "t2"
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Update is not a fast forward"}`))
				return
			}
			head = "c3"
			tree = "t3"
			_, _ = w.Write([]byte(`{"object":{"sha":"c3"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st := &Store{
		Client: &ghapi.Client{Token: "tok", BaseURL: srv.URL},
		Repo:   "acme/state",
		Branch: "main",
		Dir:    dir,
	}
	if err := st.Hydrate(context.Background(), true); err != nil {
		t.Fatalf("cold Hydrate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "stale.txt")); err != nil {
		t.Fatalf("expected stale.txt after cold hydrate: %v", err)
	}

	snap, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "requests", "r-1", "events.jsonl"), []byte("{\"seq\":1}\n"), 0o600); err != nil {
		if mkErr := os.MkdirAll(filepath.Join(dir, "requests", "r-1"), 0o700); mkErr != nil {
			t.Fatal(mkErr)
		}
		if wErr := os.WriteFile(filepath.Join(dir, "requests", "r-1", "events.jsonl"), []byte("{\"seq\":1}\n"), 0o600); wErr != nil {
			t.Fatal(wErr)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.lock"), []byte("lock"), 0o600); err != nil {
		t.Fatal(err)
	}

	committed, err := st.CommitDiff(context.Background(), snap, "add r-1")
	if err != nil || !committed {
		t.Fatalf("CommitDiff = %v, %v", committed, err)
	}
	if refPatchCalls != 2 {
		t.Fatalf("refPatchCalls = %d, want 2 (422 retry)", refPatchCalls)
	}
	if len(lastTreeEntries) != 1 || lastTreeEntries[0].Path != "requests/r-1/events.jsonl" {
		t.Fatalf("lastTreeEntries = %+v", lastTreeEntries)
	}
	if _, err := os.Stat(filepath.Join(dir, "stale.txt")); !os.IsNotExist(err) {
		t.Fatalf("stale.txt should have been deleted on incremental compare during retry")
	}
	accData, err := os.ReadFile(filepath.Join(dir, "access", "access.json"))
	if err != nil || !strings.Contains(string(accData), "op@example.com") {
		t.Fatalf("access.json = %q, %v", string(accData), err)
	}
}

func TestBootstrapEmptyRepoOnFirstCommit(t *testing.T) {
	empty := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/ref/heads/main":
			if empty {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"object":{"sha":"c0"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/state/contents/.gitignore":
			empty = false
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"commit":{"sha":"c0"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/commits/c0":
			_, _ = w.Write([]byte(`{"tree":{"sha":"t0"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/blobs":
			_, _ = w.Write([]byte(`{"sha":"b1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/trees":
			_, _ = w.Write([]byte(`{"sha":"t1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/commits":
			_, _ = w.Write([]byte(`{"sha":"c1"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/state/git/refs/heads/main":
			_, _ = w.Write([]byte(`{"object":{"sha":"c1"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st := &Store{Client: &ghapi.Client{Token: "tok", BaseURL: srv.URL}, Repo: "acme/state", Branch: "main", Dir: dir}
	if err := st.Hydrate(context.Background(), true); err != nil {
		t.Fatalf("Hydrate empty: %v", err)
	}
	snap, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "access", "mode.json"), []byte(`{"mode":"default"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ok, err := st.CommitDiff(context.Background(), snap, "seed mode")
	if err != nil || !ok {
		t.Fatalf("CommitDiff empty = %v, %v", ok, err)
	}
}
