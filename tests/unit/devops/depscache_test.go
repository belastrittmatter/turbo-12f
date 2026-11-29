package devops_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

type cacheFakeDocker struct {
	log        string
	installLog string
	release    string
	imageID    string
	failNext   string
}

func installCacheFakeDocker(t *testing.T, holdFirst bool) *cacheFakeDocker {
	t.Helper()
	dir := t.TempDir()
	f := &cacheFakeDocker{
		log:        filepath.Join(dir, "calls.log"),
		installLog: filepath.Join(dir, "installs.log"),
		release:    filepath.Join(dir, "release"),
		imageID:    filepath.Join(dir, "image-id"),
		failNext:   filepath.Join(dir, "fail-next"),
	}
	if !holdFirst {
		if err := os.WriteFile(f.release, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.imageID, []byte("sha256:default\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + f.log + "'\n" +
		"if [ \"$1\" = image ] && [ \"$2\" = inspect ]; then\n" +
		"  cat '" + f.imageID + "'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = run ]; then\n" +
		"  workdir=\"\"\n" +
		"  prev=\"\"\n" +
		"  skip=0; found_img=0; c0=\"\"; c1=\"\"; c2=\"\"\n" +
		"  for arg in \"$@\"; do\n" +
		"    if [ \"$prev\" = \"-w\" ]; then\n" +
		"      workdir=\"$arg\"\n" +
		"    fi\n" +
		"    prev=\"$arg\"\n" +
		"    if [ \"$skip\" = 1 ]; then skip=0; continue; fi\n" +
		"    case \"$arg\" in\n" +
		"      run|--rm|-i) continue ;;\n" +
		"      -e|-v|-w|--name|--cap-drop|--security-opt|--pids-limit|--user|--network) skip=1; continue ;;\n" +
		"    esac\n" +
		"    if [ \"$found_img\" = 0 ]; then found_img=1; continue; fi\n" +
		"    if [ -z \"$c0\" ]; then c0=\"$arg\"; elif [ -z \"$c1\" ]; then c1=\"$arg\"; elif [ -z \"$c2\" ]; then c2=\"$arg\"; fi\n" +
		"  done\n" +
		"  if [ \"$c1\" = \"--version\" ]; then\n" +
		"    echo \"v26.0.0\"\n" +
		"    exit 0\n" +
		"  fi\n" +
		"  is_install=0\n" +
		"  if [ \"$c0\" = npm ] && { [ \"$c1\" = ci ] || [ \"$c1\" = install ] || [ \"$c1\" = i ]; }; then is_install=1; fi\n" +
		"  if { [ \"$c0\" = pnpm ] || [ \"$c0\" = yarn ] || [ \"$c0\" = bun ]; } && { [ \"$c1\" = install ] || [ \"$c1\" = i ]; }; then is_install=1; fi\n" +
		"  if [ \"$c0\" = npx ] && [ \"$c1\" = pnpm ] && { [ \"$c2\" = install ] || [ \"$c2\" = i ]; }; then is_install=1; fi\n" +
		"  if [ \"$is_install\" = 1 ]; then\n" +
		"    echo \"$c0 $c1 $c2\" >> '" + f.installLog + "'\n" +
		"    if [ -e '" + f.failNext + "' ]; then\n" +
		"      rm -f '" + f.failNext + "'\n" +
		"      echo 'simulated install error' >&2\n" +
		"      exit 1\n" +
		"    fi\n" +
		"    if [ -n \"$workdir\" ]; then\n" +
		"      mkdir -p \"$workdir/node_modules/.bin\" \"$workdir/node_modules/vitest\"\n" +
		"      printf 'export default 1;\\n' > \"$workdir/node_modules/vitest/vitest.mjs\"\n" +
		"      ln -sf ../vitest/vitest.mjs \"$workdir/node_modules/.bin/vitest\"\n" +
		"    fi\n" +
		"    if mkdir '" + filepath.Join(dir, "held") + "' 2>/dev/null; then\n" +
		"      while [ ! -e '" + f.release + "' ]; do sleep 0.02; done\n" +
		"    fi\n" +
		"  elif [ \"$c0\" = npm ] && [ \"$c1\" = run ]; then\n" +
		"    if [ ! -f \"$workdir/node_modules/vitest/vitest.mjs\" ]; then\n" +
		"      echo 'missing node_modules/vitest' >&2\n" +
		"      exit 1\n" +
		"    fi\n" +
		"    if [ \"$c2\" = \"deploy:dry-run\" ]; then\n" +
		"      mkdir -p \"$workdir/dist\"\n" +
		"      echo 'Total Upload: 12.0 KiB'\n" +
		"    fi\n" +
		"  fi\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_SANDBOX_ADAPTER", "docker")
	t.Cleanup(func() { _ = os.WriteFile(f.release, nil, 0o600) })
	return f
}

func (f *cacheFakeDocker) runs(t *testing.T) []string {
	t.Helper()
	data, _ := os.ReadFile(f.log)
	var out []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "run ") {
			out = append(out, line)
		}
	}
	return out
}

