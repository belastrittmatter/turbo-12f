package ui_test

import (
	"bytes"
	"image/color"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestConversationAPIRoutesParityAndErrors(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	shot := pngBytes(t, color.RGBA{R: 12, G: 34, B: 56, A: 255})

	createRec := a.postMultipart("/api/conversations", map[string]string{"text": "Add sticky header", "product": "bakery-blog"}, []uploadFile{{name: "mockup.png", data: shot}}, op)
	if createRec.Code != http.StatusOK {
		t.Fatalf("POST /api/conversations = %d %s", createRec.Code, createRec.Body.String())
	}
	created := decode[struct{ ID string }](t, createRec)
	if !strings.HasPrefix(created.ID, "r-") {
		t.Fatalf("created id = %q, want r-* prefix", created.ID)
	}
	if calls := a.callsAfter(1, op, "/api/home"); !strings.Contains(calls[0], "ask|") || !strings.Contains(calls[0], "|--image|") {
		t.Fatalf("unexpected t12 call from POST /api/conversations: %v", calls)
	}

	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "mockup.png")
	if err := os.WriteFile(imgPath, shot, 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)
	const seededID = "r-20261126-100000-cafe"
	turnAns := `{"message":"Thanks","must_haves":{"goal":{"text":"Comments","quote":"Comments"}},"questions":[],"defaults_used":["rss","performance-html"],"change":{"id":"bakery-comments-v2","title":"Comments","product":"bakery-blog","why":"Readers comment","capabilities":[{"name":"comments","story":"As a reader, I want to comment, so that I react.","type":"feature","requirements":[{"id":"COM-REQ-001","title":"Add comment","priority":"must","source":"said","turn":1,"text":"The app SHALL save comments.","scenarios":[{"id":"COM-SC-001","name":"Save","given":["a post"],"when":["a reader submits"],"then":["saved"]},{"id":"COM-SC-002","name":"Empty","error":true,"given":["a post"],"when":["a reader submits empty"],"then":["rejected"]}]}]},{"name":"quality","story":"As a reader, I want pages fast, so that it works.","type":"feature","requirements":[{"id":"QUAL-REQ-001","title":"Speed","priority":"should","source":"decided for you","decision":"performance-html","text":"Pages SHALL load in 800 ms for 95 of 100 visits.","scenarios":[]}]}],"glossary":[{"term":"post","meaning":"entry"}]}}`
	if _, err := rolecontext.Start(a.home, seededID, "Comments", rolecontext.Options{
		Harness:      rolecontext.HarnessOmp,
		ProductDir:   repo,
		Images:       []string{imgPath},
		RealHome:     t.TempDir(),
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

	for _, id := range []string{bakeryReq, seededID} {
		for _, sub := range []string{"overview", "conversation", "settings"} {
			cRec := a.get("/api/c/"+id+"/"+sub, op)
			rRec := a.get("/api/r/"+id+"/"+sub, op)
			if cRec.Code != http.StatusOK || rRec.Code != http.StatusOK {
				t.Fatalf("%s (%s) parity status mismatch: /api/c=%d /api/r=%d", id, sub, cRec.Code, rRec.Code)
			}
			if cRec.Body.String() != rRec.Body.String() {
				t.Fatalf("%s (%s) parity body mismatch:\n/api/c=%s\n/api/r=%s", id, sub, cRec.Body.String(), rRec.Body.String())
			}
		}
	}

	conv := decode[struct {
		Messages []struct {
			Images []struct{ URL string } `json:"images"`
		} `json:"messages"`
	}](t, a.get("/api/c/"+seededID+"/conversation", op))
	if len(conv.Messages) == 0 || len(conv.Messages[0].Images) != 1 {
		t.Fatalf("conversation images = %+v, want 1", conv.Messages)
	}
	imgURL := conv.Messages[0].Images[0].URL
	wantPrefix := "/api/c/" + seededID + "/images/"
	if !strings.HasPrefix(imgURL, wantPrefix) {
		t.Fatalf("image URL = %q, want prefix %q", imgURL, wantPrefix)
	}
	imgRec := a.get(imgURL, op)
	if imgRec.Code != http.StatusOK || !bytes.Equal(imgRec.Body.Bytes(), shot) {
		t.Fatalf("GET %s = %d (len=%d), want 200 and %d bytes", imgURL, imgRec.Code, imgRec.Body.Len(), len(shot))
	}
	legacyImgRec := a.get("/api/r/"+seededID+"/images/"+strings.TrimPrefix(imgURL, wantPrefix), op)
	if legacyImgRec.Code != http.StatusOK || !bytes.Equal(legacyImgRec.Body.Bytes(), shot) {
		t.Fatalf("legacy image route = %d (len=%d), want 200 and %d bytes", legacyImgRec.Code, legacyImgRec.Body.Len(), len(shot))
	}

	missing := a.get("/api/c/r-20261122-100000-zzzz/overview", op)
	if missing.Code != http.StatusNotFound || decode[errorBody](t, missing).Error != "not found" {
		t.Fatalf("missing conversation = %d %s", missing.Code, missing.Body.String())
	}

	viewer := a.member(op, "viewer-c@example.com", "bakery-blog", "viewer")
	forbidden := a.post("/api/c/"+bakeryReq+"/confirm", nil, viewer)
	if forbidden.Code != http.StatusForbidden || !strings.Contains(decode[errorBody](t, forbidden).Error, "conversation") {
		t.Fatalf("viewer confirm = %d %s", forbidden.Code, forbidden.Body.String())
	}

	formCreate := a.post("/api/conversations", url.Values{"text": {"Compact nav"}, "product": {"bakery-blog"}}, op)
	if formCreate.Code != http.StatusOK || !strings.HasPrefix(decode[struct{ ID string }](t, formCreate).ID, "r-") {
		t.Fatalf("POST /api/conversations form = %d %s", formCreate.Code, formCreate.Body.String())
	}
}
