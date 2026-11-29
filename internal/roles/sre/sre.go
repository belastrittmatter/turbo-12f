package sre

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const Role = "sre"

const DownAfter = 3

const SlowAfter = 2 * time.Second

type Probe struct {
	At     time.Time `json:"at"`
	URL    string    `json:"url"`
	Status int       `json:"status"`
	MS     int64     `json:"ms"`
	Error  string    `json:"error,omitempty"`
}

func (p Probe) Failed() bool { return p.Error != "" || p.Status >= 500 }

func (p Probe) Signature() string {
	if p.Error != "" {
		return "GET " + p.URL + ": " + p.Error
	}
	return fmt.Sprintf("GET %s: HTTP %d", p.URL, p.Status)
}

var (
	hexRe    = regexp.MustCompile(`\b[0-9a-f]{8,}\b`)
	numRe    = regexp.MustCompile(`\d+`)
	portRe   = regexp.MustCompile(`:\d+\b`)
	spacesRe = regexp.MustCompile(`\s+`)
)

func Fingerprint(signature string) string {
	s := strings.ToLower(signature)
	s = hexRe.ReplaceAllString(s, "<hex>")
	s = portRe.ReplaceAllString(s, ":<port>")
	s = numRe.ReplaceAllString(s, "<n>")
	s = strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
	return store.SHA256([]byte(s))[:16]
}

type Verdict struct {
	Down      *time.Time
	New       map[string]string
	Slow      int
	Unwatched [][2]time.Time
	Probes    int
	Failed    int
}

func Judge(probes []Probe, every time.Duration, known map[string]bool) Verdict {
	v := Verdict{New: map[string]string{}, Probes: len(probes)}
	run := 0
	for i, p := range probes {
		if i > 0 && p.At.Sub(probes[i-1].At)-time.Duration(probes[i-1].MS)*time.Millisecond > 2*every {
			v.Unwatched = append(v.Unwatched, [2]time.Time{probes[i-1].At, p.At})
		}
		if !p.Failed() {
			run = 0
			if time.Duration(p.MS)*time.Millisecond > SlowAfter {
				v.Slow++
			}
			continue
		}
		v.Failed++
		run++
		if run == DownAfter && v.Down == nil {
			at := probes[i-DownAfter+1].At
			v.Down = &at
		}
		fp := Fingerprint(p.Signature())
		if !known[fp] {
			if _, seen := v.New[fp]; !seen {
				v.New[fp] = p.Signature()
			}
		}
	}
	return v
}

func (v Verdict) Findings(target string) []record.Finding {
	var fs []record.Finding
	if v.Down != nil {
		fs = append(fs, record.Finding{ID: "sre-down", Severity: record.Blocking, Rule: "sre.down",
			Message: fmt.Sprintf("%s is down: %d failed probes in a row from %s. An incident opens.", target, DownAfter, v.Down.Format(time.RFC3339))})
	}
	for fp, example := range v.New {
		fs = append(fs, record.Finding{ID: "sre-fingerprint-" + fp, Severity: record.Blocking, Rule: "sre.fingerprint",
			Message: fmt.Sprintf("A failure not seen before (fingerprint %s): %s. One event is an incident.", fp, example)})
	}
	if v.Slow > 0 {
		fs = append(fs, record.Finding{ID: "sre-slow", Severity: record.ShouldFix, Rule: "sre.slow",
			Message: fmt.Sprintf("%d answer(s) of %s took over %s: slow pages are a should-fix, not an incident.", v.Slow, target, SlowAfter)})
	}
	return fs
}

// FingerprintsKind is the documents kind of a project's known failure fingerprints (key: the project).
const FingerprintsKind = "sre-fingerprints"

func Known(h record.Home, project string) (map[string]bool, error) {
	known := map[string]bool{}
	doc, err := h.DB.GetDoc(context.Background(), FingerprintsKind, project)
	if errors.Is(err, db.ErrNotFound) {
		return known, nil
	}
	if err != nil {
		return nil, err
	}
	if err := doc.Decode(&known); err != nil {
		return nil, fmt.Errorf("the known fingerprints of %s are unreadable: %w", project, err)
	}
	return known, nil
}

