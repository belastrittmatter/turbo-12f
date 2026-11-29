package unit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// A project's Go build cache is one folder of the state home that every run of the project shares.
// Only the core's untimed build step may write it, so these tests look at who is given it.

func TestSbxGoCacheIsPrivateStableAndPerProject(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	web, err := sandbox.GoCache(home, "web")
	if err != nil {
		t.Fatal(err)
	}
	if web != filepath.Join(home, "go-cache", "web") {
		t.Errorf("cache = %q, want go-cache/web in the state home", web)
	}
	info, err := os.Lstat(web)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("cache %q: %v, %v; want a 0700 directory", web, info, err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() {
		t.Errorf("cache is not owned by this user: %v", info.Sys())
	}
	if parent, err := os.Lstat(filepath.Dir(web)); err != nil || parent.Mode().Perm() != 0o700 {
		t.Errorf("go-cache folder: %v, %v; want 0700", parent, err)
	}
	api, err := sandbox.GoCache(home, "api")
	if err != nil {
		t.Fatal(err)
	}
	none, err := sandbox.GoCache(home, "")
	if err != nil {
		t.Fatal(err)
	}
	if api == web || none == web || none == api {
		t.Errorf("projects share a cache: web %q, api %q, none %q", web, api, none)
	}
	if again, err := sandbox.GoCache(home, "web"); err != nil || again != web {
		t.Errorf("a second call gave %q, %v; want the same %q", again, err, web)
	}
	if other, err := sandbox.GoCache(t.TempDir(), "web"); err != nil || other == web {
		t.Errorf("two state homes share a cache: %q, %v", other, err)
	}
}

func TestSbxGoCacheIsMadePrivateWhenItExistsLoose(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir, err := sandbox.GoCacheDir(home, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.GoCache(home, "web"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("cache mode %v, %v; want 0700", info, err)
	}
}

func TestSbxGoCacheRefusesASymlinkAtTheCacheAndAtTheGoCacheFolder(t *testing.T) {
	t.Parallel()
	for name, link := range map[string]func(home string) string{
		"the cache": func(home string) string { return filepath.Join(home, "go-cache", "web") },
		"go-cache":  func(home string) string { return filepath.Join(home, "go-cache") },
		"dangling":  func(home string) string { return filepath.Join(home, "go-cache", "web") },
	} {
		home := t.TempDir()
		target := t.TempDir()
		if err := os.Chmod(target, 0o755); err != nil {
			t.Fatal(err)
		}
		at := link(home)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		dest := target
		if name == "dangling" {
			dest = filepath.Join(target, "missing")
		}
		if err := os.Symlink(dest, at); err != nil {
			t.Fatal(err)
		}
		if _, err := sandbox.GoCache(home, "web"); err == nil || !strings.Contains(err.Error(), "refusing build cache") {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
		if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("%s: the link's target was changed: %v, %v", name, info, err)
		}
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Errorf("%s: something was created through the link: %v", name, entries)
		}
	}
}

func TestSbxGoCacheRefusesAProjectThatIsNotAPlainFolderName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, project := range []string{"..", ".", "a/b", "../escape", `a\b`, "_none"} {
		if dir, err := sandbox.GoCache(home, project); err == nil {
			t.Errorf("project %q got the cache %q", project, dir)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "go-cache")); err == nil {
		t.Error("a refused project left a go-cache folder")
	}
}

func TestSbxDockerRunArgvMountsTheGoCacheReadWriteOnlyWhenGiven(t *testing.T) {
	t.Parallel()
	with := sandbox.DockerRunArgv("n", "img", "/wt", "/vh", "/tmp/t", "/home/x/go-cache/web", map[string]string{}, []string{"go", "test", "-c"}, nil)
	if !slices.Contains(with, "/home/x/go-cache/web:/home/x/go-cache/web:rw") {
		t.Errorf("the build step's container lacks the cache mount: %v", with)
	}
	without := sandbox.DockerRunArgv("n", "img", "/wt", "/vh", "/tmp/t", "", map[string]string{}, []string{"/wt.test"}, nil)
	for _, a := range without {
		if strings.Contains(a, "go-cache") || a == ":" || strings.HasPrefix(a, ":") {
			t.Errorf("a container without the cache mounts %q: %v", a, without)
		}
	}
	if n, m := strings.Count(strings.Join(with, " "), " -v "), strings.Count(strings.Join(without, " "), " -v "); n != m+1 {
		t.Errorf("%d mounts with the cache, %d without; want one more", n, m)
	}
}

