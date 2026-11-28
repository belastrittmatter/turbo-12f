package unit

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
)

func writeRef(t *testing.T) (string, evidence.Ref) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("FAIL: test_x\n"))
	if err != nil {
		t.Fatal(err)
	}
	return home, ref
}

func withPath(ref evidence.Ref, path string) evidence.Ref {
	copy := evidence.Ref{}
	maps.Copy(copy, ref)
	copy["path"] = path
	return copy
}

func wantRefused(t *testing.T, err error, fragment string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Errorf("got %v, want an error containing %q", err, fragment)
	}
}

func TestAGenuineRefVerifies(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if err := evidence.VerifyRef(home, ref); err != nil {
		t.Errorf("genuine ref refused: %v", err)
	}
}

func TestAChangedByteIsCaught(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if err := os.WriteFile(ref["path"].(string), []byte("PASS: test_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, ref), "evidence changed")
}

func TestAMissingFileIsCaught(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if err := os.Remove(ref["path"].(string)); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, ref), "evidence missing")
}

func TestARefWithoutProvenanceIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	ref["provenance"] = "worker-said-so"
	wantRefused(t, evidence.VerifyRef(home, ref), "missing provenance")
}

func TestASymlinkInsideTheHomeIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	link := filepath.Join(filepath.Dir(ref["path"].(string)), "link.txt")
	if err := os.Symlink(ref["path"].(string), link); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, withPath(ref, link)), "symlinked")
}

func TestAPathOutsideTheHomeIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	outside := filepath.Join(filepath.Dir(home), "red.txt")
	if err := os.WriteFile(outside, []byte("FAIL: test_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, withPath(ref, filepath.Join(home, "..", "red.txt"))), "escapes the state home")
}

func TestAPathThroughALinkedFolderOutsideTheHomeIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	outside := filepath.Join(filepath.Dir(home), "elsewhere")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "red.txt"), []byte("FAIL: test_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "evidence", "via")); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, withPath(ref, filepath.Join(home, "evidence", "via", "red.txt"))), "escapes the state home")
}

func TestAnEvidenceNameThatLeavesTheEvidenceDirectoryIsRefused(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	for _, name := range []string{"../escape.txt", "../../escape.txt", "unit/../../escape.txt", "..", "."} {
		_, err := evidence.Write(home, "demo-1", name, []byte("x"))
		wantRefused(t, err, "leaves the evidence directory")
	}
	if _, err := os.Stat(filepath.Join(home, "evidence", "escape.txt")); err == nil {
		t.Error("a refused name was written")
	}
	ref, err := evidence.Write(home, "demo-1", "unit/red.txt", []byte("x"))
	if err != nil || ref["path"] != filepath.Join(home, "evidence", "demo-1", "unit", "red.txt") {
		t.Errorf("a lane's unit/ subdirectory is allowed: %v, %v", ref, err)
	}
}
