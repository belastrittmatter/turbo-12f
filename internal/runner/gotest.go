package runner

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// goSubcommand is the position and name of the subcommand of a `go` command: `go test ...`,
// `go -C dir test ...` or `go -x test ...`. ok is false for a command that is not `go` or has no subcommand.
func goSubcommand(argv []string) (at int, name string, ok bool) {
	if len(argv) == 0 || path.Base(argv[0]) != "go" {
		return 0, "", false
	}
	for i := 1; i < len(argv); i++ {
		switch {
		case argv[i] == "-C":
			i++
		case strings.HasPrefix(argv[i], "-"):
		default:
			return i, argv[i], true
		}
	}
	return 0, "", false
}

// GoTestIndex is the position of `test` in a `go test` command: `go test ...`, `go -C dir test ...`
// or `go -x test ...`. ok is false for any other command, including a `go` command with another
// subcommand. It is the one place that says what a `go test` tier command is.
func GoTestIndex(argv []string) (int, bool) {
	if at, name, ok := goSubcommand(argv); ok && name == "test" {
		return at, true
	}
	return 0, false
}

// RunsProgramFlag says args hold a go flag that makes the go tool run a program named in the args
// (-toolexec and -vettool run it during the build or vet, -exec runs the test binary through it), as
// `-flag`, `--flag`, `-flag=value` or `--flag=value`. The program is a file the caller wrote.
func RunsProgramFlag(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if strings.HasPrefix(arg, "-") && slices.Contains([]string{"toolexec", "vettool", "exec"}, name) {
			return true
		}
	}
	return false
}

// CompilesOnly says a command only compiles Go and runs none of the code it compiles: `go build`,
// `go install`, `go vet`, `go list` and `go test -c`. `go test` otherwise, `go run` and the like
// execute product code (a `go test -run '^$'` still runs TestMain and every init), and any other
// command can do anything. A command with -toolexec, -vettool or -exec runs a program of the command
// line while it builds, so it does not only compile. Only a command that compiles only may write the
// shared build cache.
func CompilesOnly(argv []string) bool {
	at, name, ok := goSubcommand(argv)
	switch {
	case !ok, RunsProgramFlag(argv[1:]):
		return false
	case name == "test":
		return slices.Contains(argv[at+1:], "-c")
	}
	return slices.Contains([]string{"build", "install", "vet", "list"}, name)
}

// RunsGo says a tier is a Go tier: its test command or its build command is the `go` tool. Only such
// a tier is given the shared Go build cache; a pytest or make tier never sees it.
func RunsGo(argvs ...[]string) bool {
	for _, argv := range argvs {
		if len(argv) > 0 && path.Base(argv[0]) == "go" {
			return true
		}
	}
	return false
}

// goTestPlan is a `go test` tier command taken apart for the prebuilt-binary run: what goes to the
// untimed `go list` and `go test -c`, and what the test binary is run with.
type goTestPlan struct {
	// goBin is argv[0] and dir the value of -C (empty without it).
	goBin, dir string
	// build are the flags that shape the binary, as written (`-tags`, `x`, `-race`...); they go to
	// `go list` and `go test -c`.
	build    []string
	packages []string
	// run are the arguments of the test binary: `-test.paniconexit0`, the timeout and one `-test.x`
	// per run flag of the command, in the order the command gave them (what `go test` passes).
	run []string
	// args follow `-args` and reach the test binary as they are.
	args    []string
	verbose bool
	json    bool
	// parallel is how many packages run at once (-p), 0 for the machine's default.
	parallel int
}

// goFlag says where a `go test` flag goes. A flag of a kind below is the only kind of flag the binary
// run reproduces; any other flag (coverage, benchmarks, -exec, -o...) sends the command to plain `go test`.
type goFlag struct {
	kind  byte // 'b' shapes the binary, 'r' reaches the test binary, 'v' -v, 'j' -json, 'p' -p
	value bool // takes a value
}

