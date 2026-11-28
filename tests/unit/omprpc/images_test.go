package omprpc_test

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

type imgOmpProc struct {
	inR, outR, errR *io.PipeReader
	inW, outW, errW *io.PipeWriter
	done            chan struct{}
	kill            sync.Once
	frames          chan map[string]any
}

func (p *imgOmpProc) Stdin() io.WriteCloser { return p.inW }
func (p *imgOmpProc) Stdout() io.Reader     { return p.outR }
func (p *imgOmpProc) Stderr() io.Reader     { return p.errR }
func (p *imgOmpProc) Wait() int             { <-p.done; return 0 }
func (p *imgOmpProc) Kill() {
	p.kill.Do(func() {
		_ = p.inR.CloseWithError(io.ErrClosedPipe)
		_ = p.outW.CloseWithError(io.ErrClosedPipe)
	})
}

type imgOmpStarter struct {
	script func(*imgOmpProc)
}

func (s *imgOmpStarter) Start([]string, string, []string) (omprpc.Proc, error) {
	p := &imgOmpProc{
		done:   make(chan struct{}),
		frames: make(chan map[string]any, 16),
	}
	p.inR, p.inW = io.Pipe()
	p.outR, p.outW = io.Pipe()
	p.errR, p.errW = io.Pipe()
	go func() {
		defer close(p.frames)
		sc := bufio.NewScanner(p.inR)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var f map[string]any
			if json.Unmarshal(sc.Bytes(), &f) == nil {
				p.frames <- f
			}
		}
	}()
	go func() {
		defer close(p.done)
		defer p.errW.Close()
		defer p.outW.Close()
		s.script(p)
	}()
	return p, nil
}

func (p *imgOmpProc) send(f map[string]any) {
	b, _ := json.Marshal(f)
	_, _ = p.outW.Write(append(b, '\n'))
}

func TestRunWorkerSendsImagesWhenModelSupportsVision(t *testing.T) {
	t.Parallel()
	imgBytes := []byte("png-payload-1")
	img2Bytes := []byte("webp-payload-2")
	var captured []map[string]any

	st := &imgOmpStarter{
		script: func(p *imgOmpProc) {
			p.send(map[string]any{"type": "ready"})
			for f := range p.frames {
				captured = append(captured, f)
				switch f["type"] {
				case "set_host_tools":
					p.send(map[string]any{"type": "response", "id": f["id"], "success": true, "command": "set_host_tools"})
				case "get_state":
					p.send(map[string]any{
						"type": "response", "id": f["id"], "success": true, "command": "get_state",
						"data": map[string]any{
							"model": map[string]any{"id": "claude-sonnet", "provider": "anthropic", "input": []any{"text", "image"}},
						},
					})
				case "prompt":
					p.send(map[string]any{"type": "response", "id": f["id"], "success": true, "command": "prompt"})
					p.send(map[string]any{"type": "host_tool_call", "toolCallId": "tc1", "toolName": "done", "arguments": map[string]any{}})
				case "host_tool_result":
					p.send(map[string]any{"type": "agent_end"})
				}
			}
		},
	}

	out := omprpc.RunWorker(omprpc.Spec{
		Argv:   []string{"omp"},
		Dir:    t.TempDir(),
		Prompt: "Build from these mockups",
		Images: []omprpc.Image{
			{Name: "a.png", MIMEType: "image/png", Data: imgBytes},
			{Name: "b.webp", MIMEType: "image/webp", Data: img2Bytes},
		},
		HostTools: []map[string]any{{"name": "done", "description": "done", "parameters": map[string]any{"type": "object"}}},
		OnCall:        func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
		MaxTurns:      4,
		Timeout:       10 * time.Second,
		Transcript:    filepath.Join(t.TempDir(), "transcript.jsonl"),
		MaxRejections: 2,
		Starter:       st,
		Clock:         fakeomp.NewClock(),
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	var promptFrame map[string]any
	for _, f := range captured {
		if f["type"] == "prompt" {
			promptFrame = f
			break
		}
	}
	if promptFrame == nil {
		t.Fatal("missing prompt frame")
	}
	rawImgs, ok := promptFrame["images"].([]any)
	if !ok || len(rawImgs) != 2 {
		t.Fatalf("prompt images = %#v, want 2 items", promptFrame["images"])
	}
	first := rawImgs[0].(map[string]any)
	second := rawImgs[1].(map[string]any)
	if first["type"] != "image" || first["mimeType"] != "image/png" || first["data"] != base64.StdEncoding.EncodeToString(imgBytes) {
		t.Fatalf("first image frame mismatch: %#v", first)
	}
	if second["type"] != "image" || second["mimeType"] != "image/webp" || second["data"] != base64.StdEncoding.EncodeToString(img2Bytes) {
		t.Fatalf("second image frame mismatch: %#v", second)
	}
}

func TestRunWorkerRejectsImagesWhenModelLacksVision(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		model map[string]any
	}{
		{"text-only-input", map[string]any{"id": "text-only", "provider": "acme", "input": []any{"text"}}},
		{"strip-image-input", map[string]any{"id": "compat-strip", "provider": "acme", "input": []any{"text", "image"}, "compat": map[string]any{"stripImageInput": true}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var sentPrompt bool
			st := &imgOmpStarter{
				script: func(p *imgOmpProc) {
					p.send(map[string]any{"type": "ready"})
					for f := range p.frames {
						switch f["type"] {
						case "set_host_tools":
							p.send(map[string]any{"type": "response", "id": f["id"], "success": true, "command": "set_host_tools"})
						case "get_state":
							p.send(map[string]any{
								"type": "response", "id": f["id"], "success": true, "command": "get_state",
								"data": map[string]any{"model": tc.model},
							})
						case "prompt":
							sentPrompt = true
						}
					}
				},
			}
			out := omprpc.RunWorker(omprpc.Spec{
				Argv:          []string{"omp"},
				Dir:           t.TempDir(),
				Prompt:        "Describe mockup",
				Images:        []omprpc.Image{{Name: "a.png", MIMEType: "image/png", Data: []byte("img")}},
				HostTools: []map[string]any{{"name": "done", "description": "done", "parameters": map[string]any{"type": "object"}}},
				OnCall:        func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
				MaxTurns:      4,
				Timeout:       10 * time.Second,
				Transcript:    filepath.Join(t.TempDir(), "transcript.jsonl"),
				MaxRejections: 2,
				Starter:       st,
				Clock:         fakeomp.NewClock(),
			})
			if out.Status != omprpc.StatusError {
				t.Fatalf("status = %s (%s), want error", out.Status, out.Detail)
			}
			if sentPrompt {
				t.Fatal("omp sent prompt frame despite non-vision model")
			}
		})
	}
}
