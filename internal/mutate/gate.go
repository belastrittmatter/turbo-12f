package mutate

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The pieces below are what the mutation gate is made of: which mutants a candidate gets, in which
// order, and how long the gate keeps trying. Running a mutant is the caller's: it knows the
// sandbox, the tiers and the checkout.

// Excluded says a path is not production code the gate may mutate: not a Go source file, a test
// file, or a file `go` never compiles (testdata, vendor, a folder that starts with `_` or `.`).
// A mutant in such a file would survive for no reason a test could remove.
func Excluded(file string) bool {
	if path.Ext(file) != ".go" || strings.HasSuffix(file, "_test.go") {
		return true
	}
	for part := range strings.SplitSeq(path.Dir(file), "/") {
		if part == "testdata" || part == "vendor" || (part != "" && part != "." && strings.ContainsAny(part[:1], "_.")) {
			return true
		}
	}
	return false
}

// Select is the mutants of the sources that sit on a changed line, in the order the gate tries them:
// the ones named in first (the survivors of an earlier candidate, by fingerprint) before the rest,
// then by a hash of the fingerprint, so a cap cuts an even spread through the change and not the
// first file. The order depends on the mutants alone: the same change gives the same order.
func Select(sources map[string][]byte, changed func(file string, line int) bool, first []string) ([]Mutant, error) {
	files := make([]string, 0, len(sources))
	for file := range sources {
		files = append(files, file)
	}
	slices.Sort(files)
	var picked []Mutant
	for _, file := range files {
		found, err := Find(file, sources[file])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, m := range found {
			if changed(file, m.Line) {
				picked = append(picked, m)
			}
		}
	}
	rank := func(m Mutant) (int, string) {
		fp := m.Fingerprint()
		if i := slices.Index(first, fp); i >= 0 {
			return i, ""
		}
		sum := sha256.Sum256([]byte(fp))
		return len(first), hex.EncodeToString(sum[:])
	}
	slices.SortStableFunc(picked, func(a, b Mutant) int {
		ra, ha := rank(a)
		rb, hb := rank(b)
		return cmp.Or(cmp.Compare(ra, rb), cmp.Compare(ha, hb))
	})
	return picked, nil
}

// Describe is the mutant as a reader needs it: where it is, which operator made it, and the line
// before and after.
func (m Mutant) Describe() string {
	mutated := m.Mutated
	if mutated == "" {
		mutated = "(line deleted)"
	}
	return fmt.Sprintf("%s:%d in %s: operator %s: `%s` became `%s`", m.File, m.Line, m.Function, m.Kind, m.Original, mutated)
}

// Verdict is what the tests made of one mutant.
type Verdict int

const (
	// Killed: a test failed, or the tests did not finish in their time.
	Killed Verdict = iota + 1
	// Survived: every test passed with the mutant in.
	Survived
	// Unviable: the mutant did not build, so no test ran against it.
	Unviable
)

// Limits are how much of a candidate's mutants the gate runs: at most Mutants viable mutants, no new
// one once CPU has been spent, and none once Expired (when set) says the run's time is gone. CPU is
// the gate's own child processes (ChildCPU), which a container's processes are not.
type Limits struct {
	CPU     time.Duration
	Mutants int
	Expired func() bool
}

// What stopped the gate before every mutant was run.
const (
	CappedMutants = "mutants"
	CappedCPU     = "cpu"
	CappedTime    = "time"
)

// Tally is what one gate run found.
type Tally struct {
	// Found is every mutant on the changed lines, run or not.
	Found    int
	Killed   int
	Unviable int
	// Survivor is the first mutant no test killed; the gate stops there.
	Survivor *Mutant
	// Capped is CappedMutants, CappedCPU or CappedTime when mutants were left unrun, else "".
	Capped string
	// CPU is what the runs spent.
	CPU time.Duration
}

// NotRun is the mutants found and not tried.
func (t Tally) NotRun() int {
	tried := t.Killed + t.Unviable
	if t.Survivor != nil {
		tried++
	}
	return t.Found - tried
}

// Share is the share of the mutants found that the tests killed; mutants not run count as not killed.
func (t Tally) Share() float64 {
	if t.Found == 0 {
		return 0
	}
	return float64(t.Killed) / float64(t.Found)
}

// Try runs the tests against the mutants in order until one survives, a limit is reached, or none
// are left. cpu is the CPU spent so far, read before every mutant; try runs the tests against one.
func Try(mutants []Mutant, lim Limits, cpu func() time.Duration, try func(Mutant) (Verdict, error)) (Tally, error) {
	tally := Tally{Found: len(mutants)}
	start, viable := cpu(), 0
	for i, m := range mutants {
		switch spent := cpu() - start; {
		case lim.Expired != nil && lim.Expired():
			tally.Capped, tally.CPU = CappedTime, spent
			return tally, nil
		case viable >= lim.Mutants:
			tally.Capped, tally.CPU = CappedMutants, spent
			return tally, nil
		case spent >= lim.CPU:
			tally.Capped, tally.CPU = CappedCPU, spent
			return tally, nil
		}
		verdict, err := try(m)
		if err != nil {
			return tally, err
		}
		switch verdict {
		case Killed:
			tally.Killed++
			viable++
		case Unviable:
			tally.Unviable++
		case Survived:
			tally.Survivor = &mutants[i]
			tally.CPU = cpu() - start
			return tally, nil
		default:
			return tally, fmt.Errorf("mutant %s: unknown verdict %d", m.Describe(), verdict)
		}
	}
	tally.CPU = cpu() - start
	return tally, nil
}

// ChildCPU is the CPU time (user and system) of every child process this process has waited for.
// The gate reads it before each mutant: a mutant's build and test run are children, so the
// difference is what the gate spent, whatever the machine's load made of its wall time.
func ChildCPU() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &usage); err != nil {
		return 0
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
