package ccrpc_test

import (
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

func TestRunWorkerEncodesImagesAsContentBlocks(t *testing.T) {
	t.Parallel()
	imgBytes := []byte("png-bytes")
	var initialContent any
	var nudgeContent any

	st := &starter{
		t: t,
		script: func(p *fake) {
			initReq := p.next()
			p.emit(obj{"type": "control_response", "response": obj{"subtype": "success", "request_id": initReq["request_id"]}})
			firstUser := p.next()
			initialContent = firstUser["message"].(obj)["content"]
			p.emit(obj{"type": "result", "subtype": "success", "is_error": false})
			nudgeUser := p.next()
			nudgeContent = nudgeUser["message"].(obj)["content"]
			p.emit(obj{"type": "result", "subtype": "success", "is_error": false})
		},
	}

	out := ccrpc.RunWorker(omprpc.Spec{
		Argv:      []string{"claude"},
		Dir:       t.TempDir(),
		Prompt:    "Use this mockup",
		Images:    []omprpc.Image{{Name: "mockup.png", MIMEType: "image/png", Data: imgBytes}},
		HostTools: []map[string]any{{"name": "done", "description": "done", "parameters": map[string]any{"type": "object"}}},
		MaxTurns:  4,
		Timeout:   10 * time.Second,
		Transcript: filepath.Join(t.TempDir(), "transcript.jsonl"),
		Starter:   st,
		Clock:     fakeomp.NewClock(),
	})
	if out.Status != omprpc.StatusNoCall {
		t.Fatalf("status = %s (%s), want no-call after nudge", out.Status, out.Detail)
	}
	blocks, ok := initialContent.([]any)
	if !ok || len(blocks) != 2 {
		t.Fatalf("initial content = %#v, want 2 content blocks", initialContent)
	}
	imgBlock := blocks[0].(obj)
	src := imgBlock["source"].(obj)
	if imgBlock["type"] != "image" || src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] != base64.StdEncoding.EncodeToString(imgBytes) {
		t.Fatalf("image block mismatch: %#v", imgBlock)
	}
	txtBlock := blocks[1].(obj)
	if txtBlock["type"] != "text" || txtBlock["text"] != "Use this mockup" {
		t.Fatalf("text block mismatch: %#v", txtBlock)
	}
	if s, ok := nudgeContent.(string); !ok || s == "" {
		t.Fatalf("nudge content = %#v, want plain string", nudgeContent)
	}
}
