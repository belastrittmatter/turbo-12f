//go:build linux && (mips || mipsle || mips64 || mips64le)

package sandbox

// rlimitNproc is RLIMIT_NPROC, which the standard syscall package lacks; mips numbers it 8.
const rlimitNproc = 8