func (f *cacheFakeDocker) installRuns(t *testing.T) []string {
	t.Helper()
	data, _ := os.ReadFile(f.installLog)
	var out []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func (f *cacheFakeDocker) waitForRuns(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if runs := f.runs(t); len(runs) >= n {
			return runs
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("docker run was not called %d times", n)
	return nil
}

func writeNodeFiles(t *testing.T, dir, pkg, lock string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallCachesPreparedDependenciesAcrossWorktrees(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock)
	writeNodeFiles(t, wt2, pkg, lock)

	res1, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res1.Verdict != record.Pass {
		t.Fatalf("wt1 install: %+v %v", res1, err)
	}
	if runs := len(fake.runs(t)); runs != 1 {
		t.Fatalf("after wt1 install: docker runs = %d, want 1", runs)
	}
	if _, err := os.Stat(filepath.Join(wt1, "node_modules", "vitest", "vitest.mjs")); err != nil {
		t.Fatalf("wt1 missing vitest.mjs: %v", err)
	}

	res2, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res2.Verdict != record.Pass {
		t.Fatalf("wt2 install: %+v %v", res2, err)
	}
	if runs := len(fake.runs(t)); runs != 1 {
		t.Fatalf("after wt2 cached install: docker runs = %d, want 1", runs)
	}
	if res2.Command.Sandbox != "docker" {
		t.Fatalf("wt2 cached sandbox = %q, want docker", res2.Command.Sandbox)
	}
	vitestWT2 := filepath.Join(wt2, "node_modules", "vitest", "vitest.mjs")
	if _, err := os.Stat(vitestWT2); err != nil {
		t.Fatalf("wt2 missing vitest.mjs: %v", err)
	}
	binLink := filepath.Join(wt2, "node_modules", ".bin", "vitest")
	info, err := os.Lstat(binLink)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("wt2 .bin/vitest is not a preserved symlink: %v %v", info, err)
	}
	target, err := os.Readlink(binLink)
	if err != nil || target != "../vitest/vitest.mjs" {
		t.Fatalf("wt2 .bin/vitest target = %q (%v), want ../vitest/vitest.mjs", target, err)
	}

	if err := os.WriteFile(vitestWT2, []byte("mutated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt1Data, err := os.ReadFile(filepath.Join(wt1, "node_modules", "vitest", "vitest.mjs"))
	if err != nil || string(wt1Data) != "export default 1;\n" {
		t.Fatalf("mutating wt2 node_modules leaked to wt1: %q %v", wt1Data, err)
	}
	cachedFiles, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "node_modules", "vitest", "vitest.mjs"))
	if err != nil || len(cachedFiles) != 1 {
		t.Fatalf("expected 1 cached vitest.mjs, got %v (%v)", cachedFiles, err)
	}
	cachedData, err := os.ReadFile(cachedFiles[0])
	if err != nil || string(cachedData) != "export default 1;\n" {
		t.Fatalf("mutating wt2 node_modules leaked to deps-cache: %q %v", cachedData, err)
	}
}

func TestInstallCacheMissesOnLockfileOrImageChange(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock1 := `{"name":"app","lockfileVersion":3,"packages":{"":{"version":"1.0.0"}}}`
	lock2 := `{"name":"app","lockfileVersion":3,"packages":{"":{"version":"1.0.1"}}}`

	wt1 := t.TempDir()
	wt3 := t.TempDir()
	wt4 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock1)
	writeNodeFiles(t, wt3, pkg, lock2)
	writeNodeFiles(t, wt4, pkg, lock1)

	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l3", Dir: wt3, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l4", Dir: wt4, Command: []string{"npm", "ci"}, Image: "node:other"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.runs(t)); runs != 3 {
		t.Fatalf("docker runs = %d, want 3 (initial, lockfile change, image change)", runs)
	}
}

