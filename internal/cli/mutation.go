package cli

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/mutate"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

var (
	_ tdd.MutationHost = stepHost{}
	_ tdd.MutantHost   = stepHost{}
)

// addedLiner is a Repo that can say which lines a change added; the real worktree git can.
type addedLiner interface {
	AddedLines(a, b string, pathspecs ...string) (map[string][]gitio.LineRange, error)
}

// Mutate is the mutation check of final: mutants of the production lines the run changed since its
// base commit, each run against the unit tier in a fresh checkout, until one survives or a cap is
// reached. The mutants named in skip, which a worker claimed equivalent, are not run; they are
// counted apart from the killed. It is not a gate: a project that cannot be mutated (not Go) is
// recorded as skipped.
func (h stepHost) Mutate(repo tdd.Repo, tip string, first, skip []string) (tdd.MutationResult, error) {
	run := h.run
	record := model.Obj(run["tdd"])
	started := time.Now()
	result := map[string]any{"tier": "unit", "found": 0, "killed": 0, "unviable": 0, "not_run": 0, "equivalent": 0,
		"share": 0.0, "cpu_s": 0.0, "capped": nil, "survivor": nil}
	var log []string
	finish := func(outcome, summary string) (tdd.MutationResult, error) {
		result["outcome"], result["summary"] = outcome, summary
		ref, err := h.mutationEvidence(tip, result, log, started)
		if err != nil {
			return tdd.MutationResult{}, err
		}
		result["evidence"] = ref
		return tdd.MutationResult{Record: result, Ref: ref}, nil
	}
	command := model.StringList(model.Obj(model.Obj(record["tiers"])["unit"])["command"])
	if _, isGo := runner.GoTestIndex(command); !isGo {
		return finish(tdd.MutationNotSupported, "skipped, not supported: the unit tier of this project does not run `go test`, so nothing was mutated")
	}
	lines, ok := repo.(addedLiner)
	if !ok {
		return finish(tdd.MutationNotSupported, "skipped, not supported: this worktree cannot list the lines a change added")
	}
	added, err := lines.AddedLines(model.Str(run["base_commit"]), tip, "*.go")
	if err != nil {
		return tdd.MutationResult{}, err
	}
	var files []string
	testGlobs, protected := tdd.TestGlobs(record), model.StringList(run["protected_paths"])
	for file := range added {
		if !mutate.Excluded(file) && !globs.Match(file, testGlobs) && !model.Under(file, protected) {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	if len(files) == 0 {
		return finish(tdd.MutationNoChanges, "skipped: the candidate changes no Go production file, so nothing was mutated")
	}
	chk, err := h.checkout(tip)
	if err != nil {
		return tdd.MutationResult{}, err
	}
	defer chk.remove()
	sources := map[string][]byte{}
	perms := map[string]os.FileMode{}
	for _, file := range files {
		src, perm, err := readSource(chk.dir, file)
		if err != nil {
			continue // a symlink or a file the commit does not hold as a plain file is not mutated
		}
		sources[file], perms[file] = src, perm
	}
	changed := func(file string, line int) bool {
		return slices.ContainsFunc(added[file], func(r gitio.LineRange) bool { return line >= r.From && line <= r.To })
	}
	mutants, err := mutate.Select(sources, changed, first)
	if err != nil {
		return tdd.MutationResult{}, err
	}
	claimed := 0
	mutants = slices.DeleteFunc(mutants, func(m mutate.Mutant) bool {
		if slices.Contains(skip, m.Fingerprint()) {
			claimed++
			return true
		}
		return false
	})
	result["equivalent"] = claimed
	if len(mutants) == 0 {
		if claimed > 0 {
			return finish(tdd.MutationNoMutants, fmt.Sprintf("no mutants to run: the %d mutant(s) found were all claimed equivalent", claimed))
		}
		return finish(tdd.MutationNoMutants, fmt.Sprintf("no mutants: the %d changed production file(s) hold no line a mutation operator applies to", len(files)))
	}
	limits := mutate.Limits{CPU: tdd.MutationCPU, Mutants: tdd.MutationMaxMutants,
		Expired: func() bool { return model.TimeLeftS(h.run) <= 0 }}
	tally, err := mutate.Try(mutants, limits, mutate.ChildCPU, func(m mutate.Mutant) (mutate.Verdict, error) {
		verdict, err := h.tryMutant(chk, command, m, sources[m.File], perms[m.File])
		log = append(log, fmt.Sprintf("%-8s %s", verdictName(verdict), m.Describe()))
		return verdict, err
	})
	if err != nil {
		return tdd.MutationResult{}, err
	}
	result["found"], result["killed"], result["unviable"], result["not_run"] = tally.Found, tally.Killed, tally.Unviable, tally.NotRun()
	result["share"], result["cpu_s"] = round(tally.Share(), 3), round(tally.CPU.Seconds(), 1)
	if tally.Capped != "" {
		result["capped"] = tally.Capped
	}
	if tally.Survivor != nil {
		m := *tally.Survivor
		result["survivor"] = m.Describe()
		res, err := finish(tdd.MutationSurvived, "a mutant survived: "+m.Describe())
		if err != nil {
			return res, err
		}
		res.Survivor = tdd.MutantRecord(m, string(sources[m.File][m.Start:m.End]), tip)
		return res, nil
	}
	outcome, how := tdd.MutationAllKilled, "every mutant was killed"
	if tally.Capped != "" {
		outcome, how = tdd.MutationCapped, fmt.Sprintf("stopped at the %s cap (%d of %d mutants not run)", tally.Capped, tally.NotRun(), tally.Found)
	}
	equivalent := ""
	if claimed > 0 {
		equivalent = fmt.Sprintf("; %d claimed equivalent", claimed)
	}
	return finish(outcome, fmt.Sprintf("killed %d of %d mutants (%.0f%%); %d unviable, %d not run%s: %s",
		tally.Killed, tally.Found, tally.Share()*100, tally.Unviable, tally.NotRun(), equivalent, how))
}

func verdictName(v mutate.Verdict) string {
	switch v {
	case mutate.Killed:
		return "killed"
	case mutate.Survived:
		return "survived"
	case mutate.Unviable:
		return "unviable"
	}
	return "error"
}

func round(v float64, places int) float64 {
	scale := math.Pow(10, float64(places))
	return math.Round(v*scale) / scale
}

// tryMutant runs the unit tier against one mutant in the check's checkout and puts the file back.
// A failing test kills it, every test passing lets it survive, and a build that fails means no
// test ran against it.
func (h stepHost) tryMutant(chk checkout, command []string, m mutate.Mutant, src []byte, perm os.FileMode) (verdict mutate.Verdict, err error) {
	path := filepath.Join(chk.dir, m.File)
	if err := os.WriteFile(path, m.Apply(src), perm); err != nil {
		return 0, err
	}
	// The next mutant is made from the file as it was: a file that cannot be put back ends the check.
	defer func() {
		if restore := os.WriteFile(path, src, perm); restore != nil && err == nil {
			verdict, err = 0, restore
		}
	}()
	result, err := h.tierIn(chk, "unit", command)
	if err != nil {
		return 0, err
	}
	switch {
	case result.BuildFailed():
		return mutate.Unviable, nil
	case result.Test.ExitCode != 0 && result.Build == nil && mutate.BuildFailedOutput(result.Test.Stdout+result.Test.Stderr):
		// No build step saw it (a flag planGoTest does not reproduce runs `go test` itself).
		return mutate.Unviable, nil
	case result.Test.TimedOut || result.Test.ExitCode != 0:
		return mutate.Killed, nil
	}
	return mutate.Survived, nil
}

// mutationEvidence stores what the check did as evidence.
func (h stepHost) mutationEvidence(commit string, result map[string]any, log []string, started time.Time) (map[string]any, error) {
	var text strings.Builder
	fmt.Fprintf(&text, "mutation check on %s\noutcome: %v\n%v\n", commit, result["outcome"], result["summary"])
	fmt.Fprintf(&text, "found %v, killed %v, unviable %v, not run %v, claimed equivalent %v; cpu %vs; wall %.1fs\n",
		result["found"], result["killed"], result["unviable"], result["not_run"], result["equivalent"], result["cpu_s"], time.Since(started).Seconds())
	if len(log) > 0 {
		text.WriteString("mutants run, in order:\n")
		for _, line := range log {
			fmt.Fprintf(&text, "  %s\n", line)
		}
	}
	name := "mutation-output.txt"
	if result["outcome"] == tdd.MutationSurvived {
		name = fmt.Sprintf("mutation-survived-%d.txt", model.Int(model.Obj(h.run["budgets"])["repairs_used"])+1)
	}
	return evidence.Write(h.home, model.TaskID(h.run), name, []byte(text.String()))
}
