package agyrpc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
)

func TestAnAgentsEntryAtTheSessionRootRefusesTheSession(t *testing.T) {
	t.Parallel()
	for name, plant := range map[string]func(t *testing.T, root string){
		"mcp config": func(t *testing.T, root string) { writeFile(t, filepath.Join(root, ".agents", "mcp_config.json"), "{}") },
		"hooks":      func(t *testing.T, root string) { writeFile(t, filepath.Join(root, ".agents", "hooks.json"), "{}") },
		"plugin": func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, ".agents", "plugins", "x", "plugin.json"), "{}")
		},
		"skill": func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, ".agents", "skills", "x", "SKILL.md"), "x")
		},
		"empty dir": func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, ".agents"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"file": func(t *testing.T, root string) { writeFile(t, filepath.Join(root, ".agents"), "x") },
		"dangling symlink": func(t *testing.T, root string) {
			if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(root, ".agents")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			plant(t, root)
			err := agyrpc.CheckWorkspace(root)
			if err == nil || !strings.Contains(err.Error(), filepath.Join(root, ".agents")) {
				t.Fatalf("err = %v, want a refusal naming %s", err, filepath.Join(root, ".agents"))
			}
		})
	}
}

func TestAgentsBelowTheSessionRootOrNoneAtAllStartsTheSession(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := agyrpc.CheckWorkspace(root); err != nil {
		t.Fatalf("no .agents: %v", err)
	}
	// agy reads `.agents` only from its working directory up to the project root, never below it.
	writeFile(t, filepath.Join(root, "factory", ".agents", "skills", "x", "SKILL.md"), "x")
	if err := agyrpc.CheckWorkspace(root); err != nil {
		t.Fatalf("nested .agents: %v", err)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
