package cliask_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func makePNGFile(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAskImageFlagUsageAndValidationErrors(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	home := t.TempDir()
	svg := filepath.Join(tmp, "icon.svg")
	if err := os.WriteFile(svg, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	pngPath := makePNGFile(t, tmp, "ok.png")
	prodDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(prodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "init", "-q", prodDir).Run(); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"empty-start", []string{"ask", "--home", home}, 2},
		{"missing-project-dir", []string{"ask", "--home", home, "build"}, 2},
		{"empty-answer", []string{"ask", "--home", home, "--request", "r-1"}, 2},
		{"resume-with-image", []string{"ask", "--home", home, "--request", "r-1", "--resume", "--image", pngPath}, 2},
		{"invalid-svg-image", []string{"ask", "--home", home, "--project-dir", prodDir, "--image", svg, "build"}, 1},
		{"too-many-images", []string{"ask", "--home", home, "--project-dir", prodDir, "--image", pngPath, "--image", pngPath, "--image", pngPath, "--image", pngPath, "--image", pngPath, "--image", pngPath}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out, errb bytes.Buffer
			code := cli.Main(tc.args, &out, &errb, cli.Deps{})
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d; stderr=%q", code, tc.wantCode, errb.String())
			}
		})
	}
}

func TestAskImageOnlyStartAndAnswerFlowViaCLI(t *testing.T) {
	t.Setenv("T12_HARNESS", "agy")
	homeDir := t.TempDir()
	if _, err := record.Open(homeDir); err != nil {
		t.Fatal(err)
	}
	imgDir := t.TempDir()
	shot := makePNGFile(t, imgDir, "wireframe.png")
	prodDir := filepath.Join(t.TempDir(), "repo")
	cat, err := project.Embedded("web-app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devops.InitProject(prodDir, cat, "bakery-blog", ""); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	const reqID = "r-20261125-120000-aa11"
	code := cli.Main([]string{"ask", "--home", homeDir, "--id", reqID, "--project-dir", prodDir, "--image", shot}, &out, &errb, cli.Deps{})
	if code == 0 {
		t.Fatal("expected agy harness to error explicitly when image is attached")
	}
	if !strings.Contains(strings.ToLower(errb.String()), "image") {
		t.Fatalf("expected explicit image incompatibility error, got stderr=%q", errb.String())
	}

	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	events, err := h.Events(reqID)
	if err != nil {
		t.Fatal(err)
	}
	var sawInput bool
	for _, ev := range events {
		if ev.Type == record.EvInput {
			rawImgs, ok := ev.Detail["images"].([]any)
			if !ok || len(rawImgs) != 1 {
				t.Fatalf("EvInput images = %#v, want 1", ev.Detail["images"])
			}
			sawInput = true
		}
	}
	if !sawInput {
		t.Fatalf("expected EvInput recorded for image-only start; events=%v", events)
	}

	stateBytes, err := os.ReadFile(filepath.Join(h.RequestDir(reqID), "context", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Messages []struct {
			Images []struct {
				Name string `json:"name"`
			} `json:"images"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(stateBytes, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Messages) == 0 || len(state.Messages[0].Images) != 1 || state.Messages[0].Images[0].Name != "wireframe.png" {
		t.Fatalf("state messages = %+v, want wireframe.png", state.Messages)
	}

	out.Reset()
	errb.Reset()
	shot2 := makePNGFile(t, imgDir, "detail.png")
	code = cli.Main([]string{"ask", "--home", homeDir, "--request", reqID, "--image", shot2}, &out, &errb, cli.Deps{})
	if code == 0 {
		t.Fatal("expected agy harness error on image-only --answer")
	}
	if !strings.Contains(strings.ToLower(errb.String()), "image") {
		t.Fatalf("expected image error on --answer, got stderr=%q", errb.String())
	}
	events, err = h.Events(reqID)
	if err != nil {
		t.Fatal(err)
	}
	inputCount := 0
	for _, ev := range events {
		if ev.Type == record.EvInput {
			inputCount++
		}
	}
	if inputCount != 2 {
		t.Fatalf("EvInput count = %d, want 2 (start + --answer image-only)", inputCount)
	}
}