func TestSbxRunGivesAGoCacheSandboxItsGOCACHEAndOthersNone(t *testing.T) {
	t.Setenv("GOCACHE", "/host/operator/go-build")
	cache := t.TempDir()
	printCache := []string{"sh", "-c", `printf %s "$GOCACHE"`}
	run := func(box *runner.Sandbox, env map[string]string) string {
		t.Helper()
		obs, err := runner.Run(runner.Spec{Argv: printCache, Dir: t.TempDir(), Env: env, Sandbox: box})
		if err != nil || obs.ExitCode != 0 {
			t.Fatalf("run: %+v, %v", obs, err)
		}
		return obs.Stdout
	}
	if got := run(&runner.Sandbox{Adapter: "none", GoCache: cache}, nil); got != cache {
		t.Errorf("GOCACHE = %q, want the project cache %q", got, cache)
	}
	if got := run(&runner.Sandbox{Adapter: "none", GoCache: cache}, map[string]string{"GOCACHE": "/elsewhere"}); got != cache {
		t.Errorf("a caller's GOCACHE beat the project cache: %q", got)
	}
	if got := run(&runner.Sandbox{Adapter: "none"}, map[string]string{"HOME": "/vh"}); got == cache {
		t.Errorf("a sandbox without a cache got the project's: %q", got)
	}
}

// The go env file (`go env -w`) is in HOME, which the cage's earlier commands wrote; it could set
// GOFLAGS=-toolexec=... and run a worker's program with the writable shared cache.
func TestSbxRunDisablesTheGoEnvFileForACommandWithTheGoCache(t *testing.T) {
	t.Setenv("GOENV", "/home/operator/.config/go/env")
	printEnv := []string{"sh", "-c", `printf %s "$GOENV"`}
	run := func(box *runner.Sandbox, env map[string]string) string {
		t.Helper()
		obs, err := runner.Run(runner.Spec{Argv: printEnv, Dir: t.TempDir(), Env: env, Sandbox: box})
		if err != nil || obs.ExitCode != 0 {
			t.Fatalf("run: %+v, %v", obs, err)
		}
		return obs.Stdout
	}
	if got := run(&runner.Sandbox{Adapter: "none", GoCache: t.TempDir()}, map[string]string{"GOENV": "/vh/go/env"}); got != "off" {
		t.Errorf("GOENV = %q with the shared cache, want off", got)
	}
	if got := run(&runner.Sandbox{Adapter: "none"}, map[string]string{"GOENV": "/vh/go/env"}); got != "/vh/go/env" {
		t.Errorf("GOENV = %q without the cache, want the caller's", got)
	}
}

func TestRunsGoIsATierThatCallsTheGoTool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		argvs [][]string
		want  bool
	}{
		{[][]string{{"go", "test", "./..."}}, true},
		{[][]string{{"/usr/local/go/bin/go", "test"}}, true},
		{[][]string{{"make", "test"}, {"go", "build", "./..."}}, true},
		{[][]string{{"go", "test"}, nil}, true},
		{[][]string{{"pytest", "-q"}}, false},
		{[][]string{{"make"}, {"npm", "run", "build"}}, false},
		{[][]string{{"gofmt", "-l"}}, false},
		{[][]string{nil, {}}, false},
		{nil, false},
	} {
		if got := runner.RunsGo(c.argvs...); got != c.want {
			t.Errorf("RunsGo(%v) = %t, want %t", c.argvs, got, c.want)
		}
	}
}

