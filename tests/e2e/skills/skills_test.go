package skills

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

// adapterBin is the built multiplexer: `adapterBin skills sync flags...`.
var adapterBin string

// TestMain builds the t12-adapter binary.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-skills-e2e-")
	if err != nil {
		panic(err)
	}
	adapterBin = filepath.Join(dir, "t12-adapter")
	if out, err := exec.Command("go", "build", "-o", adapterBin, "../../../cmd/t12-adapter").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type run struct {
	stdout, stderr string
	code           int
}

// adapter runs `t12-adapter skills args...` with a clean environment plus extra.
func adapter(t *testing.T, extra []string, args ...string) run {
	t.Helper()
	cmd := exec.Command(adapterBin, append([]string{"skills"}, args...)...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, extra...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return run{out.String(), errOut.String(), code}
}

type fixture struct {
	t       *testing.T
	dir     string
	cache   string
	profile string
	url     string
	served  atomic.Int32
}

// newFixture serves the standard archive on a real socket and writes a profile of one skill.
func newFixture(t *testing.T, archive []byte, pin string) *fixture {
	t.Helper()
	f := &fixture{t: t, dir: t.TempDir()}
	f.cache = filepath.Join(f.dir, "cache")
	f.profile = filepath.Join(f.dir, "project.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.served.Add(1)
		if r.URL.Path != "/owner/name/"+skillfix.Rev {
			http.NotFound(w, r)
			return
		}
		w.Write(archive)
	}))
	t.Cleanup(server.Close)
	f.url = server.URL + "/{repo}/{rev}"
	if err := os.WriteFile(f.profile, []byte(skillfix.Vitest(pin)), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) sync(extra ...string) run {
	f.t.Helper()
	args := append([]string{"sync", "--profile-json", f.profile, "--cache", f.cache}, extra...)
	return adapter(f.t, []string{skills.URLVariable + "=" + f.url}, args...)
}

func (f *fixture) cacheEntries() []string {
	entries, _ := os.ReadDir(f.cache)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestTheCommandLineSyncsAndReports(t *testing.T) {
	f := newFixture(t, skillfix.Standard(), skillfix.Pin(nil))
	got := f.sync("--update-hashes")
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	profile, err := os.ReadFile(f.profile)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := skills.DecodeJSON(profile)
	all, _ := doc.(*skills.Object).Get("skills")
	pin, _ := all.(*skills.Object).Get("vitest")
	sha, _ := pin.(*skills.Object).Get("sha256")
	want := "synced vitest@" + skillfix.Rev + " sha256=" + sha.(string) + "\n" +
		"  SKILL.md\n  references/api.md\n  references/deep/mock.md\n"
	if got.stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", got.stdout, want)
	}
	if _, err := os.Stat(filepath.Join(f.cache, "vitest@"+skillfix.Rev, "vitest", "references", "api.md")); err != nil {
		t.Error(err)
	}

	again := f.sync()
	if again.code != 0 || !strings.HasPrefix(again.stdout, "cached vitest@"+skillfix.Rev+" sha256="+sha.(string)+"\n") {
		t.Errorf("second run: exit %d, stdout %q", again.code, again.stdout)
	}
	if f.served.Load() != 1 {
		t.Errorf("the archive was served %d times, want once", f.served.Load())
	}

	none := adapter(t, nil, "sync", "--profile-json", filepath.Join(f.dir, "none.json"), "--cache", f.cache)
	if none.code != 1 || !strings.HasPrefix(none.stderr, "error: ") || none.stdout != "" {
		t.Errorf("missing profile: exit %d, stderr %q", none.code, none.stderr)
	}
}

func TestAnUnpinnedSkillWithoutUpdateHashesExitsOneAndLeavesTheCacheEmpty(t *testing.T) {
	f := newFixture(t, skillfix.Standard(), skillfix.Pin(nil))
	got := f.sync()
	if got.code != 1 || !strings.Contains(got.stderr, "--update-hashes") || got.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", got.code, got.stdout, got.stderr)
	}
	if entries := f.cacheEntries(); len(entries) != 0 {
		t.Errorf("the cache holds %v", entries)
	}
}

func TestAHashMismatchExitsOneAndTheCacheIsKept(t *testing.T) {
	f := newFixture(t, skillfix.Standard(), skillfix.Pin(nil))
	if got := f.sync("--update-hashes"); got.code != 0 {
		t.Fatal(got.stderr)
	}
	skill := filepath.Join(f.cache, "vitest@"+skillfix.Rev, "vitest", "SKILL.md")
	if err := os.WriteFile(skill, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := skillfix.Standard()
	f2 := newFixture(t, other, skillfix.Pin(map[string]any{"sha256": strings.Repeat("0", 64)}))
	f2.cache = f.cache
	got := f2.sync()
	if got.code != 1 || !strings.Contains(got.stderr, "refusing it") || !strings.Contains(got.stderr, strings.Repeat("0", 64)) {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if data, _ := os.ReadFile(skill); string(data) != "tampered\n" {
		t.Error("the refused sync replaced the cached skill")
	}
}

func TestAnUnsafeArchiveExitsOneAndLeavesTheCacheEmpty(t *testing.T) {
	archive := skillfix.Standard(skillfix.Reg(skillfix.Top+"/skills/vitest/../../evil", "x"))
	f := newFixture(t, archive, skillfix.Pin(nil))
	got := f.sync("--update-hashes")
	if got.code != 1 || !strings.HasPrefix(got.stderr, "error: ") || !strings.Contains(got.stderr, "unsafe archive member name") {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if entries := f.cacheEntries(); len(entries) != 0 {
		t.Errorf("the cache holds %v", entries)
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	for label, args := range map[string][]string{
		"no command":       nil,
		"unknown command":  {"fetch"},
		"no cache":         {"sync", "--profile-json", "p.json"},
		"no profile":       {"sync", "--cache", "c"},
		"unknown flag":     {"sync", "--profile-json", "p.json", "--cache", "c", "--force"},
		"extra argument":   {"sync", "--profile-json", "p.json", "--cache", "c", "extra"},
		"flag without arg": {"sync", "--profile-json"},
	} {
		got := adapter(t, nil, args...)
		if got.code != 2 || got.stdout != "" || got.stderr == "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", label, got.code, got.stdout, got.stderr)
		}
	}
}

// TestTheRealURLIsCodeloadGithubCom runs without the test variable and sends the download
// through a local proxy, which sees which host the program asks for and refuses it.
func TestTheRealURLIsCodeloadGithubCom(t *testing.T) {
	var asked atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.Host)
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	f := newFixture(t, skillfix.Standard(), skillfix.Pin(nil))
	got := adapter(t, []string{"HTTPS_PROXY=" + proxy.URL, "https_proxy=" + proxy.URL},
		"sync", "--profile-json", f.profile, "--cache", f.cache, "--update-hashes")
	if got.code != 1 || !strings.Contains(got.stderr, "cannot fetch https://codeload.github.com/owner/name/tar.gz/"+skillfix.Rev) {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if v := asked.Load(); v != "CONNECT codeload.github.com:443" {
		t.Errorf("the proxy was asked %v", v)
	}
	if f.served.Load() != 0 {
		t.Error("the test server was used without the variable")
	}
	if !slices.Equal(f.cacheEntries(), nil) {
		t.Errorf("the cache holds %v", f.cacheEntries())
	}
}
