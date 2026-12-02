package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var forbiddenBypassFlags = []string{"--dangerously-skip-permissions", "--no-sandbox", "--bypass-sandbox"}

func CheckCommand(argv []string) error {
	for _, token := range argv {
		lower := strings.ToLower(strings.TrimSpace(token))
		for _, flag := range forbiddenBypassFlags {
			if lower == flag || strings.HasPrefix(lower, flag+"=") {
				return fmt.Errorf("permission bypass flag %q is forbidden by factory policy", token)
			}
		}
	}
	return nil
}

var forbiddenEnvExact = map[string]bool{}

func init() {
	for key := range strings.FieldsSeq(`
		AGY_ADC_AUTH ASANA_ACCESS_TOKEN ASANA_PAT ASANA_TOKEN
		AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN
		ANTHROPIC_API_KEY DATABASE_URL GITHUB_TOKEN GH_TOKEN
		GOOGLE_APPLICATION_CREDENTIALS GOOGLE_CLOUD_LOCATION
		GOOGLE_CLOUD_QUOTA_PROJECT GOOGLE_GEMINI_BASE_URL OPENAI_API_KEY
		PRODUCTION_DATABASE_URL SUPABASE_SERVICE_ROLE_KEY
		STRIPE_SECRET_KEY SLACK_BOT_TOKEN TURBO_GITHUB_TOKEN
		SSH_AUTH_SOCK SSH_AGENT_PID GIT_ASKPASS SSH_ASKPASS
		GIT_SSH GIT_SSH_COMMAND
		GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_INDEX_FILE
		GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
		GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT
		PYTHONPATH PYTHONHOME PYTHONSTARTUP PYTHONUSERBASE
		LD_PRELOAD DYLD_INSERT_LIBRARIES
		XDG_RUNTIME_DIR DBUS_SESSION_BUS_ADDRESS DBUS_SYSTEM_BUS_ADDRESS
		NOTIFY_SOCKET GPG_AGENT_INFO DOCKER_HOST WAYLAND_DISPLAY DISPLAY`) {
		forbiddenEnvExact[key] = true
	}
}

var forbiddenEnvPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(^|_)(PROD|PRODUCTION)(_|$)`),
	regexp.MustCompile(`(?i)(^|_)(SECRET|PASSWORD|PRIVATE_KEY|ACCESS_TOKEN|AUTH_TOKEN|API_KEY|PAT|TOKEN)(_|$)`),
	regexp.MustCompile(`(?i)^(AWS_|GITHUB_|GH_|ASANA_|STRIPE_|SLACK_|TWILIO_|SENDGRID_|SSH_|GIT_CONFIG_)`),
	regexp.MustCompile(`(?i)^TURBO_.*_URL$`),
}

func IsForbiddenEnvKey(key string) bool {
	if forbiddenEnvExact[strings.ToUpper(key)] {
		return true
	}
	for _, p := range forbiddenEnvPatterns {
		if p.MatchString(key) {
			return true
		}
	}
	return false
}

func WithEnv(environ []string, set map[string]string) []string {
	out := make([]string, 0, len(environ)+len(set))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if _, replaced := set[name]; !replaced && !IsForbiddenEnvKey(name) {
			out = append(out, kv)
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, k+"="+set[k])
	}
	return out
}

func VerifyHome(home, taskID string) string {
	return filepath.Join(home, "verify-home", taskID)
}

func TempDir(home, taskID string) string {
	abs, err := filepath.Abs(home)
	if err != nil {
		abs = home
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(os.TempDir(), "t12-"+hex.EncodeToString(sum[:4])+"-"+taskID)
}

func RemoveTempDir(home, taskID string) error {
	return os.RemoveAll(TempDir(home, taskID))
}

const (
	StaleCheckoutAge      = 24 * time.Hour
	checkoutSweepInterval = time.Hour
)

var checkoutSweeps = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func maybeSweepStaleCheckouts(absHome string) {
	now := time.Now()
	checkoutSweeps.Lock()
	if now.Sub(checkoutSweeps.at[absHome]) < checkoutSweepInterval {
		checkoutSweeps.Unlock()
		return
	}
	checkoutSweeps.at[absHome] = now
	checkoutSweeps.Unlock()
	_, _ = SweepCheckouts(absHome, StaleCheckoutAge)
}

func MountScratch(home, prefix string) (string, error) {
	if strings.TrimSpace(home) == "" {
		return "", errors.New("sandbox: home directory is required")
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", err
	}
	root := filepath.Join(abs, "checkouts")
	if err := makePrivateDir(root, "mount scratch"); err != nil {
		return "", err
	}
	maybeSweepStaleCheckouts(abs)
	dir, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

func SweepCheckouts(home string, maxAge time.Duration) (int, error) {
	return sweepCheckouts(home, maxAge, false)
}

func SweepIdleCheckouts(home string) (int, error) {
	return sweepCheckouts(home, 0, true)
}

func sweepCheckouts(home string, maxAge time.Duration, skipFreshJob bool) (int, error) {
	if strings.TrimSpace(home) == "" {
		return 0, errors.New("sandbox: home directory is required")
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return 0, err
	}
	root := filepath.Join(abs, "checkouts")
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	dir, err := openPrivateDir(root, "checkout sweep")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	removed := 0
	var firstErr error
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(root, name)
		info, lerr := os.Lstat(path)
		if lerr != nil {
			continue
		}
		entryAge := maxAge
		if skipFreshJob && strings.HasPrefix(name, "job-checkout-") && (entryAge <= 0 || entryAge < StaleCheckoutAge) {
			entryAge = StaleCheckoutAge
		}
		if entryAge > 0 && !latestCheckoutModTime(path, info).Before(now.Add(-entryAge)) {
			continue
		}
		if rerr := os.RemoveAll(path); rerr != nil {
			if firstErr == nil {
				firstErr = rerr
			}
			continue
		}
		removed++
	}
	return removed, firstErr
}

func latestCheckoutModTime(path string, info fs.FileInfo) time.Time {
	latest := info.ModTime()
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return latest
	}
	children, err := os.ReadDir(path)
	if err != nil {
		return latest
	}
	for _, c := range children {
		if ci, lerr := os.Lstat(filepath.Join(path, c.Name())); lerr == nil && ci.ModTime().After(latest) {
			latest = ci.ModTime()
		}
	}
	return latest
}

func LinkNodeModules(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && e.IsDir() && e.Name() != ".bin" {
			continue
		}
		if err := os.Symlink(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

const (
	MountProbeTimeout      = 30 * time.Second
	mountProbeExitCheckout = 41
	mountProbeExitReadOnly = 42
)

type MountProbeResult struct {
	ExitCode int
	TimedOut bool
	Stderr   string
}

func CheckDockerMounts(checkoutDir, homeDir string, readOnly []string, run func(argv []string) (MountProbeResult, error)) error {
	argv, cleanup, err := prepareMountProbe(checkoutDir, readOnly)
	if err != nil {
		return err
	}
	defer cleanup()
	res, err := run(argv)
	if err != nil {
		return err
	}
	return formatMountProbeError(checkoutDir, homeDir, readOnly, res)
}

func prepareMountProbe(checkoutDir string, readOnly []string) ([]string, func(), error) {
	probe := filepath.Join(checkoutDir, ".t12-mount-probe")
	if err := os.WriteFile(probe, []byte("ok\n"), 0o600); err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.Remove(probe) }
	args := []string{probe}
	for _, ro := range readOnly {
		info, err := os.Stat(ro)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		if !info.IsDir() {
			args = append(args, "f", ro)
			continue
		}
		entries, err := os.ReadDir(ro)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		target := ro
		if len(entries) > 0 {
			target = filepath.Join(ro, entries[0].Name())
		}
		args = append(args, "e", target)
	}
	script := fmt.Sprintf(`test -f "$1" && test -r "$1" || exit %d; shift; while [ "$#" -ge 2 ]; do k="$1"; p="$2"; shift 2; if [ "$k" = f ]; then test -f "$p" && test -r "$p" || exit %d; else test -e "$p" || test -L "$p" || exit %d; fi; done`,
		mountProbeExitCheckout, mountProbeExitReadOnly, mountProbeExitReadOnly)
	argv := append([]string{"sh", "-c", script, "sh"}, args...)
	return argv, cleanup, nil
}

func formatMountProbeError(checkoutDir, homeDir string, readOnly []string, res MountProbeResult) error {
	switch {
	case res.TimedOut:
		return fmt.Errorf("docker mount probe timed out in %s", checkoutDir)
	case res.ExitCode == 0:
		return nil
	case res.ExitCode == mountProbeExitCheckout:
		return fmt.Errorf("docker container cannot read host checkout directory %s; ensure T12_HOME (%s) is on a path shared with Docker/Colima", checkoutDir, homeDir)
	case res.ExitCode == mountProbeExitReadOnly:
		return fmt.Errorf("docker container cannot read mounted read-only path(s) (%s); ensure they are on a path shared with Docker/Colima", strings.Join(readOnly, ", "))
	default:
		detail := strings.TrimSpace(res.Stderr)
		if len(detail) > 400 {
			detail = "..." + detail[len(detail)-400:]
		}
		if detail == "" {
			detail = "no stderr"
		}
		return fmt.Errorf("docker mount probe failed in %s (exit %d): %s", checkoutDir, res.ExitCode, detail)
	}
}

func openPrivateDir(path, what string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("refusing %s %s: it is a symlink or not a directory", what, path)
	}
	dir, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("refusing %s %s: %w", what, path, err)
	}
	opened, err := dir.Stat()
	if err != nil {
		_ = dir.Close()
		return nil, err
	}
	if stat, ok := opened.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() || !os.SameFile(info, opened) {
		_ = dir.Close()
		return nil, fmt.Errorf("refusing %s %s: it is not owned by this user", what, path)
	}
	return dir, nil
}

func makePrivateDir(path, what string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	dir, err := openPrivateDir(path, what)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Chmod(0o700)
}

func GoCacheDir(home, project string) (string, error) {
	name := project
	switch {
	case name == "":
		name = "_none"
	case name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, "_"):
		return "", fmt.Errorf("project %q is not a folder name for its build cache", project)
	}
	return filepath.Join(home, "go-cache", name), nil
}

func GoCache(home, project string) (string, error) {
	dir, err := GoCacheDir(home, project)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := makePrivateDir(path, "build cache"); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// VerificationEnv is an empty home for verification commands: no credential
// stores, no global git config. The XDG directories move with HOME: a host
// XDG_CONFIG_HOME would point git at the operator's real config, which the cage
// then denies, and git treats an unreadable config as fatal. Tools that keep a
// cache (go build) keep it here, so a task's lanes share one build cache.
// TMPDIR is the task's TempDir, outside the home: temp files are cheap to lose
// and slow on a disk.
func VerificationEnv(home, taskID string) (map[string]string, error) {
	verifyHome := VerifyHome(home, taskID)
	if err := store.MkdirPrivate(verifyHome); err != nil {
		return nil, err
	}
	tmp := TempDir(home, taskID)
	if err := makePrivateDir(tmp, "temp dir"); err != nil {
		return nil, err
	}
	env := map[string]string{"HOME": verifyHome, "TMPDIR": tmp, "GIT_CONFIG_NOSYSTEM": "1"}
	for _, dir := range [][2]string{{"XDG_CONFIG_HOME", ".config"},
		{"XDG_CACHE_HOME", ".cache"}, {"XDG_DATA_HOME", ".local/share"}, {"XDG_STATE_HOME", ".local/state"}} {
		env[dir[0]] = filepath.Join(verifyHome, dir[1])
		if err := store.MkdirPrivate(env[dir[0]]); err != nil {
			return nil, err
		}
	}
	return env, nil
}

func ToolchainDirs(getenv func(string) string, userHome string) ([]string, error) {
	var dirs []string
	realHome, err := filepath.EvalSymlinks(userHome)
	if err != nil {
		realHome = userHome
	}
	for entry := range strings.SplitSeq(getenv("T12_TOOLCHAIN_DIRS"), string(os.PathListSeparator)) {
		if entry == "" {
			continue
		}
		if !filepath.IsAbs(entry) {
			return nil, fmt.Errorf("T12_TOOLCHAIN_DIRS entry %q is not an absolute path", entry)
		}
		real, err := filepath.EvalSymlinks(entry)
		if err != nil {
			real = filepath.Clean(entry)
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("T12_TOOLCHAIN_DIRS entry %q is not a directory", entry)
		}
		if real == realHome || real == "/" || strings.HasPrefix(realHome+"/", real+"/") {
			return nil, fmt.Errorf("T12_TOOLCHAIN_DIRS entry %q would expose the home directory or more; name the toolchain's own install dir", entry)
		}
		dirs = append(dirs, real)
	}
	return dirs, nil
}

func HostToolchainDirs() ([]string, error) {
	home, _ := os.UserHomeDir()
	return ToolchainDirs(os.Getenv, home)
}

const DefaultDockerImage = "golang:1.27"

const ProcessHeadroom = 8192

func DockerRunArgv(name, image, worktree, verifyHome, tempDir, goCache string, env map[string]string, argv, readOnly []string) []string {
	return DockerRunArgvIn(name, image, worktree, worktree, verifyHome, tempDir, goCache, false, env, argv, readOnly)
}

// ContainerUser is the --user a container runs as so it reads and writes the host user's bind mounts as its
// own: T12_CONTAINER_USER overrides it when set to a numeric uid or uid:gid (for example "0:0" inside a Linux
// container running on macOS Colima), otherwise 0:0 on macOS (virtiofs) and uid:gid on Linux.
func ContainerUser() string {
	if u := strings.TrimSpace(os.Getenv("T12_CONTAINER_USER")); u != "" {
		if validContainerUser(u) {
			return u
		}
		fmt.Fprintf(os.Stderr, "t12: ignoring invalid T12_CONTAINER_USER=%q (expected numeric uid or uid:gid)\n", u)
	}
	if runtime.GOOS == "darwin" {
		return "0:0"
	}
	return fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
}

func validContainerUser(s string) bool {
	if s == "" {
		return false
	}
	uid, gid, hasGID := strings.Cut(s, ":")
	if hasGID && gid == "" {
		return false
	}
	return validUint32(uid) && (!hasGID || validUint32(gid))
}

func validUint32(s string) bool {
	if s == "" || s[0] < '0' || s[0] > '9' {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 32)
	return err == nil
}

func DockerRunArgvIn(name, image, worktree, workdir, verifyHome, tempDir, goCache string, network bool, env map[string]string, argv, readOnly []string) []string {
	containerDir := worktree
	if workdir != "" {
		cleanWt := filepath.Clean(worktree)
		cleanDir := filepath.Clean(workdir)
		if cleanDir == cleanWt || strings.HasPrefix(cleanDir, cleanWt+string(filepath.Separator)) {
			containerDir = workdir
		}
	}
	out := []string{"docker", "run", "--rm"}
	if !network {
		out = append(out, "--network", "none")
	}
	out = append(out, "-v", bind(worktree, "rw"), "-v", bind(verifyHome, "rw"))
	if tempDir != "" {
		out = append(out, "-v", bind(tempDir, "rw"))
	}
	if goCache != "" {
		out = append(out, "-v", bind(goCache, "rw"))
	}
	for _, path := range readOnly {
		out = append(out, "-v", bind(path, "ro"))
	}
	out = append(out, "--name", name, "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", strconv.Itoa(ProcessHeadroom),
		"-w", containerDir, "--user", ContainerUser())
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, "-e", k+"="+env[k])
	}
	return append(append(out, image), argv...)
}

// bind is a `-v` spec that mounts path at its own path in the container. The source is path with its
// symlinks resolved: a VM that shares only real host directories (Colima shares /private/var/folders,
// not the /var/folders link) would otherwise create an empty directory for it, silently. The target
// keeps path, so the command finds what it was given (TMPDIR under /var/folders).
func bind(path, mode string) string {
	src := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		src = real
	}
	return src + ":" + path + ":" + mode
}

type Host interface {
	Getenv(key string) string
	GOOS() string
	MacOSMajor() (int, error)
	LandlockAvailable() bool
	DockerAvailable() bool
	DockerImagePresent(image string) bool
}

const MinMacOSMajor = 26

type osHost struct{}

func (osHost) Getenv(key string) string { return os.Getenv(key) }
func (osHost) GOOS() string             { return runtime.GOOS }
func (osHost) MacOSMajor() (int, error) {
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		return 0, err
	}
	major, _, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
	return strconv.Atoi(major)
}
func (osHost) LandlockAvailable() bool { return LandlockAvailable() }
func (osHost) DockerAvailable() bool   { return dockerOK(15*time.Second, "info") }
func (osHost) DockerImagePresent(image string) bool {
	return dockerOK(30*time.Second, "image", "inspect", image)
}

func dockerOK(timeout time.Duration, args ...string) bool {
	return dockerOKEnv(timeout, DockerClientEnv(os.Environ()), args...)
}

func dockerCLIOutput(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = DockerClientEnv(os.Environ())
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func DockerCPUs() int {
	out, err := dockerCLIOutput(15*time.Second, "info", "--format", "{{.NCPU}}")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(out)
	return n
}

func DockerImageID(image string) string {
	out, _ := dockerCLIOutput(15*time.Second, "image", "inspect", "--format", "{{.Id}}", image)
	return out
}

var OSHost Host = osHost{}

func DetectAdapter(h Host) string {
	if h.LandlockAvailable() {
		return "landlock"
	}
	return "none"
}

func ResolveAdapter(h Host, taskAdapter, taskImage string) (adapter, image string, err error) {
	requested := first(taskAdapter, h.Getenv("T12_SANDBOX_ADAPTER"), "auto")
	image = first(taskImage, h.Getenv("T12_SANDBOX_IMAGE"), DefaultDockerImage)
	mac := h.GOOS() == "darwin"
	if mac {
		if major, err := h.MacOSMajor(); err != nil || major < MinMacOSMajor {
			return "", "", fmt.Errorf("macOS %d or later is required (this host reports %d, %v)", MinMacOSMajor, major, err)
		}
	}
	switch requested {
	case "docker":
		return dockerAdapter(h, image, "")
	case "landlock":
		if !h.LandlockAvailable() {
			return "", "", fmt.Errorf("sandbox_adapter 'landlock' requested but this kernel cannot do it")
		}
		return "landlock", "", nil
	case "auto":
		if adapter = DetectAdapter(h); adapter == "none" && mac {
			return dockerAdapter(h, image, "macOS has no Landlock, so the factory runs its commands in Docker: ")
		}
		return adapter, "", nil
	}
	return "", "", fmt.Errorf("unknown sandbox_adapter %q; use 'docker', 'landlock', or 'auto'", requested)
}

func dockerAdapter(h Host, image, why string) (string, string, error) {
	if !h.DockerAvailable() {
		return "", "", fmt.Errorf("%sDocker is unavailable (no docker binary, or the daemon does not answer `docker info`); start Docker Desktop, Colima or OrbStack", why)
	}
	if !h.DockerImagePresent(image) {
		return "", "", fmt.Errorf("%sdocker image %q is not present locally; pull it first: docker pull %s", why, image, image)
	}
	return "docker", image, nil
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