var goTestFlags = map[string]goFlag{
	"tags": {'b', true}, "mod": {'b', true}, "modfile": {'b', true}, "gcflags": {'b', true}, "ldflags": {'b', true},
	"asmflags": {'b', true}, "buildvcs": {'b', true}, "race": {'b', false}, "trimpath": {'b', false},
	"asan": {'b', false}, "msan": {'b', false},
	"run": {'r', true}, "skip": {'r', true}, "count": {'r', true}, "timeout": {'r', true}, "parallel": {'r', true},
	"cpu": {'r', true}, "shuffle": {'r', true}, "short": {'r', false}, "failfast": {'r', false},
	"v": {'v', false}, "json": {'j', false}, "p": {'p', true},
}

// planGoTest takes a `go test` command apart. ok is false when it is not one, or when it has a flag the
// binary run does not reproduce (coverage, benchmarks, -exec, -o ...): that command is then run as it is.
func planGoTest(argv []string) (plan goTestPlan, ok bool) {
	at, ok := GoTestIndex(argv)
	if !ok {
		return plan, false
	}
	plan.goBin = argv[0]
	for i := 1; i < at; i++ {
		if argv[i] != "-C" || i+1 >= at {
			return plan, false // a go flag the binary run would not repeat (-x, -n...)
		}
		plan.dir = argv[i+1]
		i++
	}
	timeout := "10m0s"
	var run []string
	rest := argv[at+1:]
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if arg == "-args" || arg == "--args" {
			plan.args = slices.Clone(rest[i+1:])
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			plan.packages = append(plan.packages, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		flag, known := goTestFlags[name]
		if !known {
			return plan, false
		}
		if flag.value && !hasValue {
			if i+1 >= len(rest) {
				return plan, false
			}
			i++
			value = rest[i]
		}
		on := true
		if !flag.value && hasValue {
			var err error
			if on, err = strconv.ParseBool(value); err != nil {
				return plan, false
			}
		}
		switch {
		case flag.kind == 'v':
			plan.verbose = on
		case flag.kind == 'j':
			plan.json = on
		case flag.kind == 'p':
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return plan, false
			}
			plan.parallel = n
			plan.build = append(plan.build, "-p="+value)
		case flag.kind == 'b' && flag.value:
			plan.build = append(plan.build, "-"+name+"="+value)
		case flag.kind == 'b' && on:
			plan.build = append(plan.build, "-"+name)
		case name == "timeout":
			timeout = value
		case flag.value:
			run = append(run, "-test."+name+"="+value)
		case on:
			run = append(run, "-test."+name+"=true")
		}
	}
	plan.run = append([]string{"-test.paniconexit0", "-test.timeout=" + timeout}, run...)
	return plan, true
}

// argv is a go command: goBin, -C dir when the tier command had one, then the subcommand.
func (p goTestPlan) argv(sub ...string) []string {
	out := []string{p.goBin}
	if p.dir != "" {
		out = append(out, "-C", p.dir)
	}
	return append(out, sub...)
}

// listArgv lists the packages of the tier with their directory, whether they have test files, and GOROOT.
// It reads no version control: the cage's checkout cannot, and a main package would make `go list` try.
// A -buildvcs the profile gives comes later and wins.
func (p goTestPlan) listArgv() []string {
	sub := append([]string{"list", "-buildvcs=false", "-f", `{{.ImportPath}}` + "\t" + `{{.Dir}}` + "\t" + `{{if or .TestGoFiles .XTestGoFiles}}test{{end}}` + "\t" + `{{context.GOROOT}}`}, p.build...)
	return p.argv(append(sub, p.packages...)...)
}

// toolArgv asks where the test2json tool is, building it (untimed) when it is not built yet.
func (p goTestPlan) toolArgv() []string { return p.argv("tool", "-n", "test2json") }

// compileArgv builds the test binary of one package into file.
func (p goTestPlan) compileArgv(importPath, file string) []string {
	return p.argv(append(append([]string{"test", "-c", "-o", file}, p.build...), importPath)...)
}

// binaryArgv runs a package's test binary. With -json it runs under `go tool test2json`, which turns
// the binary's `-test.v=test2json` output into the events `go test -json` prints.
func (p goTestPlan) binaryArgv(test2json, importPath, binary string) []string {
	var out []string
	switch {
	case p.json:
		out = []string{test2json, "-p", importPath, "-t", binary}
		out = append(out, p.run...)
		out = append(out, "-test.v=test2json")
	default:
		out = append([]string{binary}, p.run...)
		if p.verbose {
			out = append(out, "-test.v=true")
		}
	}
	return append(out, p.args...)
}
