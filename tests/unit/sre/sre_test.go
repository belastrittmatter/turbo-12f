package sre_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/sre"
)

var t0 = time.Date(2026, 11, 22, 21, 0, 0, 0, time.UTC)

func probes(every time.Duration, statuses ...int) []sre.Probe {
	var out []sre.Probe
	for i, s := range statuses {
		p := sre.Probe{At: t0.Add(time.Duration(i) * every), URL: "https://bakery.example/healthz", Status: s, MS: 80}
		if s == 0 {
			p.Error = "dial tcp 203.0.113.7:443: connect: connection refused"
		}
		out = append(out, p)
	}
	return out
}

func TestAHangingProbeIsNotAnUnwatchedGap(t *testing.T) {
	t.Parallel()
	every := 5 * time.Second
	hang := sre.Probe{At: t0, URL: "https://bakery.example/healthz", Error: "timeout", MS: 10000}
	next := sre.Probe{At: t0.Add(15 * time.Second), URL: hang.URL, Error: "timeout", MS: 10000}
	if v := sre.Judge([]sre.Probe{hang, next}, every, nil); len(v.Unwatched) != 0 {
		t.Fatalf("a 10s probe then a 5s wait is watched: %+v", v.Unwatched)
	}
}

func TestAWindowIsDownOnlyAfterThreeFailuresInARow(t *testing.T) {
	every := 30 * time.Second
	if v := sre.Judge(probes(every, 200, 503, 0, 200, 503, 200), every, nil); v.Down != nil {
		t.Errorf("two failures that recover: down at %v", v.Down)
	}
	v := sre.Judge(probes(every, 200, 503, 0, 0, 200), every, nil)
	if v.Down == nil || !v.Down.Equal(t0.Add(every)) || v.Failed != 3 {
		t.Fatalf("three in a row: %+v", v)
	}
	slow := probes(every, 200, 200)
	slow[1].MS = 2500
	slow = append(slow, sre.Probe{At: slow[1].At.Add(10 * every), URL: slow[1].URL, Status: 200, MS: 50})
	v = sre.Judge(slow, every, nil)
	fs := v.Findings("production")
	if v.Slow != 1 || len(fs) != 1 || fs[0].Severity != record.ShouldFix || len(v.Unwatched) != 1 {
		t.Fatalf("slow and a gap: %+v %+v", v, fs)
	}
}

func TestTheSameFailureHasOneFingerprint(t *testing.T) {
	a := sre.Fingerprint("GET https://bakery.example/posts/12: dial tcp 203.0.113.7:443: connect: connection refused (req 9f8e7d6c5b4a)")
	b := sre.Fingerprint("GET https://bakery.example/posts/31: dial tcp 198.51.100.2:8443: connect: connection refused (req 0a1b2c3d4e5f)")
	c := sre.Fingerprint("GET https://bakery.example/posts/12: HTTP 503")
	if a != b || a == c {
		t.Fatalf("fingerprints a=%s b=%s c=%s", a, b, c)
	}
}

func TestANewFingerprintIsAnIncidentOnceAndThenKnown(t *testing.T) {
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	watch := func() sre.Result {
		now := t0
		n := 0
		res, err := sre.Watch(sre.WatchSpec{Home: h, Request: "r-1", Product: "bakery-blog", Target: "staging", URL: "https://s.example/healthz",
			For: 2 * time.Minute, Every: 30 * time.Second,
			Probe: func(url string) (sre.Probe, error) {
				n++
				if n == 2 {
					return sre.Probe{URL: url, Status: 500}, nil
				}
				return sre.Probe{URL: url, Status: 200, MS: 40}, nil
			},
			Sleep: func(d time.Duration) { now = now.Add(d) },
			Now:   func() time.Time { return now },
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := watch()
	if first.Pass || len(first.Verdict.New) != 1 || first.Verdict.Probes != 5 {
		t.Fatalf("first window: %+v", first)
	}
	second := watch()
	if !second.Pass || len(second.Verdict.New) != 0 {
		t.Fatalf("second window, same failure: %+v", second)
	}
	reports, err := h.Reports("r-1")
	if err != nil || len(reports) != 2 || reports[0].Verdict != record.Fail || reports[1].Verdict != record.Pass {
		t.Fatalf("reports %+v %v", reports, err)
	}
}

func TestAProbeThatCannotRunStopsTheWindow(t *testing.T) {
	h, _ := record.Open(filepath.Join(t.TempDir(), "home"))
	h.Create("r-1", map[string]any{"title": "t"})
	_, err := sre.Watch(sre.WatchSpec{Home: h, Request: "r-1", Product: "p", URL: "u", For: time.Minute, Every: time.Second,
		Probe: func(string) (sre.Probe, error) { return sre.Probe{}, errors.New("t12-adapter missing") }})
	if err == nil {
		t.Fatal("a window with no probe passed")
	}
}

func TestTriageRecordsTheAgentsClassAsADecision(t *testing.T) {
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var prompt string
	var refusal string
	session := func(spec omprpc.Spec) omprpc.Outcome {
		prompt = spec.Prompt
		_, refusal, _ = spec.OnCall("triage", map[string]any{"class": "product-defect", "reason": "", "summary": "x"})
		ok, _, _ := spec.OnCall("triage", map[string]any{"class": "product-defect", "reason": "The 500s began right after the 21:00 promotion.",
			"summary": "Every post page shows an error since 21:00."})
		if !ok {
			return omprpc.Outcome{Status: "rejected"}
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	alert := record.RoleReport{Role: sre.Role, Step: "watch", Verdict: record.Fail, Started: t0, Ended: t0.Add(10 * time.Minute),
		Did:      []string{"Probed production every 30s for 10m: 20 probes, 12 failed"},
		Findings: []record.Finding{{Severity: record.Blocking, Message: "production is down: 3 failed probes in a row"}}}
	got, err := sre.Triage(sre.TriageSpec{Home: h, Request: "r-1", Report: alert, Worktree: t.TempDir(), LastDeploy: "promoted at 21:00",
		Options: readonlysession.Options{Session: session}})
	if err != nil {
		t.Fatal(err)
	}
	if refusal == "" || got.Class != sre.ProductDefect || !strings.Contains(prompt, "production is down") || !strings.Contains(prompt, "promoted at 21:00") {
		t.Fatalf("triage %+v, refusal %q, prompt has the alert: %v", got, refusal, strings.Contains(prompt, "production is down"))
	}
	ds, err := h.Decisions("r-1")
	if err != nil || len(ds) != 1 || ds[0].Kind != "sre-triage" || ds[0].Choice != sre.ProductDefect || len(ds[0].Options) != 3 || ds[0].By != "factory:sre" {
		t.Fatalf("decisions %+v %v", ds, err)
	}
}
