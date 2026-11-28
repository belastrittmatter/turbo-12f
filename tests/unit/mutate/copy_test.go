package mutate_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopyModuleSkipsIgnoredDirsAndKeepsEmbeddedDist(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "copy")

	writeTestFile(t, src, "go.mod", "module example.com/test\n\ngo 1.27\n\nignore ./docs-site\n\nignore (\n\t./.next\n\tcache/.source // generated docs\n)\n")
	writeTestFile(t, src, ".git/HEAD", "ref: refs/heads/main\n")
	writeTestFile(t, src, "node_modules/pkg/index.js", "export {};\n")
	writeTestFile(t, src, "internal/ui/web/node_modules/pkg/index.js", "export {};\n")
	writeTestFile(t, src, ".next/cache/chunk.js", "0\n")
	writeTestFile(t, src, "nested/.next/keep.js", "export const nestedNext = true;\n")
	writeTestFile(t, src, "cache/.source/index.ts", "export const docs = [];\n")
	writeTestFile(t, src, "nested/cache/.source/index.ts", "export const nested = [];\n")
	writeTestFile(t, src, "other/.source/keep.go", "package keep\n")
	writeTestFile(t, src, "docs-site/package.json", "{}\n")
	writeTestFile(t, src, "testdata/docs-site/fixture.txt", "keep\n")
	writeTestFile(t, src, "internal/ui/web/dist/index.html", "<html></html>\n")
	writeTestFile(t, src, "pkg/a.go", "package pkg\n")

	if err := mutate.CopyModule(src, dst); err != nil {
		t.Fatalf("CopyModule: %v", err)
	}

	for _, skipped := range []string{".git", "node_modules", "internal/ui/web/node_modules", ".next", "cache/.source", "nested/cache/.source", "docs-site"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(skipped))); !os.IsNotExist(err) {
			t.Errorf("%s copied into %s, want skipped", skipped, dst)
		}
	}
	for _, kept := range []string{"go.mod", "internal/ui/web/dist/index.html", "testdata/docs-site/fixture.txt", "nested/.next/keep.js", "other/.source/keep.go", "pkg/a.go"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(kept))); err != nil {
			t.Errorf("expected %s to be copied: %v", kept, err)
		}
	}
}

func TestCopyModuleCopiesRootWithSkippedName(t *testing.T) {
	t.Parallel()
	for _, dirName := range []string{"docs-site", "node_modules"} {
		t.Run(dirName, func(t *testing.T) {
			t.Parallel()
			src := filepath.Join(t.TempDir(), dirName)
			dst := filepath.Join(t.TempDir(), "copy")

			writeTestFile(t, src, "go.mod", "module example.com/test\n\nignore ./"+dirName+"\n")
			writeTestFile(t, src, "pkg/a.go", "package pkg\n")

			if err := mutate.CopyModule(src, dst); err != nil {
				t.Fatalf("CopyModule: %v", err)
			}

			if _, err := os.Stat(filepath.Join(dst, "pkg", "a.go")); err != nil {
				t.Fatalf("expected root %s module contents to be copied: %v", dirName, err)
			}
		})
	}
}
