package ui_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func jsonMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func pngBytes(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type uploadFile struct {
	name string
	data []byte
}

func (a *app) postMultipart(path string, fields map[string]string, files []uploadFile, session string) *httptest.ResponseRecorder {
	a.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			a.t.Fatal(err)
		}
	}
	for _, f := range files {
		part, err := mw.CreateFormFile("images", f.name)
		if err != nil {
			a.t.Fatal(err)
		}
		if _, err := part.Write(f.data); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		a.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, a.origin+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", a.origin)
	if session != "" {
		req.Header.Set("X-CSRF-Token", a.csrf(session))
		req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	a.srv.ServeHTTP(rec, req)
	return rec
}

func TestMultipartUploadStartAnswerAndValidation(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "editor")

	shot1 := pngBytes(t, color.RGBA{R: 255, A: 255})
	shot2 := pngBytes(t, color.RGBA{G: 255, A: 255})

	rec := a.postMultipart("/api/requests", map[string]string{"project": "bakery-blog"}, []uploadFile{{name: "first.png", data: shot1}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("image-only start = %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/home")
	parts := strings.Split(strings.TrimSuffix(calls[0], "|"), "|")
	imgIdx := -1
	for i := range parts {
		if parts[i] == "--image" && i+1 < len(parts) {
			imgIdx = i + 1
			break
		}
	}
	if imgIdx < 0 {
		t.Fatalf("expected --image arg in start call: %v", parts)
	}
	if filepath.Base(parts[imgIdx]) != "first.png" {
		t.Fatalf("staged filename = %q, want %q", filepath.Base(parts[imgIdx]), "first.png")
	}
	stagedRoot := filepath.Dir(filepath.Dir(parts[imgIdx]))
	if !strings.HasPrefix(filepath.Base(stagedRoot), "t12-upload-") {
		t.Fatalf("staged parent root = %q, want t12-upload-* dir", stagedRoot)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(stagedRoot); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("staged upload dir %s was not cleaned up after t12 completed", stagedRoot)
		}
		time.Sleep(20 * time.Millisecond)
	}

	rec = a.postMultipart("/api/requests", map[string]string{"text": "Use both mockups", "project": "bakery-blog"}, []uploadFile{
		{name: "one.png", data: shot1},
		{name: "two.png", data: shot2},
	}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("text+2images start = %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(2, op, "/api/home")
	if strings.Count(calls[1], "--image|") != 2 || !strings.Contains(calls[1], "|--|Use both mockups|") {
		t.Fatalf("start args mismatch: %s", calls[1])
	}

	rec = a.postMultipart("/api/r/"+bakeryReq+"/answer", nil, []uploadFile{{name: "reply.png", data: shot1}}, editor)
	if rec.Code != http.StatusOK {
		t.Fatalf("image-only answer = %d %s", rec.Code, rec.Body.String())
	}
	ansCalls := a.callsAfter(3, editor, "/api/r/"+bakeryReq+"/conversation")
	if !strings.Contains(ansCalls[2], "ask|--home|"+a.home.Dir+"|--request|"+bakeryReq+"|--by|editor@example.com|--image|") {
		t.Fatalf("answer args mismatch: %s", ansCalls[2])
	}

	over := append(append([]byte{}, shot1...), bytes.Repeat([]byte{0}, imginput.MaxBytes+1-len(shot1))...)
	badCases := []struct {
		name  string
		files []uploadFile
	}{
		{"svg", []uploadFile{{name: "x.svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}}},
		{"elf", []uploadFile{{name: "bin.png", data: []byte("\x7fELF\x02\x01\x01\x00")}}},
		{"renamed-text", []uploadFile{{name: "fake.png", data: []byte("not a png")}}},
		{"oversized", []uploadFile{{name: "huge.png", data: over}}},
		{"too-many", []uploadFile{
			{name: "1.png", data: shot1}, {name: "2.png", data: shot1}, {name: "3.png", data: shot1},
			{name: "4.png", data: shot1}, {name: "5.png", data: shot1}, {name: "6.png", data: shot1},
		}},
	}
	for _, tc := range badCases {
		t.Run("start-"+tc.name, func(t *testing.T) {
			r := a.postMultipart("/api/requests", map[string]string{"text": "keep my text", "project": "bakery-blog"}, tc.files, op)
			if r.Code != http.StatusBadRequest || decode[errorBody](t, r).Error == "" {
				t.Fatalf("want 400 error for %s, got %d %s", tc.name, r.Code, r.Body.String())
			}
		})
		t.Run("answer-"+tc.name, func(t *testing.T) {
			r := a.postMultipart("/api/r/"+bakeryReq+"/answer", map[string]string{"text": "keep my reply"}, tc.files, editor)
			if r.Code != http.StatusBadRequest || decode[errorBody](t, r).Error == "" {
				t.Fatalf("want 400 error for %s, got %d %s", tc.name, r.Code, r.Body.String())
			}
		})
	}
	if r := a.postMultipart("/api/r/"+bakeryReq+"/answer", map[string]string{"text": "  "}, nil, editor); r.Code != http.StatusConflict {
		t.Fatalf("empty multipart answer = %d, want 409", r.Code)
	}
	if r := a.postMultipart("/api/requests", map[string]string{"text": "  ", "project": "bakery-blog"}, nil, op); r.Code != http.StatusBadRequest {
		t.Fatalf("empty multipart start = %d, want 400", r.Code)
	}
}

func TestRequestImageServingAuthAndHeaders(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	bakeryViewer := a.member(op, "bview@example.com", "bakery-blog", "viewer")
	floristViewer := a.member(op, "fview@example.com", "florist", "viewer")

	imgData := pngBytes(t, color.RGBA{B: 255, A: 255})
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "hero.png")
	if err := os.WriteFile(imgPath, imgData, 0o600); err != nil {
		t.Fatal(err)
	}
	turnAns := `{"message":"Thanks","must_haves":{"goal":{"text":"Comments","quote":"Comments"}},"questions":[],"defaults_used":["rss","performance-html"],"change":{"id":"bakery-comments-v2","title":"Comments","project":"bakery-blog","why":"Readers comment","capabilities":[{"name":"comments","story":"As a reader, I want to comment, so that I react.","type":"feature","requirements":[{"id":"COM-REQ-001","title":"Add comment","priority":"must","source":"said","turn":1,"text":"The app SHALL save comments.","scenarios":[{"id":"COM-SC-001","name":"Save","given":["a post"],"when":["a reader submits"],"then":["saved"]},{"id":"COM-SC-002","name":"Empty","error":true,"given":["a post"],"when":["a reader submits empty"],"then":["rejected"]}]}]},{"name":"quality","story":"As a reader, I want pages fast, so that it works.","type":"feature","requirements":[{"id":"QUAL-REQ-001","title":"Speed","priority":"should","source":"decided for you","decision":"performance-html","text":"Pages SHALL load in 800 ms for 95 of 100 visits.","scenarios":[]}]}],"glossary":[{"term":"post","meaning":"entry"}]}}`
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)
	const reqID = "r-20261125-110000-cafe"
	if _, err := rolecontext.Start(a.home, reqID, "Comments", rolecontext.Options{
		Harness:    rolecontext.HarnessOmp,
		ProjectDir: repo,
		Images:     []string{imgPath},
		RealHome:   t.TempDir(),
		Session: func(s omprpc.Spec) omprpc.Outcome {
			ok, msg, _ := s.OnCall(rolecontext.ToolName, jsonMap(t, turnAns))
			if !ok {
				t.Fatalf("rejected: %s", msg)
			}
			return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
		},
	}); err != nil {
		t.Fatalf("rolecontext.Start: %v", err)
	}

	conv := decode[struct {
		Messages []struct {
			Images []struct {
				Name     string `json:"name"`
				MIMEType string `json:"mimeType"`
				Bytes    int    `json:"bytes"`
				URL      string `json:"url"`
			} `json:"images"`
		} `json:"messages"`
	}](t, a.get("/api/r/"+reqID+"/conversation", bakeryViewer))
	if len(conv.Messages) == 0 || len(conv.Messages[0].Images) != 1 {
		t.Fatalf("conversation images = %+v, want 1", conv.Messages)
	}
	imgView := conv.Messages[0].Images[0]
	if imgView.Name != "hero.png" || imgView.MIMEType != "image/png" || imgView.Bytes != len(imgData) {
		t.Fatalf("unexpected image metadata: %+v", imgView)
	}

	if rec := a.get(imgView.URL, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET = %d, want 401", rec.Code)
	}
	if rec := a.get(imgView.URL, floristViewer); rec.Code != http.StatusNotFound {
		t.Fatalf("wrong-project viewer GET = %d, want 404", rec.Code)
	}
	rec := a.get(imgView.URL, bakeryViewer)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized viewer GET = %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), imgData) {
		t.Fatalf("served bytes mismatch: got %d want %d", rec.Body.Len(), len(imgData))
	}
	for _, bad := range []string{"missing.png", "bad.svg", "..%2Fsecret.png"} {
		if r := a.get("/api/r/"+reqID+"/images/"+bad, bakeryViewer); r.Code != http.StatusNotFound {
			t.Errorf("bad image path %q = %d, want 404", bad, r.Code)
		}
	}
}

func newUploadCaptureApp(t *testing.T) (*app, string) {
	t.Helper()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "bakery-blog")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(bakeryReq, map[string]any{"title": "Bakery"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(bakeryReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	capture := filepath.Join(dir, "captured")
	if err := os.MkdirAll(capture, 0o755); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "t12")
	script := fmt.Sprintf("#!/bin/sh\nn=0\nprev=''\nfor a in \"$@\"; do\n  printf '%%s|' \"$a\" >> '%s'\n  if [ \"$prev\" = '--image' ]; then\n    n=$((n+1))\n    mkdir -p '%s/'\"$n\"\n    cp \"$a\" '%s/'\"$n/\"\"$(basename \"$a\")\"\n  fi\n  prev=\"$a\"\ndone\necho >> '%s'\n", calls, capture, capture, calls)
	if err := exefile.Write(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)}
	acc := access.Store{DB: h.DB, Now: clk.now}
	log := &syncLog{}
	srv := (&ui.Server{Home: h, Access: acc, BaseURL: base, Log: log, T12: fake}).Handler()
	return &app{t: t, srv: srv, acc: acc, home: h, log: log, clk: clk, calls: calls, origin: base}, capture
}

func imageArgsFromCall(call string) []string {
	parts := strings.Split(strings.TrimSuffix(call, "|"), "|")
	var out []string
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "--image" {
			out = append(out, parts[i+1])
		}
	}
	return out
}

func TestMultipartUploadPreservesFilenamesAndIsolatesDuplicates(t *testing.T) {
	t.Parallel()
	shot1 := pngBytes(t, color.RGBA{R: 255, A: 255})
	shot2 := pngBytes(t, color.RGBA{G: 255, A: 255})

	for _, tc := range []struct {
		name string
		send func(a *app, op string) *httptest.ResponseRecorder
		poll func(a *app, op string) string
		want []uploadFile
	}{
		{
			name: "start-duplicate-names",
			send: func(a *app, op string) *httptest.ResponseRecorder {
				return a.postMultipart("/api/requests", map[string]string{"text": "Compare both mockups", "project": "bakery-blog"}, []uploadFile{
					{name: "mockup.png", data: shot1},
					{name: "mockup.png", data: shot2},
				}, op)
			},
			poll: func(a *app, op string) string { return a.callsAfter(1, op, "/api/home")[0] },
			want: []uploadFile{{name: "mockup.png", data: shot1}, {name: "mockup.png", data: shot2}},
		},
		{
			name: "answer-duplicate-names",
			send: func(a *app, op string) *httptest.ResponseRecorder {
				editor := a.member(op, "editor@example.com", "bakery-blog", "editor")
				return a.postMultipart("/api/r/"+bakeryReq+"/answer", map[string]string{"text": "Updated paste"}, []uploadFile{
					{name: "wireframe.png", data: shot1},
					{name: "wireframe.png", data: shot2},
				}, editor)
			},
			poll: func(a *app, op string) string {
				return a.callsAfter(1, op, "/api/r/"+bakeryReq+"/conversation")[0]
			},
			want: []uploadFile{{name: "wireframe.png", data: shot1}, {name: "wireframe.png", data: shot2}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, capture := newUploadCaptureApp(t)
			op := a.operator()
			rec := tc.send(a, op)
			if rec.Code != http.StatusOK {
				t.Fatalf("upload status = %d %s", rec.Code, rec.Body.String())
			}
			call := tc.poll(a, op)
			imgPaths := imageArgsFromCall(call)
			if len(imgPaths) != len(tc.want) {
				t.Fatalf("image args = %v, want %d", imgPaths, len(tc.want))
			}
			for i, w := range tc.want {
				if got := filepath.Base(imgPaths[i]); got != w.name {
					t.Fatalf("image[%d] staged basename = %q, want %q", i, got, w.name)
				}
			}
			root := filepath.Dir(filepath.Dir(imgPaths[0]))
			if !strings.HasPrefix(filepath.Base(root), "t12-upload-") {
				t.Fatalf("staged root = %q, want t12-upload-*", root)
			}
			if filepath.Dir(imgPaths[0]) == filepath.Dir(imgPaths[1]) {
				t.Fatalf("duplicate basenames shared directory: %v", imgPaths)
			}
			if filepath.Dir(filepath.Dir(imgPaths[1])) != root {
				t.Fatalf("staged paths split across roots: %v", imgPaths)
			}
			for i, w := range tc.want {
				copied := filepath.Join(capture, fmt.Sprintf("%d", i+1), filepath.Base(imgPaths[i]))
				validated, err := imginput.ValidateFile(copied)
				if err != nil {
					t.Fatalf("ValidateFile(%s): %v", copied, err)
				}
				if validated.Name != w.name {
					t.Fatalf("validated[%d].Name = %q, want %q", i, validated.Name, w.name)
				}
				if !bytes.Equal(validated.Data, w.data) {
					t.Fatalf("validated[%d].Data length/content mismatch", i)
				}
			}
			deadline := time.Now().Add(2 * time.Second)
			for {
				if _, err := os.Stat(root); os.IsNotExist(err) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("staged root %s was not cleaned up", root)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

func TestMultipartStartWithGitHubIssueAndImages(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	shot := pngBytes(t, color.RGBA{R: 40, G: 180, B: 220, A: 255})

	reads := 0
	a.withIssueReader(t, func(ref string) (ghissue.Issue, error) {
		reads++
		return ghissue.Issue{
			Ref:    ref,
			URL:    "https://github.com/acme/shop/issues/42",
			Repo:   "acme/shop",
			Number: 42,
			Title:  "Match wireframe header",
			Body:   "Update the top bar.",
			State:  "open",
			Author: "alice",
		}, nil
	})

	bad := a.postMultipart("/api/requests", map[string]string{"issue": "https://github.com/acme/shop/pull/42", "project": "bakery-blog"}, []uploadFile{{name: "wireframe.png", data: shot}}, op)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("pull URL multipart = %d %s, want 400", bad.Code, bad.Body.String())
	}
	if reads != 0 {
		t.Fatalf("ReadIssue called %d times on invalid issue ref", reads)
	}

	rec := a.postMultipart("/api/requests", map[string]string{
		"issue":   "acme/shop#42",
		"text":    "Match this mockup",
		"project": "bakery-blog",
	}, []uploadFile{{name: "wireframe.png", data: shot}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue + image multipart start = %d %s", rec.Code, rec.Body.String())
	}

	calls := a.callsAfter(1, op, "/api/home")
	parts := strings.Split(strings.TrimSuffix(calls[0], "|"), "|")
	var issueFile, imagePath string
	for i := 0; i+1 < len(parts); i++ {
		switch parts[i] {
		case "--issue-file":
			issueFile = parts[i+1]
		case "--image":
			imagePath = parts[i+1]
		}
	}
	if !strings.Contains(calls[0], "|--issue|acme/shop#42|--issue-file|") || !strings.HasSuffix(calls[0], "|--|Match this mockup|") {
		t.Fatalf("combined start args mismatch: %s", calls[0])
	}
	if filepath.Base(imagePath) != "wireframe.png" {
		t.Fatalf("staged image filename = %q, want wireframe.png", filepath.Base(imagePath))
	}
	uploadRoot := filepath.Dir(filepath.Dir(imagePath))

	deadline := time.Now().Add(2 * time.Second)
	for {
		_, imgErr := os.Stat(uploadRoot)
		_, issueErr := os.Stat(issueFile)
		if os.IsNotExist(imgErr) && os.IsNotExist(issueErr) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("staged artifacts not cleaned up (imgErr=%v issueErr=%v)", imgErr, issueErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMultipartStartWithIssueAndImagesCleansUpOnStartError(t *testing.T) {
	uploadTmp := t.TempDir()
	t.Setenv("TMPDIR", uploadTmp)

	a := newApp(t)
	op := a.operator()
	a.srv = (&ui.Server{
		Home:    a.home,
		Access:  a.acc,
		BaseURL: base,
		Log:     a.log,
		T12:     filepath.Join(t.TempDir(), "missing-t12"),
		ReadIssue: func(ref string) (ghissue.Issue, error) {
			return ghissue.Issue{Ref: ref, URL: "https://github.com/acme/shop/issues/42", Repo: "acme/shop", Number: 42, Title: "Test"}, nil
		},
	}).Handler()

	shot := pngBytes(t, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	rec := a.postMultipart("/api/requests", map[string]string{"issue": "acme/shop#42", "project": "bakery-blog"}, []uploadFile{{name: "wireframe.png", data: shot}}, op)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("missing binary status = %d %s, want 500", rec.Code, rec.Body.String())
	}

	if entries, err := os.ReadDir(uploadTmp); err != nil || len(entries) != 0 {
		t.Fatalf("expected upload TMPDIR clean after start failure, err=%v entries=%v", err, entries)
	}
	cmdEntries, err := os.ReadDir(filepath.Join(a.home.Dir, "staged"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range cmdEntries {
		if strings.HasSuffix(entry.Name(), ".issue.json") {
			t.Fatalf("leftover issue snapshot %s after start failure", entry.Name())
		}
	}
}
