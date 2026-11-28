package unit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// The cage's TMPDIR must not be on the state home's disk: the factory's own tests write thousands of
// fsynced files, and on a disk that made the unit tier slow by chance.

func TestSbxVerificationTempDirIsPrivatePerTaskAndNotInTheStateHome(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1"); _ = sandbox.RemoveTempDir(home, "demo-2") })
	env, err := sandbox.VerificationEnv(home, "demo-1")
	if err != nil {
		t.Fatal(err)
	}
	tmp := env["TMPDIR"]
	if tmp != sandbox.TempDir(home, "demo-1") {
		t.Errorf("TMPDIR = %q, want the task's TempDir %q", tmp, sandbox.TempDir(home, "demo-1"))
	}
	if filepath.Dir(tmp) != filepath.Clean(os.TempDir()) {
		t.Errorf("TMPDIR = %q is not directly under the host temp dir %q", tmp, os.TempDir())
	}
	for _, inside := range []string{home, env["HOME"]} {
		if tmp == inside || strings.HasPrefix(tmp, inside+string(filepath.Separator)) {
			t.Errorf("TMPDIR %q is inside %q, which can be on a disk", tmp, inside)
		}
	}
	if tmp == env["HOME"] {
		t.Error("TMPDIR is the verify home")
	}
	if _, err := os.Lstat(filepath.Join(env["HOME"], ".tmp")); err == nil {
		t.Error("the verify home still has a .tmp")
	}
	info, err := os.Lstat(tmp)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("TMPDIR %q: %v, %v; want a 0700 directory", tmp, info, err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() {
		t.Errorf("TMPDIR is not owned by this user: %v", info.Sys())
	}
	other, err := sandbox.VerificationEnv(home, "demo-2")
	if err != nil {
		t.Fatal(err)
	}
	if other["TMPDIR"] == tmp {
		t.Error("two tasks share one temp dir")
	}
	if sandbox.TempDir(t.TempDir(), "demo-1") == tmp {
		t.Error("two state homes share one temp dir for the same task id")
	}
	if again, err := sandbox.VerificationEnv(home, "demo-1"); err != nil || again["TMPDIR"] != tmp {
		t.Errorf("a second call gave %v, %v", again, err)
	}
}

func TestSbxVerificationTempDirIsMadePrivateWhenItExistsLoose(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	tmp := sandbox.TempDir(home, "demo-1")
	t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1") })
	if err := os.Mkdir(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.VerificationEnv(home, "demo-1"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(tmp); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("temp dir is %v, %v; want 0700", info, err)
	}
}

func TestSbxVerificationEnvRefusesASymlinkPlantedAtTheTempDir(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	tmp := sandbox.TempDir(home, "demo-1")
	t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1") })
	target := t.TempDir()
	if err := os.Chmod(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, tmp); err != nil {
		t.Fatal(err)
	}
	if env, err := sandbox.VerificationEnv(home, "demo-1"); err == nil || env != nil {
		t.Fatalf("a symlink at the temp dir was accepted: %v, %v", env, err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the link's target was changed through the link: %v, %v", info, err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Errorf("something was created through the link: %v", entries)
	}
}

func TestSbxVerificationEnvRefusesADanglingSymlinkAndAFileAtTheTempDir(t *testing.T) {
	t.Parallel()
	for name, plant := range map[string]func(path string) error{
		"dangling link": func(path string) error { return os.Symlink("/nonexistent/t12-nowhere", path) },
		"file":          func(path string) error { return os.WriteFile(path, []byte("in the way"), 0o600) },
	} {
		home := t.TempDir()
		t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1") })
		if err := plant(sandbox.TempDir(home, "demo-1")); err != nil {
			t.Fatal(err)
		}
		if env, err := sandbox.VerificationEnv(home, "demo-1"); err == nil || env != nil {
			t.Errorf("%s: accepted: %v, %v", name, env, err)
		}
	}
}

func TestSbxRemoveTempDirRemovesALinkAndNeverItsTarget(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := t.TempDir()
	keep := filepath.Join(target, "keep")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, sandbox.TempDir(home, "demo-1")); err != nil {
		t.Fatal(err)
	}
	if err := sandbox.RemoveTempDir(home, "demo-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(sandbox.TempDir(home, "demo-1")); err == nil {
		t.Error("the link is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("the link's target lost its file: %v", err)
	}
}

// ---- the timed run starts from an empty temp dir ----

func TestSbxTimedRunGetsAnEmptyTempDirAndTheBuildsKeepTheTaskOne(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	stale := filepath.Join(temp, "timed", "left-by-an-earlier-step")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	buildFile := filepath.Join(temp, "build-scratch")
	if err := os.WriteFile(buildFile, []byte("a lane's build"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newGoTierFake(goList(pkg("m/a", "/checkout/a", true)))
	sawEmpty := false
	f.onRun = func(s runner.Spec) {
		entries, err := os.ReadDir(s.Env["TMPDIR"])
		sawEmpty = err == nil && len(entries) == 0 && s.Env["TMPDIR"] == filepath.Join(temp, "timed")
	}
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: []string{"go", "test", "./..."}, Dir: "/checkout", BuildTimeoutS: 60,
		Env:     map[string]string{"HOME": "/vh", "TMPDIR": temp},
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), TempDir: temp, Adapter: "landlock"}})
	if err != nil {
		t.Fatal(err)
	}
	if !sawEmpty {
		t.Error("the test binary did not start with TMPDIR at an empty folder inside the task's temp dir")
	}
	if _, err := os.Stat(buildFile); err != nil {
		t.Errorf("emptying the timed folder touched the rest of the task's temp dir: %v", err)
	}
	built := 0
	for _, s := range f.specs {
		if filepath.Base(s.Argv[0]) == "go" {
			built++
			if s.Env["TMPDIR"] != temp {
				t.Errorf("a build step ran with TMPDIR %q, want the task's %q", s.Env["TMPDIR"], temp)
			}
		}
	}
	if built == 0 {
		t.Error("no build step ran")
	}
}

func TestSbxTimedRunOfAnyOtherCommandGetsAnEmptyTempDirToo(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(temp, "timed"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "timed", "stale"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var seen string
	var left int
	exec := func(s runner.Spec) (runner.Observation, error) {
		seen = s.Env["TMPDIR"]
		entries, _ := os.ReadDir(seen)
		left = len(entries)
		return runner.Observation{Argv: s.Argv, Sandbox: "landlock"}, nil
	}
	tiers := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: exec}
	_, err := tiers.RunTier(runner.TierSpec{Tier: "unit", Command: []string{"pytest"}, Dir: "/checkout",
		Env:     map[string]string{"TMPDIR": temp},
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), TempDir: temp, Adapter: "landlock"}})
	if err != nil {
		t.Fatal(err)
	}
	if seen != filepath.Join(temp, "timed") || left != 0 {
		t.Errorf("the test process got TMPDIR %q with %d entries; want an empty %q", seen, left, filepath.Join(temp, "timed"))
	}
}

