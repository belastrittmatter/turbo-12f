package qc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const StepUICapture = "ui-capture"

func (r *run) uiCapture() error {
	index, err := os.ReadFile(filepath.Join(r.in.Worktree, filepath.FromSlash(e2e.ShotsIndex)))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var shots []e2e.Shot
	sc := bufio.NewScanner(bytes.NewReader(index))
	for sc.Scan() {
		var s e2e.Shot
		if json.Unmarshal(sc.Bytes(), &s) == nil && s.File != "" {
			shots = append(shots, s)
		}
	}
	named, err := r.namedScreens()
	if err != nil {
		return err
	}
	if len(shots) == 0 && len(named) == 0 {
		r.skip(StepUICapture, "no scenario of this lane names a screen")
		return nil
	}
	var lines []string
	var findings []record.Finding
	unstable := false
	for _, s := range shots {
		data, err := os.ReadFile(filepath.Join(r.in.Worktree, filepath.FromSlash(e2e.ShotsDir), filepath.Base(s.File)))
		if err != nil {
			findings = append(findings, record.Finding{ID: stableID("qc-ui-capture-missing", s.File), Severity: record.Blocking, Rule: "qc-ui-capture",
				Message: fmt.Sprintf("the capture hook indexed %s but wrote no file", s.File)})
			continue
		}
		if store.SHA256(data) != s.SHA256 {
			findings = append(findings, record.Finding{ID: stableID("qc-ui-capture-hash", s.File), Severity: record.Blocking, Rule: "qc-ui-capture",
				Message: fmt.Sprintf("%s does not match the hash the capture hook recorded", s.File)})
			continue
		}
		name := fmt.Sprintf("ui-%s-%s", r.tree[:12], filepath.Base(s.File))
		if r.in.Lane != "" {
			name = fmt.Sprintf("ui-%s-%s-%s", unsafeName.ReplaceAllString(r.in.Lane, "_"), r.tree[:12], filepath.Base(s.File))
		}
		ref, err := r.in.Home.Evidence(r.in.Request, r.in.Lane, "qc", name, data)
		if err != nil {
			return err
		}
		r.res.Shots = append(r.res.Shots, Shot{Shot: s, Ref: ref})
		lines = append(lines, fmt.Sprintf("%s %s %s at %s: %s (stable %t)", s.Scenario, s.Screen, s.Step, s.Viewport, ref.Path, s.Stable))
		if !s.Stable {
			unstable = true
			findings = append(findings, record.Finding{ID: stableID("qc-ui-capture-unstable", s.File), Severity: record.Blocking, Rule: "qc-ui-capture",
				Message: fmt.Sprintf("shots of %s at %s after %q were still not byte-identical after %d s: the page is not deterministic (an endless animation, a clock or random data); make it stable", s.Screen, s.Viewport, s.Step, e2e.SettleSeconds)})
		}
	}
	if len(shots) == 0 {
		findings = append(findings, record.Finding{ID: stableID("qc-ui-capture-none", strings.Join(named, ",")), Severity: record.Blocking, Rule: "qc-ui-capture",
			Message: fmt.Sprintf("the scenarios name the screens %s, but the E2E run took no shot: the factory's capture hook (%s) did not run; add %s to the step globs of playwright.config.ts",
				strings.Join(named, ", "), e2e.CapturePath, "'"+e2e.FactoryDir+"/**/*.ts'")})
	}
	ref, err := r.evidence(StepUICapture, fmt.Sprintf("step: %s\ntree: %s\nscreens named by this lane's scenarios: %s\nshots: %d\n%s\n",
		StepUICapture, r.tree, strings.Join(named, ", "), len(shots), strings.Join(lines, "\n")))
	if err != nil {
		return err
	}
	res := StepResult{Name: StepUICapture, Status: StatusPassed, Coverage: record.CoverageRan, Evidence: ref, Detail: fmt.Sprintf("%d shots of %d screens", len(r.res.Shots), len(named))}
	switch {
	case unstable:
		res.Status = StatusBlocked
	case len(findings) > 0:
		res.Status = StatusFailed
	}
	r.add(res, findings...)
	return nil
}

func (r *run) namedScreens() ([]string, error) {
	if len(r.in.Screens) == 0 {
		return nil, nil
	}
	listing, err := gitio.Run(r.in.Worktree, "ls-tree", "-r", "-z", "--name-only", r.commit, "--", e2e.Dir)
	if err != nil {
		return nil, err
	}
	var steps strings.Builder
	for p := range strings.SplitSeq(listing, "\x00") {
		if strings.HasSuffix(p, ".feature") {
			text, _ := gitio.Exec.FileAt(r.in.Worktree, r.commit, p)
			for line := range strings.SplitSeq(string(text), "\n") {
				if kw, _, ok := strings.Cut(strings.TrimSpace(line), " "); ok && (kw == "Given" || kw == "When" || kw == "Then" || kw == "And" || kw == "But") {
					steps.WriteString(strings.ToLower(line) + "\n")
				}
			}
		}
	}
	var out []string
	for _, t := range r.in.Screens {
		if strings.Contains(steps.String(), strings.ToLower(t.Term)) {
			out = append(out, t.Screen)
		}
	}
	return out, nil
}
