package devops

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	DefaultDepsCacheMaxEntries = 8
	DefaultDepsCacheMaxAge     = 14 * 24 * time.Hour
	staleDepsCacheTempAge      = time.Hour
)

type nodeTool struct {
	subcommands []string
	lockfiles   []string
	configs     []string
}

var nodeTools = map[string]nodeTool{
	"npm":  {subcommands: []string{"ci", "install", "i"}, lockfiles: []string{"npm-shrinkwrap.json", "package-lock.json"}, configs: []string{".npmrc"}},
	"pnpm": {subcommands: []string{"install", "i"}, lockfiles: []string{"pnpm-lock.yaml"}, configs: []string{".npmrc"}},
	"yarn": {subcommands: []string{"install", "i"}, lockfiles: []string{"yarn.lock"}, configs: []string{".npmrc", ".yarnrc", ".yarnrc.yml"}},
	"bun":  {subcommands: []string{"install", "i"}, lockfiles: []string{"bun.lock", "bun.lockb"}, configs: []string{"bunfig.toml"}},
}

type depsCacheMeta struct {
	Sandbox string `json:"sandbox"`
	Gen     string `json:"gen"`
}

func isDisallowedInstallFlag(arg string) bool {
	switch arg {
	case "-g", "--global", "--dry-run", "--package-lock-only", "--lockfile-only", "-C", "--prefix", "--dir", "--cwd", "--modules-folder":
		return true
	}
	for _, prefix := range []string{"--prefix=", "--dir=", "--cwd=", "--modules-folder=", "-C="} {
		if strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func parseNodeInstallCmd(argv []string) (string, nodeTool, bool) {
	if len(argv) >= 3 && filepath.Base(argv[0]) == "npx" && filepath.Base(argv[1]) == "pnpm" {
		argv = argv[1:]
	}
	if len(argv) < 2 {
		return "", nodeTool{}, false
	}
	name := filepath.Base(argv[0])
	tool, ok := nodeTools[name]
	if !ok || !slices.Contains(tool.subcommands, argv[1]) {
		return "", nodeTool{}, false
	}
	for _, arg := range argv[2:] {
		if !strings.HasPrefix(arg, "-") || isDisallowedInstallFlag(arg) {
			return "", nodeTool{}, false
		}
	}
	return name, tool, true
}

func hasWorkspaces(raw json.RawMessage) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return true
	}
	switch val := v.(type) {
	case nil:
		return false
	case []any:
		return len(val) > 0
	case map[string]any:
		if len(val) == 0 {
			return false
		}
		pkgs, ok := val["packages"].([]any)
		return !ok || len(pkgs) > 0
	default:
		return true
	}
}

