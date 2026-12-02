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

const (
	StatusKilled      = "killed"
	StatusSurvived    = "survived"
	StatusBuildFailed = "build-failed"
)

const TimeoutTest = "(timeout)"

type Kill struct {
	Test string `json:"test"`
	Msg  string `json:"msg,omitempty"`
}

type Entry struct {
	File      string `json:"file"`
	Function  string `json:"function"`
	Kind      string `json:"kind"`
	Line      int    `json:"line"`
	Original  string `json:"original"`
	Mutated   string `json:"mutated"`
	Status    string `json:"status"`
	Uncovered bool   `json:"uncovered,omitempty"`
	KilledBy  []Kill `json:"killed_by,omitempty"`
	FirstSeen string `json:"first_seen"`
	LastRun   string `json:"last_run"`
	KilledAt  string `json:"killed_at,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
}

type Report struct {
	Version int               `json:"version"`
	Entries map[string]*Entry `json:"entries"`
}

type Result struct {
	Mutant    Mutant
	Status    string
	Uncovered bool
	KilledBy  []Kill
}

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

func (r *Report) MarkStale(files map[string]bool, current map[string]bool) {
	for fp, e := range r.Entries {
		if files[e.File] && !current[fp] {
			e.Stale = true
		}
	}
}

type Score struct {
	Killed, Survived, BuildFailed int
}

func (s Score) Percent() float64 {
	if s.Killed+s.Survived == 0 {
		return 100
	}
	return 100 * float64(s.Killed) / float64(s.Killed+s.Survived)
}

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