func TestMountScratchCreatesPrivateDirUnderStateHomeCheckouts(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	evalHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := sandbox.MountScratch(home, "eng-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	wantParent := filepath.Join(evalHome, "checkouts")
	if filepath.Dir(dir) != wantParent {
		t.Errorf("MountScratch parent = %q, want %q", filepath.Dir(dir), wantParent)
	}
	if !strings.HasPrefix(filepath.Base(dir), "eng-") {
		t.Errorf("MountScratch base = %q, want prefix eng-", filepath.Base(dir))
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("MountScratch %q: %v, %v; want 0700 directory", dir, info, err)
	}
	if _, err := sandbox.MountScratch("   ", "eng-"); err == nil {
		t.Fatal("MountScratch accepted empty home")
	}
	linkHome := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(linkHome, "checkouts")); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.MountScratch(linkHome, "eng-"); err == nil {
		t.Fatal("MountScratch followed symlinked checkouts directory")
	}
}

func TestMountScratchSweepsStaleCheckoutsOpportunistically(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	checkoutsRoot := filepath.Join(home, "checkouts")
	stale := filepath.Join(checkoutsRoot, "engineer-crashed-old")
	fresh := filepath.Join(checkoutsRoot, "engineer-live-new")
	for _, d := range []string{stale, fresh} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(stale, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	dir, err := sandbox.MountScratch(home, "eng-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale checkout %s survived MountScratch sweep: %v", stale, err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh checkout %s was unexpectedly swept: %v", fresh, err)
	}
}

func TestSweepCheckoutsRemovesStaleEntriesPreservesFreshChildrenAndRefusesSymlinkRoot(t *testing.T) {
	t.Parallel()
	emptyHome := t.TempDir()
	if n, err := sandbox.SweepCheckouts(emptyHome, time.Hour); err != nil || n != 0 {
		t.Fatalf("missing checkouts dir: (%d, %v), want (0, nil)", n, err)
	}

	home := t.TempDir()
	root := filepath.Join(home, "checkouts")
	staleFlat := filepath.Join(root, "gitleaks-old")
	freshFlat := filepath.Join(root, "ui-base-fresh")
	staleNested := filepath.Join(root, "r-old", "install")
	activeNested := filepath.Join(root, "r-active", "install")
	for _, d := range []string{staleFlat, freshFlat, staleNested, activeNested} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	linkTarget := t.TempDir()
	keepFile := filepath.Join(linkTarget, "keep")
	if err := os.WriteFile(keepFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleLink := filepath.Join(root, "engineer-link")
	if err := os.Symlink(linkTarget, staleLink); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{staleFlat, staleNested, filepath.Dir(staleNested), filepath.Dir(activeNested)} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := sandbox.SweepCheckouts(home, time.Hour)
	if err != nil {
		t.Fatalf("SweepCheckouts: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2 (staleFlat + staleNested)", removed)
	}
	for _, gone := range []string{staleFlat, filepath.Dir(staleNested)} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed, err=%v", gone, err)
		}
	}
	for _, kept := range []string{freshFlat, activeNested, keepFile} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected %s to survive, err=%v", kept, err)
		}
	}

	removedAll, err := sandbox.SweepCheckouts(home, 0)
	if err != nil {
		t.Fatalf("SweepCheckouts(0): %v", err)
	}
	if removedAll != 3 {
		t.Fatalf("SweepCheckouts(0) removed = %d, want 3", removedAll)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("removing symlink entry touched target file: %v", err)
	}

	linkHome := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "untouched")
	if err := os.WriteFile(outsideFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linkHome, "checkouts")); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.SweepCheckouts(linkHome, 0); err == nil {
		t.Fatal("SweepCheckouts followed symlinked checkouts directory")
	}
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("outside target lost file: %v", err)
	}
}

