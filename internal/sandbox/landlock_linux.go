//go:build linux

package sandbox

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	fsExecute   = landlockAccessFSExecute
	fsWriteFile = landlockAccessFSWriteFile
	fsReadFile  = landlockAccessFSReadFile
	fsReadDir   = landlockAccessFSReadDir
	// fsRW is every filesystem right up to ABI 5 (bits 0 to 15); HandledFSAccess masks it to what
	// the running kernel knows.
	fsRW          = 1<<16 - 1
	fsIoctlDev    = 1 << 15                     // ioctl on device files; ABI >= 5
	fsResolveUnix = landlockAccessFSResolveUnix // connect to a pathname unix socket; ABI >= 9
	fsRODir       = fsExecute | fsReadFile | fsReadDir
	fsROFile      = fsExecute | fsReadFile
	fsRWFile      = fsExecute | fsWriteFile | fsReadFile
	netTCP        = landlockAccessNetBindTCP | landlockAccessNetConnectTCP
	scopeAll      = landlockScopeAbstractUnix | landlockScopeSignal // ABI >= 6

	// MinCageABI is the oldest ABI the builder's cage runs on.
	MinCageABI = 5
)

var systemRODirs = []string{"/usr", "/usr/local", "/bin", "/sbin", "/lib", "/lib64", "/etc", "/proc", "/sys", "/opt"}
var devRWFiles = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty"}

// LandlockABI is this kernel's Landlock ABI version, 0 when it has none.
var LandlockABI = sync.OnceValue(func() int {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return 0
	}
	v, _, errno := syscall.Syscall(sysLandlockCreateRuleset, 0, 0, landlockCreateRulesetVersion)
	if errno != 0 {
		return 0
	}
	return int(v)
})

// LandlockAvailable is true when this Linux kernel can deny TCP via Landlock (ABI >= 4).
func LandlockAvailable() bool { return LandlockABI() >= 4 }

// Policy is one cage: only Writable can be written, the system dirs and ReadOnly
// can be read, and TCP is denied unless Network. Where the kernel can, the
// command also cannot signal a process outside the cage or connect to a unix
// socket one listens on (the session bus, a container daemon).
type Policy struct {
	Writable []string `json:"writable"`
	ReadOnly []string `json:"read_only,omitempty"`
	Network  bool     `json:"network,omitempty"`
}

// helperName is argv[0] of the process that applies a cage and then execs the
// command. Go has no pre-exec hook, so the runner starts this binary under that
// name; its init (below) restricts one locked thread and execs. The Landlock
// domain and no_new_privs belong to that thread and carry over the exec.
const helperName = "t12-landlock-exec"

// CagedArgv is the argv that runs `argv` inside the cage: start the current
// executable with it as the command and pass the error pipe as fd 3.
func CagedArgv(p Policy, argv []string) ([]string, error) {
	spec, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return append([]string{helperName, string(spec)}, argv...), nil
}

// Self is the executable that carries the cage helper.
func Self() (string, error) { return os.Executable() }

func init() {
	// Any process started as the helper must act as the helper: falling through would run the
	// whole program (a test binary would rerun its tests and start more helpers without end).
	if os.Args[0] == helperName {
		runHelper()
	}
}

func runHelper() {
	runtime.LockOSThread()
	syscall.CloseOnExec(3)
	report := os.NewFile(3, "cage-error")
	fail := func(err error) {
		fmt.Fprintf(report, "%v", err)
		os.Exit(125)
	}
	var p Policy
	if len(os.Args) < 3 {
		fail(fmt.Errorf("%s needs a policy and a command", helperName))
	}
	if err := json.Unmarshal([]byte(os.Args[1]), &p); err != nil {
		fail(err)
	}
	argv := os.Args[2:]
	path, err := exec.LookPath(argv[0])
	if err != nil {
		fail(err)
	}
	if err := limitProcesses(); err != nil {
		fail(err)
	}
	if err := p.restrict(); err != nil {
		fail(err)
	}
	fail(syscall.Exec(path, argv, os.Environ()))
}