func TestSbxOnlyTheBuildStepsOfATierGetTheGoCache(t *testing.T) {
	t.Parallel()
	cache := filepath.Join(t.TempDir(), "go-cache", "web")
	for name, command := range map[string][]string{
		"binaries":       {"go", "test", "-json", "./..."},
		"plain go test":  {"go", "test", "./..."},
		"not reproduced": {"go", "test", "-cover", "./..."},
		"other command":  {"pytest"},
	} {
		f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
		box := &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}
		_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: command, Dir: "/checkout", BuildTimeoutS: 60,
			BuildCommand: []string{"go", "build", "./..."}, Sandbox: box, GoCache: cache})
		if err != nil {
			t.Fatal(name, err)
		}
		if box.GoCache != "" {
			t.Errorf("%s: the caller's sandbox was given the cache", name)
		}
		build, rest := 0, 0
		for _, s := range f.specs {
			isBuild := s.Argv[0] == "go" && (s.Argv[1] == "build" || s.Argv[1] == "list" || s.Argv[1] == "tool" || slices.Contains(s.Argv, "-c"))
			switch {
			case isBuild && (s.Sandbox == nil || s.Sandbox.GoCache != cache):
				t.Errorf("%s: build step %v has no writable cache: %+v", name, s.Argv, s.Sandbox)
			case !isBuild && s.Sandbox != nil && s.Sandbox.GoCache != "":
				t.Errorf("%s: %v got the cache but is not a build step", name, s.Argv)
			}
			if isBuild {
				build++
			} else {
				rest++
			}
		}
		if build == 0 || rest == 0 {
			t.Errorf("%s: %d build steps and %d others ran; want both kinds seen", name, build, rest)
		}
		if name == "binaries" && build < 4 {
			t.Errorf("binaries: %d build steps (build command, list, tool, test -c) ran, want 4", build)
		}
	}
}

func TestSbxATierWithoutAGoCacheGivesItToNoStep(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range f.specs {
		if s.Sandbox.GoCache != "" {
			t.Errorf("%v got the cache %q though the tier had none", s.Argv, s.Sandbox.GoCache)
		}
	}
}

func TestCompilesOnlyIsACommandThatRunsNoProjectCode(t *testing.T) {
	t.Parallel()
	for command, want := range map[string]bool{
		"go build ./...":                  true,
		"go -C factory build ./...":       true,
		"go -x install ./cmd/t12":         true,
		"go vet ./...":                    true,
		"go list -deps ./...":             true,
		"go test -c -o x.test ./a":        true,
		"/usr/local/go/bin/go build -x .": true,
		"go test -run ^$ ./...":           false,
		"go build -toolexec ./x ./...":    false,
		"go build -toolexec=./x ./...":    false,
		"go build --toolexec=./x ./...":   false,
		"go build --toolexec ./x ./...":   false,
		"go vet -vettool=./x ./...":       false,
		"go vet -vettool ./x ./...":       false,
		"go -C factory vet -vettool=./x":  false,
		"go test -c -exec ./x ./a":        false,
		"go build -ldflags=-s -trimpath":  true,
		"go env -w GOFLAGS=-toolexec=./x": false,
		"go -C factory test ./tests/unit": false,
		"go run ./gen":                    false,
		"go generate ./...":               false,
		"make build":                      false,
		"sh -c go build":                  false,
		"go":                              false,
		"go -C":                           false,
		"":                                false,
	} {
		if got := runner.CompilesOnly(strings.Fields(command)); got != want {
			t.Errorf("CompilesOnly(%q) = %t, want %t", command, got, want)
		}
	}
}