func TestSweepIdleCheckoutsRemovesOrphansAndKeepsFreshJobCheckouts(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := filepath.Join(home, "checkouts")
	orphanEng := filepath.Join(root, "engineer-crash-1")
	orphanReq := filepath.Join(root, "r-crash-1", "gate")
	freshJob := filepath.Join(root, "job-checkout-live")
	staleJob := filepath.Join(root, "job-checkout-stale")
	for _, d := range []string{orphanEng, orphanReq, freshJob, staleJob} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-sandbox.StaleCheckoutAge - time.Hour)
	if err := os.Chtimes(staleJob, old, old); err != nil {
		t.Fatal(err)
	}

	removed, err := sandbox.SweepIdleCheckouts(home)
	if err != nil {
		t.Fatalf("SweepIdleCheckouts: %v", err)
	}
	if removed != 3 {
		t.Fatalf("removed = %d, want 3", removed)
	}
	for _, gone := range []string{orphanEng, filepath.Dir(orphanReq), staleJob} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed, err=%v", gone, err)
		}
	}
	if _, err := os.Stat(freshJob); err != nil {
		t.Fatalf("fresh job checkout %s was removed: %v", freshJob, err)
	}
}

func TestMountProbeDetectsEmptyGhostDirAndSurfacesUnexpectedStderr(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	depDir := filepath.Join(t.TempDir(), "node_modules")
	if err := os.MkdirAll(filepath.Join(depDir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "pkg", "index.js"), []byte("export {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	depFile := filepath.Join(t.TempDir(), "tool.bin")
	if err := os.WriteFile(depFile, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	ro := []string{depDir, depFile}
	runLocal := func(rewrite func()) func([]string) (sandbox.MountProbeResult, error) {
		return func(argv []string) (sandbox.MountProbeResult, error) {
			if rewrite != nil {
				rewrite()
			}
			err := exec.Command(argv[0], argv[1:]...).Run()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if err != nil {
				return sandbox.MountProbeResult{}, err
			}
			return sandbox.MountProbeResult{ExitCode: code}, nil
		}
	}

	if err := sandbox.CheckDockerMounts(checkout, "/home/t12", ro, runLocal(nil)); err != nil {
		t.Fatalf("valid mounts failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout, ".t12-mount-probe")); !os.IsNotExist(err) {
		t.Fatalf("probe file leaked after CheckDockerMounts: %v", err)
	}

	err := sandbox.CheckDockerMounts(checkout, "/home/t12", ro, runLocal(func() {
		_ = os.RemoveAll(depDir)
		_ = os.MkdirAll(depDir, 0o755)
	}))
	if err == nil || !strings.Contains(err.Error(), "mounted read-only") || !strings.Contains(err.Error(), depDir) {
		t.Fatalf("empty ghost directory error = %v, want mounted read-only error naming %s", err, depDir)
	}

	if err := os.MkdirAll(filepath.Join(depDir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "pkg", "index.js"), []byte("export {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = sandbox.CheckDockerMounts(checkout, "/home/t12", ro, runLocal(func() {
		_ = os.Remove(depFile)
		_ = os.Mkdir(depFile, 0o755)
	}))
	if err == nil || !strings.Contains(err.Error(), "mounted read-only") {
		t.Fatalf("directory-replacing-file error = %v, want mounted read-only error", err)
	}

	_ = os.RemoveAll(depFile)
	if err := os.WriteFile(depFile, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = sandbox.CheckDockerMounts(checkout, "/home/t12", ro, runLocal(func() {
		_ = os.Remove(filepath.Join(checkout, ".t12-mount-probe"))
	}))
	if err == nil || !strings.Contains(err.Error(), "T12_HOME") {
		t.Fatalf("missing probe error = %v, want T12_HOME error", err)
	}

	err = sandbox.CheckDockerMounts(checkout, "/home/t12", ro, func([]string) (sandbox.MountProbeResult, error) {
		return sandbox.MountProbeResult{ExitCode: 125, Stderr: "permission denied"}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "exit 125") || !strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "T12_HOME") {
		t.Fatalf("unexpected error for exit 125: %v", err)
	}
}
