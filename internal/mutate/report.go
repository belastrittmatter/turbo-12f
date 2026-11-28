package mutate

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// Mutant outcomes.
const (
	StatusKilled      = "killed"
	StatusSurvived    = "survived"
	StatusBuildFailed = "build-failed"
)

// TimeoutTest is the pseudo test name recorded when a mutant is killed by
// the time limit (usually an endless loop).
const TimeoutTest = "(timeout)"

// Kill is one test that failed on a mutant, with the start of its failure
// message. Test is "<module-relative package>.<TestName>".
type Kill struct {
	Test string `json:"test"`
	Msg  string `json:"msg,omitempty"`
}

// Entry is one mutant in the report.
type Entry struct {
	File      string `json:"file"`
	Function  string `json:"function"`
	Kind      string `json:"kind"`
	Line      int    `json:"line"`
	Original  string `json:"original"`
	Mutated   string `json:"mutated"`
	Status    string `json:"status"`
	Uncovered bool   `json:"uncovered,omitempty"` // no test reaches the changed code in its own process; it was run all the same
	KilledBy  []Kill `json:"killed_by,omitempty"`
	FirstSeen string `json:"first_seen"`
	LastRun   string `json:"last_run"`
	KilledAt  string `json:"killed_at,omitempty"` // date the entry last turned from not-killed to killed
	Stale     bool   `json:"stale,omitempty"`     // the code has no such mutant any more
}

// Report is the local mutation report, keyed by fingerprint.
type Report struct {
	Version int               `json:"version"`
	Entries map[string]*Entry `json:"entries"`
}

// Result is the outcome of one mutant in one run.
type Result struct {
	Mutant    Mutant
	Status    string
	Uncovered bool
	KilledBy  []Kill
}

// LoadReport reads a report; a missing file is an empty report.
func LoadReport(file string) (*Report, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return &Report{Version: 1, Entries: map[string]*Entry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	r := &Report{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if r.Entries == nil {
		r.Entries = map[string]*Entry{}
	}
	return r, nil
}

// Save writes the report atomically (temp file, then rename).
func (r *Report) Save(file string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".mutation-report-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return errors.Join(werr, cerr)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Merge records results under their fingerprints. An existing entry is
// updated in place, never duplicated; it keeps its first_seen date. An entry
// that turns killed gets killed_at set to today; one that stops being killed
// loses it. date is "YYYY-MM-DD".
func (r *Report) Merge(results []Result, date string) {
	for _, res := range results {
		m := res.Mutant
		fp := m.Fingerprint()
		e := r.Entries[fp]
		if e == nil {
			e = &Entry{FirstSeen: date}
			r.Entries[fp] = e
		}
		wasKilled := e.Status == StatusKilled
		e.File, e.Function, e.Kind, e.Line = m.File, m.Function, m.Kind, m.Line
		e.Original, e.Mutated = m.Original, m.Mutated
		e.Status, e.Uncovered, e.KilledBy, e.Stale, e.LastRun = res.Status, res.Uncovered, res.KilledBy, false, date
		switch {
		case res.Status != StatusKilled:
			e.KilledAt = ""
		case !wasKilled || e.KilledAt == "":
			e.KilledAt = date
		}
	}
}

// MarkStale flags entries of the given files that no result of this run
// produced: the code they described changed or went away.
func (r *Report) MarkStale(files map[string]bool, current map[string]bool) {
	for fp, e := range r.Entries {
		if files[e.File] && !current[fp] {
			e.Stale = true
		}
	}
}

// Score is the tally of one package.
type Score struct {
	Killed, Survived, BuildFailed int
}

// Percent is killed over killed plus survived; build failures do not count.
func (s Score) Percent() float64 {
	if s.Killed+s.Survived == 0 {
		return 100
	}
	return 100 * float64(s.Killed) / float64(s.Killed+s.Survived)
}

// Scores tallies the live entries per package directory. Stale entries are
// left out.
func (r *Report) Scores() map[string]Score {
	out := map[string]Score{}
	for _, e := range r.Entries {
		if e.Stale {
			continue
		}
		s := out[path.Dir(e.File)]
		switch e.Status {
		case StatusKilled:
			s.Killed++
		case StatusSurvived:
			s.Survived++
		case StatusBuildFailed:
			s.BuildFailed++
		}
		out[path.Dir(e.File)] = s
	}
	return out
}

// Survivors lists the live surviving entries of a package directory in
// file and line order.
func (r *Report) Survivors(dir string) []*Entry {
	var out []*Entry
	for _, e := range r.Entries {
		if !e.Stale && e.Status == StatusSurvived && path.Dir(e.File) == dir {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *Entry) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Kind, b.Kind))
	})
	return out
}
