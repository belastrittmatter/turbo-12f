//go:build linux

package sandbox

// The Landlock kernel interface, from <linux/landlock.h>. The standard syscall package has none of
// it, and the factory takes no dependency to get it.
const (
	// The Landlock syscalls have the same numbers on every architecture.
	sysLandlockCreateRuleset = 444
	sysLandlockAddRule       = 445
	sysLandlockRestrictSelf  = 446

	landlockCreateRulesetVersion = 1 << 0 // landlock_create_ruleset flag: return the ABI version
	landlockRulePathBeneath      = 1      // landlock_add_rule rule type

	landlockAccessFSExecute     = 1 << 0
	landlockAccessFSWriteFile   = 1 << 1
	landlockAccessFSReadFile    = 1 << 2
	landlockAccessFSReadDir     = 1 << 3
	landlockAccessFSResolveUnix = 1 << 16
	landlockAccessNetBindTCP    = 1 << 0
	landlockAccessNetConnectTCP = 1 << 1
	landlockScopeAbstractUnix   = 1 << 0
	landlockScopeSignal         = 1 << 1

	prSetNoNewPrivs = 38       // PR_SET_NO_NEW_PRIVS
	oPath           = 0x200000 // O_PATH, the same on every architecture Go builds for on Linux
)

// rulesetAttr is struct landlock_ruleset_attr with every field it has today (48 bytes).
type rulesetAttr struct {
	handledAccessFS  uint64
	handledAccessNet uint64
	scoped           uint64
	quietAccessFS    uint64
	quietAccessNet   uint64
	quietScoped      uint64
}
