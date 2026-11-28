package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRollingTailAndResolveFromBound(t *testing.T) {
	var tail rollingTail
	_, _ = tail.Write([]byte("line 1\n\nline 2\r\n"))
	got := tail.snapshot()
	if len(got) != 2 || got[0] != "line 1" || got[1] != "line 2" {
		t.Fatalf("tail = %+v", got)
	}

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reqID := "r-20261128-090000-1234"
	if _, err := home.Create(reqID, map[string]any{"title": "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Type:   record.EvProductBound,
		Detail: map[string]any{"repo": "/tmp/t12/bakery-blog", "github": "acme/bakery-blog"},
	}); err != nil {
		t.Fatal(err)
	}
	dir, prod, gh := resolveFromBound(home, reqID, "", "")
	if prod != "bakery-blog" || gh != "acme/bakery-blog" || dir == "" {
		t.Fatalf("resolveFromBound = %q, %q, %q", dir, prod, gh)
	}
}

func TestFilterWorkerEnvStripsSSHAndEmptyKeys(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
		"SSH_CLIENT=1.2.3.4",
		"SSH_TTY=/dev/pts/0",
		"GEMINI_API_KEY=",
		"ANTHROPIC_API_KEY=  ",
		"T12_HARNESS=claude",
	}
	rm := &product.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"}
	env := filterWorkerEnv(base, "/tmp/h", "", "", rm, "full")
	for _, kv := range env {
		if strings.HasPrefix(kv, "SSH_") || strings.HasPrefix(kv, "GEMINI_API_KEY=") || strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			t.Fatalf("unexpected env var %q in %v", kv, env)
		}
	}
	if !slices.Contains(env, "T12_HARNESS=agy") || !slices.Contains(env, "T12_MODEL=gemini-4-neon") {
		t.Fatalf("missing overridden role model in %v", env)
	}
	if slices.Contains(env, "T12_HARNESS=claude") {
		t.Fatalf("duplicate T12_HARNESS in %v", env)
	}
}

func TestStageAndClearAskTask(t *testing.T) {
	homeDir := t.TempDir()
	srcDir := t.TempDir()
	imgSrc := filepath.Join(srcDir, "shot.png")
	if err := os.WriteFile(imgSrc, []byte("pngdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	rels, err := backend.StageTaskImages(homeDir, "r-1", []string{imgSrc})
	if err != nil || len(rels) != 1 {
		t.Fatalf("StageTaskImages = %v, %v", rels, err)
	}
	if err := backend.SaveAskTask(homeDir, "r-1", backend.AskTask{Kind: "start", RequestID: "r-1", Images: rels}); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := backend.LoadAskTask(homeDir, "r-1")
	if err != nil || !ok || len(loaded.Images) != 1 {
		t.Fatalf("LoadAskTask = %+v, ok=%v, err=%v", loaded, ok, err)
	}
	if err := backend.ClearAskTask(homeDir, "r-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := backend.LoadAskTask(homeDir, "r-1"); ok {
		t.Fatalf("expected task cleared")
	}
	if _, err := os.Stat(backend.TaskImagesDir(homeDir, "r-1")); !os.IsNotExist(err) {
		t.Fatalf("expected images dir removed, err=%v", err)
	}
}
