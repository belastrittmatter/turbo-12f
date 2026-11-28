package gitio_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func writeTreeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAddedLineCountIgnoresDeletionsRenamesAndBinaries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	writeTreeFile(t, dir, "src/keep.ts", "a\nb\nc\nd\n")
	writeTreeFile(t, dir, "src/rewrite.ts", "1\n2\n3\n4\n5\n")
	writeTreeFile(t, dir, "src/gone.ts", "x\ny\nz\n")
	writeTreeFile(t, dir, "src/move.ts", "m1\nm2\nm3\nm4\nm5\nm6\nm7\nm8\nm9\nm10\n")
	writeTreeFile(t, dir, "src/editmove.ts", "e1\ne2\ne3\ne4\ne5\ne6\ne7\ne8\ne9\ne10\n")
	writeTreeFile(t, dir, "test/keep.test.ts", "t1\n")
	writeTreeFile(t, dir, "public/icon.png", "\x00\x01\x02")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")

	writeTreeFile(t, dir, "src/keep.ts", "a\nb\nc\nd\ne\nf\n")
	writeTreeFile(t, dir, "src/rewrite.ts", "10\n20\n30\n40\n50\n")
	if err := os.Remove(filepath.Join(dir, "src/gone.ts")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "mv", "src/move.ts", "src/moved.ts")
	if err := os.Remove(filepath.Join(dir, "src/editmove.ts")); err != nil {
		t.Fatal(err)
	}
	writeTreeFile(t, dir, "src/edited-moved.ts", "e1\ne2\ne3\ne4\ne5\ne6\ne7\ne8\ne9\ne10\ne11\ne12\n")
	writeTreeFile(t, dir, "test/keep.test.ts", "t1\nt2\nt3\nt4\n")
	writeTreeFile(t, dir, "public/icon.png", "\x00\x01\x02\x03\x04")
	writeTreeFile(t, dir, "public/new.bin", "\x00\xff\xfe")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")
	head := git(t, dir, "rev-parse", "HEAD")

	tree := gitio.Tree{Dir: dir}
	var seen []string
	sourceOnly := func(path string) bool {
		seen = append(seen, path)
		return strings.HasPrefix(path, "src/")
	}
	got, err := tree.AddedLineCount(base, head, sourceOnly)
	if err != nil {
		t.Fatal(err)
	}
	want := 2 + 5 + 2
	if got != want {
		t.Fatalf("AddedLineCount = %d, want %d (seen=%v)", got, want, seen)
	}
	for _, p := range seen {
		if strings.HasSuffix(p, ".png") || strings.HasSuffix(p, ".bin") {
			t.Fatalf("binary path %q should be skipped before keep filter", p)
		}
	}

	all, err := tree.AddedLineCount(base, head, nil)
	if err != nil {
		t.Fatal(err)
	}
	if all != want+3 {
		t.Fatalf("AddedLineCount with nil filter = %d, want %d", all, want+3)
	}

	same, err := tree.AddedLineCount(base, base, nil)
	if err != nil || same != 0 {
		t.Fatalf("same commit = %d, %v", same, err)
	}
	if _, err := tree.AddedLineCount(base, "no-such-commit", nil); err == nil {
		t.Fatal("expected error for unknown commit")
	}
}