func TestInstallUsesToolSpecificLockfileConfigsAndImageID(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	wt3 := t.TempDir()
	wt4 := t.TempDir()
	for _, wt := range []string{wt1, wt2} {
		writeNodeFiles(t, wt, pkg, `{"lock":"ignored"}`)
		if err := os.WriteFile(filepath.Join(wt, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wt2, "package-lock.json"), []byte(`{"lock":"changed-unrelated"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npx", "pnpm", "install", "--frozen-lockfile"}, Image: "t12-web-blog:2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npx", "pnpm", "install", "--frozen-lockfile"}, Image: "t12-web-blog:2"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 1 {
		t.Fatalf("changing package-lock.json invalidated npx pnpm cache: runs = %d, want 1", runs)
	}

	writeNodeFiles(t, wt3, pkg, `{"lock":"same"}`)
	if err := os.WriteFile(filepath.Join(wt3, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n# changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l3", Dir: wt3, Command: []string{"npx", "pnpm", "install", "--frozen-lockfile"}, Image: "t12-web-blog:2"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("changing pnpm-lock.yaml did not miss cache: runs = %d, want 2", runs)
	}

	writeNodeFiles(t, wt4, pkg, `{"lock":"ignored"}`)
	if err := os.WriteFile(filepath.Join(wt4, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt4, ".npmrc"), []byte("shamefully-hoist=true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l4", Dir: wt4, Command: []string{"npx", "pnpm", "install", "--frozen-lockfile"}, Image: "t12-web-blog:2"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 3 {
		t.Fatalf("adding .npmrc did not miss cache: runs = %d, want 3", runs)
	}

	if err := os.WriteFile(fake.imageID, []byte("sha256:rebuilt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt5 := t.TempDir()
	writeNodeFiles(t, wt5, pkg, `{"lock":"ignored"}`)
	if err := os.WriteFile(filepath.Join(wt5, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l5", Dir: wt5, Command: []string{"npx", "pnpm", "install", "--frozen-lockfile"}, Image: "t12-web-blog:2"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 4 {
		t.Fatalf("rebuilt image ID under same tag did not miss cache: runs = %d, want 4", runs)
	}
}

func TestInstallSkipsCacheWhenDockerImageIDIsEmpty(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	if err := os.WriteFile(fake.imageID, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock)
	writeNodeFiles(t, wt2, pkg, lock)

	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("install runs = %d, want 2 when docker image ID is empty", runs)
	}
	if entries, _ := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*")); len(entries) != 0 {
		t.Fatalf("expected no cache entries when image ID is empty, got %v", entries)
	}
}

func TestInstallSkipsCacheWhenPackageHasRootInstallHook(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true,"scripts":{"postinstall":"node gen.js"}}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock)
	writeNodeFiles(t, wt2, pkg, lock)

	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.runs(t)); runs != 2 {
		t.Fatalf("docker runs = %d, want 2 when package.json defines postinstall", runs)
	}
}

func TestInstallSkipsCacheForWorkspacesBindingGypAndDisallowedFlags(t *testing.T) {
	cases := []struct {
		name  string
		pkg   string
		extra string
		cmd   []string
	}{
		{name: "workspaces", pkg: `{"name":"app","private":true,"workspaces":["packages/*"]}`, cmd: []string{"npm", "ci"}},
		{name: "pnpm-workspace", pkg: `{"name":"app","private":true}`, extra: "pnpm-workspace.yaml", cmd: []string{"npm", "ci"}},
		{name: "binding-gyp", pkg: `{"name":"app","private":true}`, extra: "binding.gyp", cmd: []string{"npm", "ci"}},
		{name: "dry-run", pkg: `{"name":"app","private":true}`, cmd: []string{"npm", "ci", "--dry-run"}},
		{name: "prefix-flag", pkg: `{"name":"app","private":true}`, cmd: []string{"npm", "ci", "--prefix=sub"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := installCacheFakeDocker(t, false)
			home, req := newHome(t)
			lock := `{"name":"app","lockfileVersion":3}`
			for _, lane := range []string{"l1", "l2"} {
				wt := t.TempDir()
				writeNodeFiles(t, wt, tc.pkg, lock)
				if tc.extra != "" {
					if err := os.WriteFile(filepath.Join(wt, tc.extra), []byte("packages:\n  - packages/*\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: lane, Dir: wt, Command: tc.cmd, Image: "node:26-bookworm"}); err != nil {
					t.Fatal(err)
				}
			}
			if runs := len(fake.installRuns(t)); runs != 2 {
				t.Fatalf("%s: install runs = %d, want 2 (cache skipped)", tc.name, runs)
			}
		})
	}
}

func TestInstallPreventsPoisoningAcrossReusedWorktrees(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock)
	writeNodeFiles(t, wt2, pkg, lock)

	poisonDir := filepath.Join(wt1, "node_modules")
	if err := os.MkdirAll(poisonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(poisonDir, "poison.txt"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res1, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "install"}, Image: "node:26-bookworm"})
	if err != nil || res1.Verdict != record.Pass {
		t.Fatalf("wt1 install: %+v %v", res1, err)
	}
	if _, err := os.Stat(filepath.Join(wt1, "node_modules", "poison.txt")); !os.IsNotExist(err) {
		t.Fatalf("poison.txt survived in wt1 after clean miss install: %v", err)
	}

	res2, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "install"}, Image: "node:26-bookworm"})
	if err != nil || res2.Verdict != record.Pass {
		t.Fatalf("wt2 install: %+v %v", res2, err)
	}
	if runs := len(fake.installRuns(t)); runs != 1 {
		t.Fatalf("install runs = %d, want 1", runs)
	}
	if _, err := os.Stat(filepath.Join(wt2, "node_modules", "poison.txt")); !os.IsNotExist(err) {
		t.Fatalf("poison.txt leaked to wt2 via deps-cache: %v", err)
	}
}

func TestFailedInstallDoesNotPopulateCache(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	wt3 := t.TempDir()
	for _, wt := range []string{wt1, wt2, wt3} {
		writeNodeFiles(t, wt, pkg, lock)
	}
	if err := os.WriteFile(fake.failNext, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	res1, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res1.Verdict == record.Pass {
		t.Fatalf("expected failed/blocked install, got %+v %v", res1, err)
	}
	if entries, _ := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*")); len(entries) != 0 {
		t.Fatalf("failed install populated deps-cache: %v", entries)
	}

	res2, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res2.Verdict != record.Pass {
		t.Fatalf("wt2 install: %+v %v", res2, err)
	}
	res3, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l3", Dir: wt3, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res3.Verdict != record.Pass {
		t.Fatalf("wt3 install: %+v %v", res3, err)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("install runs = %d, want 2 (1 failed + 1 passing cached)", runs)
	}
}

func TestCorruptCacheEntryFallsBackToFreshInstall(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not fail copies as root")
	}
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	wt3 := t.TempDir()
	wt4 := t.TempDir()
	for _, wt := range []string{wt1, wt2, wt3, wt4} {
		writeNodeFiles(t, wt, pkg, lock)
	}

	if res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil || res.Verdict != record.Pass {
		t.Fatalf("wt1: %+v %v", res, err)
	}
	cachedNMs, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "node_modules"))
	if err != nil || len(cachedNMs) != 1 {
		t.Fatalf("expected 1 cached node_modules, got %v %v", cachedNMs, err)
	}
	badFile := filepath.Join(cachedNMs[0], "vitest", "vitest.mjs")
	if err := os.Chmod(badFile, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(badFile, 0o644) })

	res2, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res2.Verdict != record.Pass {
		t.Fatalf("wt2 fallback after corrupt cache failed: %+v %v", res2, err)
	}
	if _, err := os.Stat(filepath.Join(wt2, "node_modules", "vitest", "vitest.mjs")); err != nil {
		t.Fatalf("wt2 missing vitest.mjs after fallback: %v", err)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("after corrupt fallback install runs = %d, want 2", runs)
	}

	if err := os.RemoveAll(cachedNMs[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(wt1, "node_modules"), cachedNMs[0]); err != nil {
		t.Fatal(err)
	}
	res3, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l3", Dir: wt3, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res3.Verdict != record.Pass {
		t.Fatalf("wt3 fallback after symlinked cache failed: %+v %v", res3, err)
	}
	if info, err := os.Lstat(cachedNMs[0]); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("repaired cache node_modules should be a real dir, got %v %v", info, err)
	}
	res4, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l4", Dir: wt4, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res4.Verdict != record.Pass {
		t.Fatalf("wt4 cached hit after repair failed: %+v %v", res4, err)
	}
	if runs := len(fake.installRuns(t)); runs != 3 {
		t.Fatalf("install runs = %d, want 3", runs)
	}
}

func TestConcurrentCorruptCacheRecoveryInstallsOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not fail copies as root")
	}
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt0 := t.TempDir()
	wtA := t.TempDir()
	wtB := t.TempDir()
	wtC := t.TempDir()
	for _, wt := range []string{wt0, wtA, wtB, wtC} {
		writeNodeFiles(t, wt, pkg, lock)
	}

	if res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "seed", Dir: wt0, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil || res.Verdict != record.Pass {
		t.Fatalf("seed install: %+v %v", res, err)
	}
	cachedFiles, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "node_modules", "vitest", "vitest.mjs"))
	if err != nil || len(cachedFiles) != 1 {
		t.Fatalf("expected 1 cached vitest.mjs, got %v %v", cachedFiles, err)
	}
	if err := os.Chmod(cachedFiles[0], 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cachedFiles[0], 0o644) })

	start := make(chan struct{})
	var wg sync.WaitGroup
	var resA, resB devops.InstallResult
	var errA, errB error
	wg.Go(func() {
		<-start
		resA, errA = devops.Install(home, devops.InstallSpec{Request: req, Lane: "a", Dir: wtA, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	})
	wg.Go(func() {
		<-start
		resB, errB = devops.Install(home, devops.InstallSpec{Request: req, Lane: "b", Dir: wtB, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	})
	close(start)
	wg.Wait()

	if errA != nil || resA.Verdict != record.Pass {
		t.Fatalf("lane a corrupt recovery: %+v %v", resA, errA)
	}
	if errB != nil || resB.Verdict != record.Pass {
		t.Fatalf("lane b corrupt recovery: %+v %v", resB, errB)
	}
	if resC, errC := devops.Install(home, devops.InstallSpec{Request: req, Lane: "c", Dir: wtC, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); errC != nil || resC.Verdict != record.Pass {
		t.Fatalf("lane c post-recovery hit: %+v %v", resC, errC)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("concurrent corrupt recovery install runs = %d, want 2 (seed + single repair)", runs)
	}
}

func TestCacheWriteFailureDoesNotAbortSucceededInstall(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0500 does not block directory writes as root")
	}
	installCacheFakeDocker(t, false)
	home, req := newHome(t)
	cacheRoot := filepath.Join(home.Dir, "deps-cache")
	if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cacheRoot, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cacheRoot, 0o700) })

	wt := t.TempDir()
	writeNodeFiles(t, wt, `{"name":"app","private":true}`, `{"name":"app","lockfileVersion":3}`)
	res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("install failed when deps-cache was read-only: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(wt, "node_modules", "vitest", "vitest.mjs")); err != nil {
		t.Fatalf("missing vitest.mjs: %v", err)
	}
	rep := lastReport(t, home, req, "install-deps")
	if rep.Verdict != record.Pass {
		t.Fatalf("report verdict = %s, want pass", rep.Verdict)
	}
	verifyRecord(t, home, req)
}

func TestWarmCacheHitsDoNotWaitOnCacheLock(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	writeNodeFiles(t, wt1, pkg, lock)
	writeNodeFiles(t, wt2, pkg, lock)

	if res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err != nil || res.Verdict != record.Pass {
		t.Fatalf("wt1: %+v %v", res, err)
	}
	keys, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "meta.json"))
	if err != nil || len(keys) != 1 {
		t.Fatalf("expected 1 cached deps key, got %v %v", keys, err)
	}
	lockName := "deps-cache-" + filepath.Base(filepath.Dir(keys[0]))
	if home.IsLocked(lockName) {
		t.Fatalf("the lease %s is still held after the install", lockName)
	}

	warmDone := make(chan error, 1)
	if err := home.LockWait(lockName, func() error {
		if !home.IsLocked(lockName) {
			t.Errorf("the lease %s is not held inside LockWait", lockName)
		}
		go func() {
			res, ierr := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
			if ierr == nil && res.Verdict != record.Pass {
				ierr = os.ErrInvalid
			}
			warmDone <- ierr
		}()
		select {
		case werr := <-warmDone:
			if werr != nil {
				t.Fatalf("warm cache install failed: %v", werr)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("warm cache hit blocked while deps-cache lock was held")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if runs := len(fake.installRuns(t)); runs != 1 {
		t.Fatalf("install runs = %d, want 1", runs)
	}
}

func TestProjectGateAndDeployDryRunReuseCachedDependencies(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	dir, boot := bakery(t, home, req)

	seed := t.TempDir()
	pkgData, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	lockData, err := os.ReadFile(filepath.Join(dir, "package-lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeNodeFiles(t, seed, string(pkgData), string(lockData))

	inst, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "seed", Dir: seed, Command: boot.Project.Commands.Install, Image: boot.Project.CageImage})
	if err != nil || inst.Verdict != record.Pass {
		t.Fatalf("seed install: %+v %v", inst, err)
	}
	if runs := len(fake.installRuns(t)); runs != 1 {
		t.Fatalf("seed install runs = %d, want 1", runs)
	}

	gate, err := devops.ProjectGate(home, devops.GateSpec{Request: req, RepoDir: dir, Image: boot.Project.CageImage})
	if err != nil || gate.Verdict != record.Pass {
		t.Fatalf("project gate: %+v %v", gate, err)
	}
	gateRep := lastReport(t, home, req, "project-gate")
	if !strings.Contains(strings.Join(gateRep.Did, "\n"), "from cache") {
		t.Fatalf("project-gate did not report cache reuse: %v", gateRep.Did)
	}

	deploy, err := devops.DeployDryRun(home, devops.DeploySpec{Request: req, RepoDir: dir, Commit: "staging", Image: boot.Project.CageImage})
	if err != nil || deploy.Verdict != record.Pass {
		t.Fatalf("deploy dry-run: %+v %v", deploy, err)
	}
	deployRep := lastReport(t, home, req, "deploy-dry-run")
	if !strings.Contains(strings.Join(deployRep.Did, "\n"), "from cache") {
		t.Fatalf("deploy-dry-run did not report cache reuse: %v", deployRep.Did)
	}
	if runs := len(fake.installRuns(t)); runs != 1 {
		t.Fatalf("install runs = %d, want 1 (seed only; ProjectGate and DeployDryRun reused cache)", runs)
	}
}

func TestParallelInstallsWithSameLockfileInstallOnce(t *testing.T) {
	fake := installCacheFakeDocker(t, true)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wtA := t.TempDir()
	wtB := t.TempDir()
	writeNodeFiles(t, wtA, pkg, lock)
	writeNodeFiles(t, wtB, pkg, lock)

	var wg sync.WaitGroup
	var resA, resB devops.InstallResult
	var errA, errB error
	wg.Go(func() {
		resA, errA = devops.Install(home, devops.InstallSpec{Request: req, Lane: "a", Dir: wtA, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	})
	fake.waitForRuns(t, 1)
	bDone := make(chan struct{})
	wg.Go(func() {
		defer close(bDone)
		resB, errB = devops.Install(home, devops.InstallSpec{Request: req, Lane: "b", Dir: wtB, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		events, eerr := home.Events(req)
		if eerr == nil && slices.ContainsFunc(events, func(e record.Event) bool {
			return e.Type == record.EvStepStarted && e.Lane == "b"
		}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lane b did not start before deadline")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-bDone:
		t.Fatal("lane b finished before lane a released its install lock")
	default:
	}
	if err := os.WriteFile(fake.release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	if errA != nil || resA.Verdict != record.Pass {
		t.Fatalf("lane a install: %+v %v", resA, errA)
	}
	if errB != nil || resB.Verdict != record.Pass {
		t.Fatalf("lane b install: %+v %v", resB, errB)
	}
	if runs := len(fake.runs(t)); runs != 1 {
		t.Fatalf("parallel identical installs ran docker %d times, want 1", runs)
	}
	for _, wt := range []string{wtA, wtB} {
		if _, err := os.Stat(filepath.Join(wt, "node_modules", "vitest", "vitest.mjs")); err != nil {
			t.Fatalf("%s missing vitest.mjs after parallel install: %v", wt, err)
		}
	}
}

func TestInstallEvictsLeastRecentlyUsedDepsCacheEntriesAndRefreshesOnHit(t *testing.T) {
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	cacheRoot := filepath.Join(home.Dir, "deps-cache")

	const maxEntries = devops.DefaultDepsCacheMaxEntries
	lockOf := func(i int) string {
		return `{"name":"app","lockfileVersion":3,"packages":{"":{"version":"1.0.` + string(rune('0'+i)) + `"}}}`
	}
	known := map[string]bool{}
	keys := make([]string, maxEntries)
	baseTime := time.Now().Add(-12 * time.Hour)
	for i := range maxEntries {
		wt := t.TempDir()
		writeNodeFiles(t, wt, pkg, lockOf(i))
		res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "seed", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
		if err != nil || res.Verdict != record.Pass {
			t.Fatalf("seed %d: %+v %v", i, res, err)
		}
		entries, err := os.ReadDir(cacheRoot)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !known[e.Name()] {
				known[e.Name()] = true
				keys[i] = e.Name()
			}
		}
		if keys[i] == "" {
			t.Fatalf("seed %d did not create a new deps-cache entry", i)
		}
		ts := baseTime.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(cacheRoot, keys[i], "meta.json"), ts, ts); err != nil {
			t.Fatal(err)
		}
	}

	hitWT := t.TempDir()
	writeNodeFiles(t, hitWT, pkg, lockOf(0))
	hitRes, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "hit", Dir: hitWT, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || hitRes.Verdict != record.Pass {
		t.Fatalf("warm hit on key 0: %+v %v", hitRes, err)
	}
	if runs := len(fake.installRuns(t)); runs != maxEntries {
		t.Fatalf("warm hit ran docker install: runs = %d, want %d", runs, maxEntries)
	}

	extraWT := t.TempDir()
	writeNodeFiles(t, extraWT, pkg, `{"name":"app","lockfileVersion":3,"packages":{"":{"version":"2.0.0"}}}`)
	extraRes, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "extra", Dir: extraWT, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	if err != nil || extraRes.Verdict != record.Pass {
		t.Fatalf("extra install: %+v %v", extraRes, err)
	}

	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != maxEntries {
		t.Fatalf("deps-cache entries = %d, want %d after LRU eviction", len(entries), maxEntries)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, keys[0], "meta.json")); err != nil {
		t.Fatalf("recently hit key %s was evicted: %v", keys[0], err)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, keys[1])); !os.IsNotExist(err) {
		t.Fatalf("least-recently-used key %s survived eviction: %v", keys[1], err)
	}
}

func TestInstallPrunesExpiredDepsCacheEntriesStaleTempsAndSkipsLockedKey(t *testing.T) {
	installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	cacheRoot := filepath.Join(home.Dir, "deps-cache")

	seedKey := func(ver string) string {
		before := map[string]bool{}
		if list, err := os.ReadDir(cacheRoot); err == nil {
			for _, e := range list {
				before[e.Name()] = true
			}
		}
		wt := t.TempDir()
		writeNodeFiles(t, wt, pkg, `{"name":"app","lockfileVersion":3,"packages":{"":{"version":"`+ver+`"}}}`)
		res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "s", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
		if err != nil || res.Verdict != record.Pass {
			t.Fatalf("seed %s: %+v %v", ver, res, err)
		}
		list, err := os.ReadDir(cacheRoot)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range list {
			if !before[e.Name()] {
				return e.Name()
			}
		}
		t.Fatalf("no new cache key for %s", ver)
		return ""
	}

	expiredKey := seedKey("1.0.0")
	lockedExpiredKey := seedKey("1.0.1")
	freshKey := seedKey("1.0.2")

	oldTime := time.Now().Add(-devops.DefaultDepsCacheMaxAge - time.Hour)
	for _, k := range []string{expiredKey, lockedExpiredKey} {
		if err := os.Chtimes(filepath.Join(cacheRoot, k, "meta.json"), oldTime, oldTime); err != nil {
			t.Fatal(err)
		}
	}

	staleTmp := filepath.Join(cacheRoot, "orphan.tmp-1111")
	staleDead := filepath.Join(cacheRoot, "orphan.dead-2222")
	liveTmp := filepath.Join(cacheRoot, "active.tmp-3333")
	for _, d := range []string{staleTmp, staleDead, liveTmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	twoHoursAgo := time.Now().Add(-2 * time.Hour)
	for _, d := range []string{staleTmp, staleDead} {
		if err := os.Chtimes(d, twoHoursAgo, twoHoursAgo); err != nil {
			t.Fatal(err)
		}
	}

	if err := home.LockWait("deps-cache-"+lockedExpiredKey, func() error {
		seedKey("1.0.3")
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(cacheRoot, expiredKey)); !os.IsNotExist(err) {
		t.Fatalf("expired unlocked key %s was not pruned: %v", expiredKey, err)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, lockedExpiredKey, "meta.json")); err != nil {
		t.Fatalf("locked key %s was evicted while its lock was held: %v", lockedExpiredKey, err)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, freshKey, "meta.json")); err != nil {
		t.Fatalf("fresh key %s was pruned: %v", freshKey, err)
	}
	for _, d := range []string{staleTmp, staleDead} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("stale transient dir %s was not swept: %v", d, err)
		}
	}
	if _, err := os.Stat(liveTmp); err != nil {
		t.Fatalf("fresh in-flight staging dir %s was swept: %v", liveTmp, err)
	}
}

func requireInstallPass(t *testing.T, res devops.InstallResult, err error, context string) {
	t.Helper()
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%s: %+v %v", context, res, err)
	}
}

func requireReportPass(t *testing.T, home record.Home, req, step string) record.RoleReport {
	t.Helper()
	rep := lastReport(t, home, req, step)
	if rep.Verdict != record.Pass {
		t.Fatalf("report verdict = %s, want pass", rep.Verdict)
	}
	return rep
}

func TestCacheWriteFailureSurfacesWarningInReport(t *testing.T) {
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	t.Run("read-only-cache-root", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("chmod 0500 does not block directory writes as root")
		}
		installCacheFakeDocker(t, false)
		home, req := newHome(t)
		cacheRoot := filepath.Join(home.Dir, "deps-cache")
		if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cacheRoot, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cacheRoot, 0o700) })

		wt := t.TempDir()
		writeNodeFiles(t, wt, pkg, lock)
		res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
		requireInstallPass(t, res, err, "install failed when deps-cache was read-only")
		rep := requireReportPass(t, home, req, "install-deps")
		notDone := strings.Join(rep.NotDone, "\n")
		if !strings.Contains(notDone, "Deps cache save failed:") {
			t.Fatalf("expected deps cache save warning in report NotDone, got %v", rep.NotDone)
		}
		verifyRecord(t, home, req)
	})

	t.Run("non-dir-cache-root", func(t *testing.T) {
		installCacheFakeDocker(t, false)
		home, req := newHome(t)
		cacheRoot := filepath.Join(home.Dir, "deps-cache")
		if err := os.WriteFile(cacheRoot, []byte("not-a-dir\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		wt := t.TempDir()
		writeNodeFiles(t, wt, pkg, lock)
		res, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
		requireInstallPass(t, res, err, "install failed when deps-cache was a file")
		rep := requireReportPass(t, home, req, "install-deps")
		notDone := strings.Join(rep.NotDone, "\n")
		if !strings.Contains(notDone, "Deps cache save failed:") || !strings.Contains(notDone, "not a real directory") {
			t.Fatalf("expected non-dir deps cache warning in report NotDone, got %v", rep.NotDone)
		}
		verifyRecord(t, home, req)
	})
}

func TestCorruptCacheFallbackSurfacesWarningInReport(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not fail copies as root")
	}
	fake := installCacheFakeDocker(t, false)
	home, req := newHome(t)
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	wt1 := t.TempDir()
	wt2 := t.TempDir()
	wt3 := t.TempDir()
	for _, wt := range []string{wt1, wt2, wt3} {
		writeNodeFiles(t, wt, pkg, lock)
	}

	res1, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	requireInstallPass(t, res1, err, "wt1 install")
	if rep1 := lastReport(t, home, req, "install-deps"); len(rep1.NotDone) != 0 {
		t.Fatalf("clean seed install should have empty NotDone, got %v", rep1.NotDone)
	}

	cachedFiles, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "node_modules", "vitest", "vitest.mjs"))
	if err != nil || len(cachedFiles) != 1 {
		t.Fatalf("expected 1 cached vitest.mjs, got %v %v", cachedFiles, err)
	}
	if err := os.Chmod(cachedFiles[0], 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cachedFiles[0], 0o644) })

	res2, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	requireInstallPass(t, res2, err, "wt2 fallback install")
	rep2 := requireReportPass(t, home, req, "install-deps")
	notDone := strings.Join(rep2.NotDone, "\n")
	if !strings.Contains(notDone, "Deps cache restore") {
		t.Fatalf("expected deps cache restore warning in report NotDone, got %v", rep2.NotDone)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("install runs = %d, want 2", runs)
	}

	res3, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l3", Dir: wt3, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
	requireInstallPass(t, res3, err, "wt3 repaired cache hit")
	if rep3 := lastReport(t, home, req, "install-deps"); len(rep3.NotDone) != 0 {
		t.Fatalf("repaired cache hit should have empty NotDone, got %v", rep3.NotDone)
	}
	if runs := len(fake.installRuns(t)); runs != 2 {
		t.Fatalf("install runs after repaired hit = %d, want 2", runs)
	}
	verifyRecord(t, home, req)
}

func TestUnremovableNodeModulesAbortsInstallWithoutPoisoningCache(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0500 does not block removal as root")
	}
	pkg := `{"name":"app","private":true}`
	lock := `{"name":"app","lockfileVersion":3}`

	lockNodeModules := func(t *testing.T, homeDir, wt string) {
		t.Helper()
		locked := filepath.Join(wt, "node_modules", "locked")
		if err := os.MkdirAll(locked, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "stale.txt"), []byte("stale\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(locked, 0o700)
			if poisoned, err := filepath.Glob(filepath.Join(homeDir, "deps-cache", "*", "node_modules", "locked")); err == nil {
				for _, p := range poisoned {
					_ = os.Chmod(p, 0o700)
				}
			}
		})
	}

	t.Run("cold-cache", func(t *testing.T) {
		fake := installCacheFakeDocker(t, false)
		home, req := newHome(t)
		wt := t.TempDir()
		writeNodeFiles(t, wt, pkg, lock)
		lockNodeModules(t, home.Dir, wt)

		if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err == nil {
			t.Fatal("expected error when pre-existing node_modules cannot be removed")
		}
		if runs := len(fake.installRuns(t)); runs != 0 {
			t.Fatalf("install ran %d times despite failed node_modules cleanup, want 0", runs)
		}
		if entries, _ := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*")); len(entries) != 0 {
			t.Fatalf("failed pre-install cleanup populated deps-cache: %v", entries)
		}
	})

	t.Run("warm-cache", func(t *testing.T) {
		fake := installCacheFakeDocker(t, false)
		home, req := newHome(t)
		wt1 := t.TempDir()
		wt2 := t.TempDir()
		writeNodeFiles(t, wt1, pkg, lock)
		writeNodeFiles(t, wt2, pkg, lock)

		res1, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l1", Dir: wt1, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"})
		requireInstallPass(t, res1, err, "seed install")
		lockNodeModules(t, home.Dir, wt2)

		if _, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: "l2", Dir: wt2, Command: []string{"npm", "ci"}, Image: "node:26-bookworm"}); err == nil {
			t.Fatal("expected error when warm cache restore cannot clean unremovable node_modules")
		}
		if runs := len(fake.installRuns(t)); runs != 1 {
			t.Fatalf("install runs = %d, want 1 (seed only)", runs)
		}
		cachedFiles, err := filepath.Glob(filepath.Join(home.Dir, "deps-cache", "*", "node_modules", "vitest", "vitest.mjs"))
		if err != nil || len(cachedFiles) != 1 {
			t.Fatalf("warm cache entry should stay intact after local cleanup failure, got %v %v", cachedFiles, err)
		}
	})
}