func skipDepsCache(dir string, pkgJSON []byte) bool {
	var pkg struct {
		Scripts    map[string]string `json:"scripts"`
		Workspaces json.RawMessage   `json:"workspaces"`
	}
	if json.Unmarshal(pkgJSON, &pkg) != nil {
		return true
	}
	for _, hook := range []string{"preinstall", "install", "postinstall", "preprepare", "prepare", "postprepare", "prepublish", "dependencies"} {
		if strings.TrimSpace(pkg.Scripts[hook]) != "" {
			return true
		}
	}
	if hasWorkspaces(pkg.Workspaces) {
		return true
	}
	for _, marker := range []string{"pnpm-workspace.yaml", "binding.gyp"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

func hostCmdOutput(bin, arg string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, arg).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func hostRuntimeVersion(toolName string) string {
	if toolName == "bun" {
		return hostCmdOutput("bun", "--version")
	}
	return hostCmdOutput("node", "-v")
}

func depsCacheKey(dir, adapter, image string, argv []string) string {
	toolName, tool, ok := parseNodeInstallCmd(argv)
	if !ok {
		return ""
	}
	pkg, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || skipDepsCache(dir, pkg) {
		return ""
	}
	var lockName string
	var lockBytes []byte
	for _, name := range tool.lockfiles {
		if data, rerr := os.ReadFile(filepath.Join(dir, name)); rerr == nil {
			lockName = name
			lockBytes = data
			break
		}
	}
	if lockName == "" {
		return ""
	}
	var envKey string
	if adapter == "docker" {
		id := sandbox.DockerImageID(image)
		if id == "" {
			return ""
		}
		envKey = image + "\x00" + id
	} else {
		rtVer := hostRuntimeVersion(toolName)
		if rtVer == "" {
			return ""
		}
		envKey = runtime.GOOS + "/" + runtime.GOARCH + "\x00" + rtVer
		if toolName != "bun" {
			pmVer := hostCmdOutput(filepath.Base(argv[0]), "--version")
			if pmVer == "" {
				return ""
			}
			envKey += "\x00" + pmVer
		}
	}
	h := sha256.New()
	parts := [][]byte{
		[]byte("deps-cache-v1"),
		[]byte(adapter),
		[]byte(envKey),
		[]byte(strings.Join(argv, "\x00")),
		pkg,
		[]byte(lockName),
		lockBytes,
	}
	for _, cfg := range tool.configs {
		parts = append(parts, []byte(cfg))
		if data, rerr := os.ReadFile(filepath.Join(dir, cfg)); rerr == nil {
			parts = append(parts, []byte("present"), data)
		} else {
			parts = append(parts, []byte("absent"))
		}
	}
	for _, part := range parts {
		h.Write(part)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func isRealDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func sweepTempModules(dir string) {
	matches, err := filepath.Glob(filepath.Join(dir, ".t12-nm-*"))
	if err != nil {
		return
	}
	for _, m := range matches {
		_ = os.RemoveAll(m)
	}
}

func copyNodeModules(src, dst string) error {
	if !isRealDir(src) {
		return fmt.Errorf("cached node_modules %s is not a real directory", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), ".t12-nm-"+strings.ToLower(rand.Text()[:10]))
	defer func() { _ = os.RemoveAll(tmp) }()
	cleanSrc := filepath.Clean(src)
	attempts := [][]string{{"-a", "--reflink=auto", cleanSrc, tmp}, {"-a", cleanSrc, tmp}}
	if runtime.GOOS == "darwin" {
		attempts = [][]string{{"-cRp", cleanSrc, tmp}, {"-a", cleanSrc, tmp}}
	}
	var lastOut []byte
	var lastErr error
	for _, args := range attempts {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		out, cerr := exec.CommandContext(ctx, "cp", args...).CombinedOutput()
		cancel()
		if cerr == nil {
			lastErr = nil
			break
		}
		lastOut, lastErr = out, cerr
		_ = os.RemoveAll(tmp)
	}
	if lastErr != nil {
		return fmt.Errorf("copy %s to %s: %w: %s", cleanSrc, tmp, lastErr, strings.TrimSpace(string(lastOut)))
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func loadDepsCache(cacheDir string) (depsCacheMeta, string, bool) {
	var meta depsCacheMeta
	if err := store.LoadJSON(filepath.Join(cacheDir, "meta.json"), &meta); err != nil || strings.TrimSpace(meta.Sandbox) == "" || meta.Gen == "" {
		return depsCacheMeta{}, "", false
	}
	cachedNM := filepath.Join(cacheDir, "node_modules")
	if !isRealDir(cachedNM) {
		return depsCacheMeta{}, "", false
	}
	return meta, cachedNM, true
}

func evictCacheDir(cacheRoot, cacheDir string) {
	if _, err := os.Lstat(cacheDir); os.IsNotExist(err) {
		return
	}
	trash := filepath.Join(cacheRoot, filepath.Base(cacheDir)+".dead-"+strings.ToLower(rand.Text()[:8]))
	if os.Rename(cacheDir, trash) == nil {
		_ = os.RemoveAll(trash)
		return
	}
	_ = os.RemoveAll(cacheDir)
}

func (s *session) restoreDepsCache(dir string, argv []string, key, cacheDir string, meta depsCacheMeta, cachedNM string, verifyStable bool) (ran, bool, string, error) {
	started := time.Now()
	dst := filepath.Join(dir, "node_modules")
	if err := copyNodeModules(cachedNM, dst); err != nil {
		if rmErr := os.RemoveAll(dst); rmErr != nil {
			return ran{}, false, "", fmt.Errorf("remove partial node_modules after deps cache restore failure (%v): %w", err, rmErr)
		}
		return ran{}, false, fmt.Sprintf("Deps cache restore for key %s failed: %v", key, err), nil
	}
	if verifyStable {
		if after, _, ok := loadDepsCache(cacheDir); !ok || after.Gen != meta.Gen {
			if rmErr := os.RemoveAll(dst); rmErr != nil {
				return ran{}, false, "", fmt.Errorf("remove restored node_modules after deps cache changed: %w", rmErr)
			}
			return ran{}, false, fmt.Sprintf("Deps cache entry for key %s changed during restore and was discarded", key), nil
		}
	}
	obs := runner.Observation{
		Argv:      append([]string(nil), argv...),
		ExitCode:  0,
		DurationS: math.Round(time.Since(started).Seconds()*1000) / 1000,
		Sandbox:   meta.Sandbox,
		Stdout:    fmt.Sprintf("cached: yes (reused prepared node_modules for key %s)\n", key),
	}
	r, err := s.record("install", argv, obs, nil)
	if err != nil {
		return ran{}, false, "", err
	}
	now := time.Now()
	_ = os.Chtimes(filepath.Join(cacheDir, "meta.json"), now, now)
	r.Cached = true
	return r, true, "", nil
}

func isTransientDepsCacheEntry(name string) bool {
	return strings.Contains(name, ".tmp-") || strings.Contains(name, ".dead-")
}

func depsCacheEntryModTime(path string, fallback time.Time) time.Time {
	if info, err := os.Lstat(filepath.Join(path, "meta.json")); err == nil && info.Mode().IsRegular() {
		return info.ModTime()
	}
	return fallback
}

func pruneDepsCache(home record.Home, cacheRoot, keepName string, maxEntries int, maxAge time.Duration, now time.Time) {
	if !isRealDir(cacheRoot) {
		return
	}
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		return
	}
	type cacheItem struct {
		name     string
		path     string
		lastUsed time.Time
	}
	var evictable []cacheItem
	protected := 0
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(cacheRoot, name)
		info, lerr := os.Lstat(path)
		if lerr != nil {
			continue
		}
		if isTransientDepsCacheEntry(name) {
			if now.Sub(info.ModTime()) >= staleDepsCacheTempAge {
				_ = os.RemoveAll(path)
			}
			continue
		}
		if name == keepName || home.IsLocked("deps-cache-"+name) {
			protected++
			continue
		}
		evictable = append(evictable, cacheItem{
			name:     name,
			path:     path,
			lastUsed: depsCacheEntryModTime(path, info.ModTime()),
		})
	}
	kept := evictable[:0]
	for _, item := range evictable {
		if maxAge > 0 && now.Sub(item.lastUsed) > maxAge {
			evictCacheDir(cacheRoot, item.path)
			continue
		}
		kept = append(kept, item)
	}
	if maxEntries <= 0 || protected+len(kept) <= maxEntries {
		return
	}
	slices.SortFunc(kept, func(a, b cacheItem) int {
		if c := b.lastUsed.Compare(a.lastUsed); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})
	allow := max(maxEntries-protected, 0)
	for _, item := range kept[allow:] {
		evictCacheDir(cacheRoot, item.path)
	}
}

func isCacheRenameConflict(err error) bool {
	return errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST)
}

func saveDepsCache(cacheRoot, cacheDir, srcNM, sandboxName string) error {
	if !isRealDir(srcNM) {
		return nil
	}
	if info, err := os.Lstat(cacheRoot); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
		return fmt.Errorf("deps cache root %s is not a real directory", cacheRoot)
	}
	if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(cacheRoot, filepath.Base(cacheDir)+".tmp-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := copyNodeModules(srcNM, filepath.Join(stage, "node_modules")); err != nil {
		return err
	}
	if err := store.SaveJSON(filepath.Join(stage, "meta.json"), depsCacheMeta{Sandbox: sandboxName, Gen: rand.Text()}); err != nil {
		return err
	}
	evictCacheDir(cacheRoot, cacheDir)
	if err := os.Rename(stage, cacheDir); err != nil {
		if isCacheRenameConflict(err) {
			if _, _, ok := loadDepsCache(cacheDir); ok {
				return nil
			}
		}
		return err
	}
	return nil
}

func installCleanAndSave(cacheRoot, cacheDir, dir string, runInstall func() (ran, error)) (ran, error) {
	if err := os.RemoveAll(filepath.Join(dir, "node_modules")); err != nil {
		return ran{}, err
	}
	r, err := runInstall()
	if err != nil || !r.ok() {
		return r, err
	}
	if err := saveDepsCache(cacheRoot, cacheDir, filepath.Join(dir, "node_modules"), r.Obs.Sandbox); err != nil {
		r.Warnings = append(r.Warnings, fmt.Sprintf("Deps cache save failed: %v", err))
	}
	return r, nil
}

func (s *session) installWithRetries(dir string, argv []string, retries int, onTimeout func(ran)) (ran, error) {
	timeout := s.timeout
	r, err := s.install(dir, argv, timeout)
	for n := 0; err == nil && r.Obs.TimedOut && n < retries; n++ {
		onTimeout(r)
		timeout *= 2
		r, err = s.install(dir, argv, timeout)
	}
	return r, err
}

func (s *session) installWithCache(dir string, argv []string, runInstall func() (ran, error)) (ran, error) {
	sweepTempModules(dir)
	key := depsCacheKey(dir, s.adapter, s.image, argv)
	if key == "" {
		return runInstall()
	}
	cacheRoot := filepath.Join(s.home.Dir, "deps-cache")
	cacheDir := filepath.Join(cacheRoot, key)
	var warnings []string
	var failedGen string
	if meta, cachedNM, ok := loadDepsCache(cacheDir); ok {
		r, hit, warn, err := s.restoreDepsCache(dir, argv, key, cacheDir, meta, cachedNM, true)
		if err != nil || hit {
			return r, err
		}
		if warn != "" {
			warnings = append(warnings, warn)
		}
		failedGen = meta.Gen
	}
	var res ran
	saved := false
	err := s.home.LockWait("deps-cache-"+key, func() error {
		if meta, cachedNM, ok := loadDepsCache(cacheDir); ok {
			if failedGen == "" || meta.Gen != failedGen {
				r, hit, warn, err := s.restoreDepsCache(dir, argv, key, cacheDir, meta, cachedNM, false)
				if err != nil || hit {
					res = r
					return err
				}
				if warn != "" {
					warnings = append(warnings, warn)
				}
			}
		}
		evictCacheDir(cacheRoot, cacheDir)
		r, err := installCleanAndSave(cacheRoot, cacheDir, dir, runInstall)
		res = r
		saved = err == nil && r.ok()
		return err
	})
	if saved {
		pruneDepsCache(s.home, cacheRoot, key, DefaultDepsCacheMaxEntries, DefaultDepsCacheMaxAge, time.Now())
	}
	res.Warnings = append(warnings, res.Warnings...)
	return res, err
}

func reportInstall(b *builder, r ran, blockID, hitDid, missDid string, reportDone bool) bool {
	if r.Cached {
		b.did("%s", hitDid)
	} else {
		b.did("%s", missDid)
	}
	for _, w := range r.Warnings {
		b.notDone("%s", w)
	}
	if !r.ok() {
		b.block(blockID, "%s", r.failure())
		return false
	}
	if reportDone {
		if r.Cached {
			b.done("Dependencies reused from cache in %.1fs", r.Obs.DurationS)
		} else {
			b.done("Dependencies installed in %.1fs", r.Obs.DurationS)
		}
	}
	return true
}
