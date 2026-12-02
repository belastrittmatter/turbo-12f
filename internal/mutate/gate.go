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

func (m Mutant) Describe() string {
	mutated := m.Mutated
	if mutated == "" {
		mutated = "(line deleted)"
	}
	return fmt.Sprintf("%s:%d in %s: operator %s: `%s` became `%s`", m.File, m.Line, m.Function, m.Kind, m.Original, mutated)
}

type Verdict int

const (
	Killed Verdict = iota + 1
	Survived
	Unviable
)

type Limits struct {
	CPU     time.Duration
	Mutants int
	Expired func() bool
}

const (
	CappedMutants = "mutants"
	CappedCPU     = "cpu"
	CappedTime    = "time"
)

type Tally struct {
	Found    int
	Killed   int
	Unviable int
	Survivor *Mutant
	Capped   string
	CPU      time.Duration
}

func (t Tally) NotRun() int {
	tried := t.Killed + t.Unviable
	if t.Survivor != nil {
		tried++
	}
	return t.Found - tried
}

func (t Tally) Share() float64 {
	if t.Found == 0 {
		return 0
	}
	return float64(t.Killed) / float64(t.Found)
}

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

func ChildCPU() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &usage); err != nil {
		return 0
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