func TestSbxAGOFLAGSThatRunsAProgramTakesTheGoCacheFromEveryBuildStep(t *testing.T) {
	t.Parallel()
	cache := filepath.Join(t.TempDir(), "go-cache", "web")
	for goflags, wantCache := range map[string]bool{
		"-toolexec=./x":         false,
		"-mod=mod -vettool ./x": false,
		"--toolexec=./x":        false,
		"-exec=./x":             false,
		"-mod=vendor -trimpath": true,
		"":                      true,
	} {
		f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
		_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
			BuildCommand: []string{"go", "build", "./..."}, Env: map[string]string{"GOFLAGS": goflags},
			Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}, GoCache: cache})
		if err != nil {
			t.Fatal(err)
		}
		cached := 0
		for _, s := range f.specs {
			if s.Sandbox != nil && s.Sandbox.GoCache != "" {
				cached++
			}
		}
		if (cached > 0) != wantCache {
			t.Errorf("GOFLAGS=%q: %d steps got the cache, want it given: %t", goflags, cached, wantCache)
		}
	}
}

func TestSbxABuildCommandThatRunsProjectCodeDoesNotGetTheGoCacheButTheCoresBuildStepsDo(t *testing.T) {
	t.Parallel()
	cache := filepath.Join(t.TempDir(), "go-cache", "web")
	for _, build := range [][]string{{"go", "-C", "factory", "test", "-run", "^$", "./..."}, {"make", "prepare"}, {"go", "run", "./gen"}} {
		f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
		_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
			BuildCommand: build, Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}, GoCache: cache})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.specs[0]; !slices.Equal(got.Argv, build) || got.Sandbox.GoCache != "" {
			t.Errorf("build command %v ran as %v with cache %q; want it without the cache", build, got.Argv, got.Sandbox.GoCache)
		}
		cored := 0
		for _, s := range f.specs[1:] {
			if s.Argv[0] == "go" {
				cored++
				if s.Sandbox.GoCache != cache {
					t.Errorf("after %v the core's step %v has no writable cache", build, s.Argv)
				}
			}
		}
		if cored < 2 {
			t.Errorf("only %d of the core's build steps ran after %v", cored, build)
		}
	}
}

// `go tool -n test2json` prints a path in the build cache when Go built the tool there. The timed run
// is denied the cache, so the core copies the tool out of it before the run.
func TestSbxTheTest2jsonToolBuiltInTheCacheIsCopiedOutForTheTimedRun(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	tool := filepath.Join(cache, "95", "abc-d", "test2json")
	if err := os.MkdirAll(filepath.Dir(tool), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nthe tool\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	verifyHome := t.TempDir()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
	f.tool = tool + "\n"
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "-json", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: verifyHome, Adapter: "landlock"}, GoCache: cache})
	if err != nil {
		t.Fatal(err)
	}
	bins := f.binaries()
	if len(bins) != 1 {
		t.Fatalf("%d test binaries ran, want 1", len(bins))
	}
	staged := bins[0].Argv[0]
	if filepath.Dir(filepath.Dir(staged)) != filepath.Dir(verifyHome) || filepath.Base(staged) != "test2json" {
		t.Errorf("the timed run was given %q, want a copy of the tool in the run's directory under %q", staged, verifyHome)
	}
	if strings.HasPrefix(staged, cache) {
		t.Errorf("the timed run was given a path in the build cache, which it cannot read: %q", staged)
	}
}

func TestSbxTheTest2jsonToolOutsideTheCacheIsLeftWhereItIs(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
	f.tool = "/goroot/pkg/tool/test2json\n"
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "-json", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}, GoCache: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if bins := f.binaries(); len(bins) != 1 || bins[0].Argv[0] != "/goroot/pkg/tool/test2json" {
		t.Errorf("binaries %+v, want the tool run where `go tool -n` printed it", bins)
	}
}

func TestSbxATest2jsonPathThatLeavesTheCacheThroughALinkIsRefusedNotCopied(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("s3cret"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(cache, "test2json")
	if err := os.Symlink(secret, tool); err != nil {
		t.Fatal(err)
	}
	verifyHome := t.TempDir()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
	f.tool = tool + "\n"
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "-json", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: verifyHome, Adapter: "landlock"}, GoCache: cache})
	if err == nil || !strings.Contains(err.Error(), "leaves the build cache") {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if len(f.binaries()) != 0 {
		t.Error("the tests ran after the refusal")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(verifyHome), "gotest-*", "*")); len(left) != 0 {
		t.Errorf("something was copied into the run's directory: %v", left)
	}
}
