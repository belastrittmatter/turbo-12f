// Package gocacheseed gives a task of a test fixture a Go build cache that already holds the
// standard library. The factory keeps a cache per task in its verify-home, so every fixture's first
// `go test` compiled the standard library again: 38 CPU seconds for a toy module, and dozens of
// fixtures in one package. The seed is one cache, built once, whose files are hard linked into each
// task's cache.
//
// Only the entries of the compiled objects (`-d` files, named by the hash of their content) are
// linked; the small index entries (`-a`) are copied, because go replaces them in place when it
// stores a new result for the same action, and a linked file would change in every task.
package gocacheseed

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

// T is the part of testing.T the seed needs.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
}

// warm is a test file that imports what the toy products' tests import, and a package the toy
// products vet.
const warm = `package toy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var _ = []any{bufio.NewReader, bytes.NewBuffer, context.Background, json.Marshal, errors.New, fmt.Sprint, io.EOF,
	os.Stat, exec.Command, filepath.Join, regexp.MustCompile, runtime.GC, sort.Strings, strconv.Itoa, strings.Join,
	(*sync.Mutex)(nil), time.Now}

func TestWarm(t *testing.T) {}
`

// builds are the commands the seed runs: the toy products' tests are built plain and with -trimpath
// (which changes the compile of every package, the standard library too), and vetted.
var builds = [][]string{
	{"test", "-c", "-o", "toy.test", "."},
	{"test", "-c", "-trimpath", "-o", "toy.test", "."},
	{"vet", "."},
}

var (
	once    sync.Once
	cache   string
	cacheOK error
)

// Seed fills the build cache of the task taskID in the state home with the seed's entries. Call it
// after `t12 init` and before the task is prepared.
func Seed(t T, home, taskID string) {
	t.Helper()
	once.Do(func() { cache, cacheOK = build() })
	if cacheOK != nil {
		t.Fatalf("gocacheseed: %v", cacheOK)
	}
	dst := filepath.Join(sandbox.VerifyHome(home, taskID), ".cache", "go-build")
	if err := link(cache, dst); err != nil {
		t.Fatalf("gocacheseed: %v", err)
	}
}

// build returns the seed cache, building it when no test binary has: the cache is shared by every
// test binary run by the same user with the same Go (the folder's name is the hash of what `go env`
// says), and a lock makes the second one wait for the first.
func build() (string, error) {
	env, err := exec.Command("go", "env", "GOVERSION", "GOROOT", "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS").Output()
	if err != nil {
		return "", fmt.Errorf("go env: %w", err)
	}
	sum := sha256.Sum256(fmt.Appendf(append(env, warm...), "%q", builds))
	parent := privatetmp.Parent
	if parent == "" {
		parent = os.TempDir()
	}
	dir := filepath.Join(parent, fmt.Sprintf("t12-gocache-%d-%s", os.Getuid(), hex.EncodeToString(sum[:5])))
	if err := trusted(dir); err != nil {
		// Not ours: a private one for this process, in the private folder of the run.
		if dir, err = os.MkdirTemp(os.TempDir(), "t12-gocache-"); err != nil {
			return "", err
		}
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	goCache := filepath.Join(dir, "cache")
	if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
		return goCache, nil
	}
	src := filepath.Join(dir, "src")
	for rel, text := range map[string]string{"go.mod": "module toy\n\ngo 1.27\n", "warm_test.go": warm} {
		if err := os.MkdirAll(src, 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(src, rel), []byte(text), 0o600); err != nil {
			return "", err
		}
	}
	for _, args := range builds {
		cmd := exec.Command("go", args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOCACHE="+goCache)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
		return "", err
	}
	return goCache, nil
}

// trusted makes dir (0700) or accepts one that is a directory of this user, never a symlink: the
// parent is a temp dir other users write to.
func trusted(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("%s is not a directory of this user", dir)
	}
	return nil
}

// link makes dst a copy of the cache src: its object files hard linked, the rest copied. Files
// dst already has are kept.
func link(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if _, err := os.Lstat(target); err == nil {
			return nil
		}
		if strings.HasSuffix(path, "-d") {
			if err := os.Link(path, target); err == nil {
				return nil
			}
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
