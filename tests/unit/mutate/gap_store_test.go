package mutate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func TestCanonicalDoesNotEscapeHTML(t *testing.T) {
	t.Parallel()
	got, err := store.Canonical(map[string]any{"cmd": "a<b && c>d"})
	if err != nil {
		t.Fatal(err)
	}
	// Every hash is taken over these bytes: an escaped form would change them.
	if want := `{"cmd":"a<b && c>d"}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCanonicalRefusesAValueJSONCannotEncode(t *testing.T) {
	t.Parallel()
	if got, err := store.Canonical(map[string]any{"c": make(chan int)}); err == nil {
		t.Errorf("encoded a channel as %s", got)
	}
}

func TestSaveJSONRefusesAValueJSONCannotEncodeAndWritesNothing(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "run.json")
	if err := store.SaveJSON(file, map[string]any{"c": make(chan int)}); err == nil {
		t.Error("an unencodable value was saved")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a file exists after the failed save")
	}
}

func TestSHA256FileFailsWhenTheFileCannotBeRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // opens fine, reading it fails
	if sum, err := store.SHA256File(dir); err == nil {
		t.Errorf("hashed a directory: %s", sum)
	}
}

func TestAtomicWriteFailsWhenTheParentCannotBeCreated(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.AtomicWrite(filepath.Join(blocker, "sub", "x"), []byte("y"), 0o600); err == nil {
		t.Error("wrote below a regular file")
	}
}

func TestAtomicWriteFailsWhenTheDirectoryIsNotWritable(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := store.AtomicWrite(filepath.Join(dir, "x"), []byte("y"), 0o600); err == nil {
		t.Error("wrote into a read-only directory")
	}
}

func TestMkdirPrivateTightensAnExistingDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { // the umask may have narrowed it
		t.Fatal(err)
	}
	if err := store.MkdirPrivate(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("mode %o, want 700", info.Mode().Perm())
	}
}

func TestMkdirPrivateFailsBelowARegularFile(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.MkdirPrivate(filepath.Join(blocker, "sub")); err == nil {
		t.Error("made a directory below a regular file")
	}
}

func TestEnsureInsideRefusesTheParentOfHome(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := store.EnsureInside(filepath.Dir(home), home)
	if err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Errorf("the directory above home was accepted: %v", err)
	}
}

func TestEnsureInsideFailsWhenHomeDoesNotExist(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if got, err := store.EnsureInside(filepath.Join(root, "x"), filepath.Join(root, "no-such-home")); err == nil {
		t.Errorf("accepted a home that does not exist: %q", got)
	}
}

func TestEnsureInsideFailsWhenAParentOfThePathIsAFile(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := store.EnsureInside(filepath.Join(home, "file", "child", "x"), home); err == nil {
		t.Errorf("accepted a path below a regular file: %q", got)
	}
}

func TestReadJSONLinesFailsOnAMissingFile(t *testing.T) {
	t.Parallel()
	if got, err := store.ReadJSONLines(filepath.Join(t.TempDir(), "no-such.jsonl")); err == nil {
		t.Errorf("read a missing log: %v", got)
	}
}

func TestReadJSONLinesKeepsOnlyJSONObjects(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "log.jsonl")
	lines := "{\"a\":1}\nnull\nnot json\n\n[1,2]\n42\n{\"b\":2}\n"
	if err := os.WriteFile(file, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := store.ReadJSONLines(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["a"] == nil || got[1]["b"] == nil {
		t.Errorf("got %v, want the two objects only", got)
	}
}