// limitProcesses sets RLIMIT_NPROC to the user's running tasks plus ProcessHeadroom, never above
// the limit the process already has. The kernel counts that limit over every task of the real user
// on the machine, not over the cage, so an absolute number would refuse each fork of a user whose
// desktop alone runs more tasks than it, and would stop nothing for a user who runs none.
func limitProcesses() error {
	tasks, err := userTasks()
	if err != nil {
		return fmt.Errorf("cannot count the user's processes: %w", err)
	}
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(rlimitNproc, &limit); err != nil {
		return fmt.Errorf("getrlimit NPROC failed: %w", err)
	}
	limit.Cur = min(uint64(tasks+ProcessHeadroom), limit.Max)
	limit.Max = limit.Cur
	if err := syscall.Setrlimit(rlimitNproc, &limit); err != nil {
		return fmt.Errorf("setrlimit NPROC failed: %w", err)
	}
	return nil
}

// userTasks is the number of tasks (processes and threads) whose real user is ours, read from /proc.
func userTasks() (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	uid, tasks := strconv.Itoa(os.Getuid()), 0
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		status, err := os.ReadFile("/proc/" + entry.Name() + "/status")
		if err != nil {
			continue // gone since the listing
		}
		owner, threads := "", 0
		for line := range strings.Lines(string(status)) {
			if v, ok := strings.CutPrefix(line, "Uid:"); ok {
				owner, _, _ = strings.Cut(strings.TrimSpace(v), "\t") // the real uid comes first
			} else if v, ok := strings.CutPrefix(line, "Threads:"); ok {
				threads, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if owner == uid {
			tasks += threads
		}
	}
	return tasks, nil
}

// HandledFSAccess is the filesystem access the cage restricts under a given ABI: every right the
// kernel knows. A ruleset naming a right the kernel does not know is refused with EINVAL, and
// a verification cage runs from ABI 4 (TCP denial), so the ABI 5 ioctl right is left out there.
// The cage loses nothing else: files stay confined, only ioctl on device nodes is not.
func HandledFSAccess(abi int) uint64 {
	access := uint64(fsRW)
	if abi < 5 {
		access &^= fsIoctlDev
	}
	if abi >= 9 {
		access |= fsResolveUnix
	}
	return access
}

func (p Policy) restrict() error {
	abi := LandlockABI()
	attr := rulesetAttr{handledAccessFS: HandledFSAccess(abi)}
	if !p.Network {
		attr.handledAccessNet = netTCP
	}
	if abi >= 6 {
		attr.scoped = scopeAll
	}
	fd, _, errno := syscall.Syscall(sysLandlockCreateRuleset, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("landlock_create_ruleset failed: %w", errno)
	}
	defer syscall.Close(int(fd))
	add := func(path string, access uint64) error {
		parent, err := syscall.Open(path, oPath|syscall.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("cannot open %s: %w", path, err)
		}
		defer syscall.Close(parent)
		var rule [12]byte                                                    // struct landlock_path_beneath_attr, packed
		binary.NativeEndian.PutUint64(rule[:8], access&attr.handledAccessFS) // a rule may only allow what the ruleset handles
		binary.NativeEndian.PutUint32(rule[8:], uint32(parent))
		if _, _, errno := syscall.Syscall6(sysLandlockAddRule, fd, landlockRulePathBeneath, uintptr(unsafe.Pointer(&rule[0])), 0, 0, 0); errno != 0 {
			return fmt.Errorf("landlock_add_rule failed for %s: %w", path, errno)
		}
		return nil
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	isDir := func(path string) bool { info, err := os.Stat(path); return err == nil && info.IsDir() }
	for _, path := range systemRODirs {
		if exists(path) {
			if err := add(path, fsRODir); err != nil {
				return err
			}
		}
	}
	for _, path := range devRWFiles {
		if exists(path) {
			if err := add(path, fsRWFile); err != nil {
				return err
			}
		}
	}
	if isDir("/dev") {
		if err := add("/dev", fsRODir); err != nil {
			return err
		}
	}
	for _, path := range p.Writable {
		if err := add(path, fsRW); err != nil {
			return err
		}
	}
	for _, path := range p.ReadOnly {
		access := uint64(fsROFile)
		if isDir(path) {
			access = fsRODir
		}
		if err := add(path, access); err != nil {
			return err
		}
	}
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0); errno != 0 {
		return fmt.Errorf("PR_SET_NO_NEW_PRIVS failed: %w", errno)
	}
	if _, _, errno := syscall.Syscall(sysLandlockRestrictSelf, fd, 0, 0); errno != 0 {
		return fmt.Errorf("landlock_restrict_self failed: %w", errno)
	}
	return nil
}
