package cloudapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func makeTar(t *testing.T, root string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for rel, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: root + "/" + rel, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestServeWithRuntimeHydratesBootstrapsAndCommits(t *testing.T) {
	var mu sync.Mutex
	head := "c1"
	tree := "t1"
	committedFiles := map[string]string{}
	blobs := map[string]string{}

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/ref/heads/main":
			_, _ = w.Write([]byte(`{"object":{"sha":"` + head + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/tarball/c1":
			_, _ = w.Write(makeTar(t, "acme-state-c1", map[string]string{".gitignore": "*.lock\n"}))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/state/git/commits/"):
			_, _ = w.Write([]byte(`{"tree":{"sha":"` + tree + `"}}`))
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
				Tree []struct {
					Path string  `json:"path"`
					SHA  *string `json:"sha"`
				} `json:"tree"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &req)
			for _, e := range req.Tree {
				if e.SHA != nil {
					dec, _ := base64.StdEncoding.DecodeString(blobs[*e.SHA])
					committedFiles[e.Path] = string(dec)
				}
			}
			_, _ = w.Write([]byte(`{"sha":"t2"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/commits":
			_, _ = w.Write([]byte(`{"sha":"c2"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/state/git/refs/heads/main":
			head = "c2"
			tree = "t2"
			_, _ = w.Write([]byte(`{"object":{"sha":"c2"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	t.Setenv("T12_OPERATOR_EMAIL", "op@example.com")
	t.Setenv("T12_OPERATOR_PASSWORD", "super-secret-pass-123")

	cur, err := newRuntime("tok", "acme/state", "main", "acme/factory", "t12-worker.yml", "main", t.TempDir(), "https://t12.example.com", ghSrv.URL)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/index?__path=session", nil)
	rec := httptest.NewRecorder()
	serveWithRuntime(cur, rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/session status=%d body=%s", rec.Code, rec.Body.String())
	}

	mu.Lock()
	accJSON := committedFiles["access/access.json"]
	mu.Unlock()
	if !strings.Contains(accJSON, "op@example.com") {
		t.Fatalf("expected operator bootstrap committed to GitHub, got %q", accJSON)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/index?__path=signin/password", strings.NewReader("email=op%40example.com&password=super-secret-pass-123"))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set("Origin", "https://t12.example.com")
	postRec := httptest.NewRecorder()
	serveWithRuntime(cur, postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/signin/password status=%d body=%s", postRec.Code, postRec.Body.String())
	}
	if len(postRec.Result().Cookies()) == 0 {
		t.Fatalf("expected t12_session cookie after sign-in")
	}
}

func TestHandlerMissingEnvReturns503(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("T12_STATE_REPO", "")
	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want 503", rec.Code)
	}
}

func TestResolveCloudRuntimeParamsStagingIsolation(t *testing.T) {
	t.Setenv("T12_ENV", "staging")
	t.Setenv("T12_STATE_REPO", "acme/state")
	t.Setenv("T12_STAGING_STATE_REPO", "")
	t.Setenv("T12_STAGING_STATE_BRANCH", "")
	t.Setenv("T12_STATE_BRANCH", "")
	t.Setenv("T12_WORKFLOW_REF", "")
	t.Setenv("T12_HOME", "")

	env, repo, branch, _, _, wfRef, dir := resolveCloudRuntimeParams()
	if env != "staging" || repo != "acme/state" || branch != "staging" || wfRef != "staging" {
		t.Fatalf("staging params = (%q, %q, %q, %q)", env, repo, branch, wfRef)
	}
	if !strings.Contains(dir, "t12-cloud-home-staging-staging") {
		t.Fatalf("expected isolated staging state dir, got %q", dir)
	}

	t.Setenv("T12_STAGING_STATE_REPO", "acme/state-sandbox")
	t.Setenv("T12_STAGING_STATE_BRANCH", "preview-v2")
	env2, repo2, branch2, _, _, _, dir2 := resolveCloudRuntimeParams()
	if env2 != "staging" || repo2 != "acme/state-sandbox" || branch2 != "preview-v2" {
		t.Fatalf("staging override params = (%q, %q, %q)", env2, repo2, branch2)
	}
	if !strings.Contains(dir2, "t12-cloud-home-staging-preview-v2") {
		t.Fatalf("expected isolated branch dir, got %q", dir2)
	}
}