// remember adds the fingerprints to the stored set (and to known); it merges, so two probes that each saw a new
// failure keep both.
func remember(h record.Home, project string, known map[string]bool, add map[string]string) error {
	for fp := range add {
		known[fp] = true
	}
	_, err := h.DB.UpdateDoc(context.Background(), FingerprintsKind, project, func(cur json.RawMessage, exists bool) (any, error) {
		stored := map[string]bool{}
		if exists {
			if err := json.Unmarshal(cur, &stored); err != nil {
				return nil, fmt.Errorf("the known fingerprints of %s are unreadable: %w", project, err)
			}
		}
		for fp := range add {
			stored[fp] = true
		}
		return stored, nil
	})
	return err
}

type Prober func(url string) (Probe, error)

func AdapterProber() (Prober, error) {
	path := ""
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), "t12-adapter"); fileExists(p) {
			path = p
		}
	}
	if path == "" {
		p, err := exec.LookPath("t12-adapter")
		if err != nil {
			return nil, errors.New("sre: t12-adapter is neither next to t12 nor on PATH")
		}
		path = p
	}
	return func(url string) (Probe, error) {
		out, err := exec.Command(path, "sre", "probe", "--url", url).Output()
		if err != nil {
			return Probe{}, fmt.Errorf("sre probe: %w", err)
		}
		var p Probe
		return p, json.Unmarshal(out, &p)
	}, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

type WatchSpec struct {
	Home             record.Home
	Request, Project string
	Lane             string
	Target, URL      string
	For, Every       time.Duration
	Probe            Prober
	Sleep            func(time.Duration)
	Now              func() time.Time
}

type Result struct {
	Verdict Verdict
	Report  record.Ref
	Pass    bool
}

func Watch(s WatchSpec) (Result, error) {
	if s.Sleep == nil {
		s.Sleep = time.Sleep
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	started := s.Now()
	var probes []Probe
	for {
		p, err := s.Probe(s.URL)
		if err != nil {
			return Result{}, err
		}
		if p.At.IsZero() {
			p.At = s.Now()
		}
		probes = append(probes, p)
		if s.Now().Add(s.Every).Sub(started) > s.For {
			break
		}
		s.Sleep(s.Every)
	}
	known, err := Known(s.Home, s.Project)
	if err != nil {
		return Result{}, err
	}
	v := Judge(probes, s.Every, known)
	if err := remember(s.Home, s.Project, known, v.New); err != nil {
		return Result{}, err
	}
	rep := record.RoleReport{Role: Role, Request: s.Request, Lane: s.Lane, Step: "watch", Started: started, Ended: s.Now(),
		Findings: v.Findings(s.Target)}
	rep.Did = append(rep.Did, fmt.Sprintf("Probed %s (%s) every %s for %s: %d probes, %d failed", s.Target, s.URL, s.Every, s.For, v.Probes, v.Failed))
	for _, u := range v.Unwatched {
		rep.NotDone = append(rep.NotDone, fmt.Sprintf("Unwatched from %s to %s: the factory host was off", u[0].Format(time.RFC3339), u[1].Format(time.RFC3339)))
	}
	rep.Verdict, rep.Next = record.Pass, "The next window or the schedule"
	for _, f := range rep.Findings {
		if f.Severity == record.Blocking {
			rep.Verdict, rep.Next = record.Fail, "Triage the incident"
		}
	}
	ref, err := s.Home.WriteReport(rep)
	return Result{Verdict: v, Report: ref, Pass: rep.Verdict == record.Pass}, err
}

func NothingDeployed(h record.Home, req, lane string) (record.Ref, error) {
	now := time.Now()
	return h.WriteReport(record.RoleReport{Role: Role, Request: req, Lane: lane, Step: "sre", Verdict: record.Pass, Started: now, Ended: now,
		Did:     []string{"Looked for a deployment of this lane's merge to watch"},
		NotDone: []string{"Nothing was deployed (dry-run only, decision H10), so no window was watched; `t12 sre watch` watches any URL"},
		Next:    "The release"})
}
