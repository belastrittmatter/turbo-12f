package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// The project's Go build cache is written by the core's untimed build step and by nothing else:
// not the timed test process, not a gate, not another project's build.
func TestSbxCageGoCacheIsWritableInTheBuildStepAndDeniedEverywhereElse(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	home := filepath.Join(c.root, "state")
	cache, err := sandbox.GoCache(home, "web")
	if err != nil {
		t.Fatal(err)
	}
	other, err := sandbox.GoCache(home, "api")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "entry"), []byte("a cache entry\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	built, planted, read := filepath.Join(cache, "from-build"), filepath.Join(cache, "from-test"), filepath.Join(cache, "entry")

	// A stand-in `go` the cage can run: it reports its GOCACHE, then writes the cache, reads it and
	// writes another project's, as the build step and the timed run of a tier may or may not.
	bin := filepath.Join(c.root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	goBin := filepath.Join(bin, "go")
	script := "#!/bin/sh\necho \"$GOCACHE\"\necho built > \"$GOCACHE/from-build\" && cat \"$GOCACHE/entry\" && echo x > \"$T12_OTHER/from-build\"\n"
	if err := os.WriteFile(goBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	box := *c.sb
	box.ReadOnly = []string{bin}
	tier := func(build ...string) runner.TierResult {
		t.Helper()
		res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(c.root, "lock")}}.RunTier(runner.TierSpec{
			Tier: "unit", Dir: c.worktree, Sandbox: &box, GoCache: cache, BuildTimeoutS: 30,
			Env:          map[string]string{"T12_OTHER": other},
			BuildCommand: build,
			Command:      []string{"sh", "-c", `echo "[$GOCACHE]"; echo x > "$1"; cat "$2"`, "sh", planted, read},
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// The build step (a compile-only command) ran in the cage with the cache as GOCACHE and wrote it; it
	// could not write another project's, so this build fails and the tests do not run.
	res := tier(goBin, "build", "./...")
	if res.Build == nil || res.Build.Sandbox != "landlock" || !strings.HasPrefix(res.Build.Stdout, cache+"\n") {
		t.Fatalf("build: %+v", res.Build)
	}
	if data, err := os.ReadFile(built); err != nil || string(data) != "built\n" {
		t.Errorf("the build step did not write the cache: %q, %v", data, err)
	}
	if !res.BuildFailed() || !strings.Contains(res.Build.Stderr, "ermission denied") {
		t.Errorf("the build step wrote another project's cache (or failed otherwise): %+v", res.Build)
	}
	if _, err := os.Stat(filepath.Join(other, "from-build")); err == nil {
		t.Error("the build step of one project wrote the cache of another")
	}
	if res.Test.Argv != nil {
		t.Fatalf("the failed build still ran the tests: %+v", res.Test)
	}

	// A build command that runs project code (`go test -run '^$'` runs TestMain) is not given the cache.
	if err := os.Remove(built); err != nil {
		t.Fatal(err)
	}
	res = tier(goBin, "test", "-run", "^$", "./...")
	if !res.BuildFailed() || strings.Contains(res.Build.Stdout, cache) || !strings.Contains(res.Build.Stderr, "ermission denied") {
		t.Errorf("a build command that runs tests was given the cache: %+v", res.Build)
	}
	if _, err := os.Stat(built); err == nil {
		t.Error("a build command that runs tests wrote the cache")
	}

	// The timed run goes ahead after a build that is fine, and is denied the cache altogether.
	script = "#!/bin/sh\necho \"$GOCACHE\"\necho built-again > \"$GOCACHE/from-build\"\n"
	if err := os.WriteFile(goBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	res = tier(goBin, "build", "./...")
	if res.BuildFailed() {
		t.Fatalf("second tier: %+v", res)
	}
	if res.Test.ExitCode == 0 || strings.Count(res.Test.Stderr, "ermission denied") < 2 {
		t.Errorf("the timed run was not denied the cache (write and read): %+v", res.Test)
	}
	if strings.Contains(res.Test.Stdout, cache) {
		t.Errorf("the timed run was told the cache: %q", res.Test.Stdout)
	}
	if _, err := os.Stat(planted); err == nil {
		t.Error("the timed run wrote into the cache")
	}

	// A gate or any other command in the cage has the sandbox of the tier, without the cache: no write, no read.
	for name, script := range map[string]string{"write": `echo x > "$1"`, "read": `cat "$1"`, "list": `ls "$1"`} {
		target := planted
		if name != "write" {
			target = read
		}
		if name == "list" {
			target = cache
		}
		if obs := c.run(t, "sh", "-c", script, "sh", target); obs.ExitCode == 0 || !strings.Contains(obs.Stderr, "ermission denied") {
			t.Errorf("a command outside the build step could %s the cache: %+v", name, obs)
		}
	}
	// Negative control: with no cage the same write goes through.
	if obs := c.loose(t, "sh", "-c", `echo x > "$1"`, "sh", planted); obs.ExitCode != 0 {
		t.Fatalf("control run: %+v", obs)
	}
}
