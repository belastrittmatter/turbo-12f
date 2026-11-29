package deslop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Input struct {
	Home         record.Home
	Request      string
	Lane         string
	Worktree     string
	Base         string
	Stack        string
	SourceGlobs  []string
	TestGlobs    []string
	Exclude      []string
	Agent        *readonlysession.Options
	TestCommands [][]string
}

type Result struct {
	Verdict        record.Verdict
	Findings       []record.Finding
	Fixed          []Hit
	Commit         string
	Report         record.Ref
	AgentRan       bool
	AgentStatus    string
	AgentDetail    string
	Proposals      []GuardrailProposal
	ProposalErrors []string
}

type Stats struct {
	Hits      int      `json:"hits"`
	Kept      int      `json:"kept"`
	Dismissed int      `json:"dismissed"`
	Requests  []string `json:"requests,omitempty"`
}

func CheckProse(path, text string) ([]Hit, error) {
	pack, err := LoadPack("typescript")
	if err != nil {
		return nil, err
	}
	return pack.CheckText(path, text), nil
}

// StatsKind is the documents kind of the per-rule counts (key ""): every update is a compare-and-swap, so two
// requests counting at once both land.
const StatsKind = "deslop-stats"

func decodeStats(raw []byte) (map[string]Stats, error) {
	out := map[string]Stats{}
	if len(raw) == 0 {
		return out, nil
	}
	if err := store.Decode(raw, &out); err != nil {
		return nil, fmt.Errorf("the deslop stats are unreadable: %w", err)
	}
	if out == nil {
		out = map[string]Stats{}
	}
	return out, nil
}

func LoadStats(h record.Home) (map[string]Stats, error) {
	doc, err := h.DB.GetDoc(context.Background(), StatsKind, "")
	if errors.Is(err, db.ErrNotFound) {
		return map[string]Stats{}, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeStats(doc.Data)
}

// updateStats applies fn to the stored stats and saves the result; if another writer got in first, fn runs again
// on the fresh stats, so fn must only change the map it is given.
func updateStats(h record.Home, fn func(map[string]Stats) error) error {
	_, err := h.DB.UpdateDoc(context.Background(), StatsKind, "", func(cur json.RawMessage, exists bool) (any, error) {
		stats, err := decodeStats(cur)
		if err != nil {
			return nil, err
		}
		return stats, fn(stats)
	})
	return err
}

func Judge(h record.Home, rule string, kept bool) error {
	return updateStats(h, func(stats map[string]Stats) error {
		s := stats[rule]
		if kept {
			s.Kept++
		} else {
			s.Dismissed++
		}
		stats[rule] = s
		return nil
	})
}

func hitID(h Hit) string {
	return "ds-" + strings.ToLower(h.Rule) + "-" + store.SHA256([]byte(h.Path + "\n" + strings.TrimSpace(h.Text) + "\n" + h.Detail))[:8]
}

func hitIDs(hits []Hit) []string {
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = hitID(h)
	}
	return ids
}

const EvCounted = "deslop-counted"

func firstTime(h record.Home, request, lane, kind string, ids []string) ([]string, error) {
	var fresh []string
	err := h.Lock("deslop-counted", func() error {
		events, err := h.Events(request)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range events {
			if e.Type != EvCounted || e.Lane != lane || e.Detail["kind"] != kind {
				continue
			}
			counted, _ := e.Detail["ids"].([]any)
			for _, id := range counted {
				if s, ok := id.(string); ok {
					seen[s] = true
				}
			}
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				fresh = append(fresh, id)
			}
		}
		if len(fresh) == 0 {
			return nil
		}
		_, err = h.Append(request, record.Event{Lane: lane, Role: "deslop", Type: EvCounted, Detail: map[string]any{"kind": kind, "ids": fresh}})
		return err
	})
	return fresh, err
}

func Proposal(r Rule, s Stats) string {
	judged := s.Kept + s.Dismissed
	switch {
	case r.Status == "advisory" && s.Hits >= 20 && judged > 0 && s.Kept*100 >= 80*judged:
		return fmt.Sprintf("%s qualifies for blocking: %d hits, %d of %d kept", r.ID, s.Hits, s.Kept, judged)
	case r.Status == "blocking" && judged >= 10 && s.Dismissed*100 > 25*judged:
		return fmt.Sprintf("%s should go back to advisory: %d of %d hits dismissed as false alarms", r.ID, s.Dismissed, judged)
	}
	return ""
}

func Run(in Input) (Result, error) {
	started := time.Now()
	pack, err := LoadPack(ResolveStack(in.Stack))
	if err != nil {
		return Result{}, err
	}
	commit, err := gitio.Run(in.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return Result{}, err
	}
	hits, added, err := check(in, pack, commit)
	if err != nil {
		return Result{}, err
	}
	res := Result{Verdict: record.Pass}
	var dropped string
	if fixable := emDashes(hits); len(fixable) > 0 {
		if res.Commit, dropped, err = fixEmDashes(in.Worktree, fixable); err != nil {
			return Result{}, err
		}
		if res.Commit != "" {
			res.Fixed = fixable
			if hits, _, err = check(in, pack, res.Commit); err != nil {
				return Result{}, err
			}
		}
	}
	rules := map[string]Rule{}
	for _, r := range pack.Rules {
		rules[r.ID] = r
	}
	effective, escapedGuards, propErrs := guardrailState(in.Home)
	for _, h := range hits {
		r := rules[h.Rule]
		sev := r.FindingSeverity()
		switch effective[h.Rule] {
		case "blocking":
			sev = record.Blocking
		case "advisory":
			sev = record.ShouldFix
		}
		tags := manifesto.FormatTags(r.Manifesto)
		label := h.Rule
		if tags != "" {
			label += "; " + tags
		}
		f := record.Finding{ID: hitID(h),
			Severity: sev, Rule: h.Rule, Path: h.Path, Line: h.Line,
			Message: fmt.Sprintf("%s:%d %s (%s): %s", h.Path, h.Line, h.Detail, label, strings.TrimSpace(h.Text))}
		res.Findings = append(res.Findings, f)
	}
	head := commit
	if res.Commit != "" {
		head = res.Commit
	}
	agent, err := agentPass(in, head, res.Findings, escapedGuards)
	if err != nil {
		return Result{}, err
	}
	res.AgentRan = agent.Ran
	res.AgentStatus = agent.Status
	res.AgentDetail = agent.Detail
	for i := range agent.Findings {
		switch effective[agent.Findings[i].Rule] {
		case "blocking":
			agent.Findings[i].Severity = record.Blocking
		case "advisory":
			agent.Findings[i].Severity = record.ShouldFix
		}
	}
	res.Findings = append(slices.DeleteFunc(res.Findings, func(f record.Finding) bool { return slices.Contains(agent.Dismissed, f.ID) }), agent.Findings...)
	for _, f := range res.Findings {
		if f.Severity == record.Blocking {
			res.Verdict = record.Fail
		}
	}
	for _, g := range escapedGuards {
		res.Findings = append(res.Findings, record.Finding{
			ID:       "ds-guardrail-" + store.SHA256([]byte(g.Rule))[:8],
			Severity: record.Note,
			Rule:     g.Rule,
			Message:  fmt.Sprintf("Active escaped-defect guardrail (%s): %s (approved by %s: %s); no automated detector exists yet, verify manually.", g.Rule, g.Propose, g.ApprovedBy, g.Why),
		})
	}

	keptHits := slices.DeleteFunc(slices.Clone(hits), func(h Hit) bool {
		return slices.Contains(agent.Dismissed, hitID(h))
	})
	var proposals []GuardrailProposal
	fresh, err := firstTime(in.Home, in.Request, in.Lane, "hit", hitIDs(keptHits))
	if err != nil {
		return Result{}, err
	}
	agentIDs := make([]string, len(agent.Findings))
	for i, f := range agent.Findings {
		agentIDs[i] = f.ID
	}
	freshAgent, err := firstTime(in.Home, in.Request, in.Lane, "agent-hit", agentIDs)
	if err != nil {
		return Result{}, err
	}
	err = updateStats(in.Home, func(stats map[string]Stats) error {
		counted := slices.Clone(res.Fixed)
		for _, h := range keptHits {
			if slices.Contains(fresh, hitID(h)) {
				counted = append(counted, h)
			}
		}
		addReq := func(s *Stats) {
			if in.Request != "" && !slices.Contains(s.Requests, in.Request) {
				s.Requests = append(s.Requests, in.Request)
			}
		}
		for _, h := range counted {
			s := stats[h.Rule]
			s.Hits++
			addReq(&s)
			stats[h.Rule] = s
		}
		for _, h := range keptHits {
			if h.Rule != "" {
				s := stats[h.Rule]
				addReq(&s)
				stats[h.Rule] = s
			}
		}
		for _, f := range agent.Findings {
			s := stats[f.Rule]
			if slices.Contains(freshAgent, f.ID) {
				s.Hits++
			}
			addReq(&s)
			stats[f.Rule] = s
		}
		var syncErrs []string
		proposals, syncErrs = syncGuardrails(in.Home, pack, stats, time.Now().UTC())
		propErrs = append(propErrs, syncErrs...)
		return nil
	})
	if err != nil {
		propErrs = append(propErrs, "save deslop stats/proposals: "+err.Error())
	}
	res.Proposals = proposals
	res.ProposalErrors = propErrs

	var log strings.Builder
	fmt.Fprintf(&log, "pack: %s v%d\ncommit: %s\nbase: %s\nadded lines: %d\nhits: %d\nagent status: %s\n\n", pack.Stack, pack.Version, commit, in.Base, added, len(hits), agent.Status)
	for _, h := range hits {
		fmt.Fprintf(&log, "%s %s:%d %s | %s\n", h.Rule, h.Path, h.Line, h.Detail, strings.TrimSpace(h.Text))
	}
	for _, g := range escapedGuards {
		fmt.Fprintf(&log, "guardrail %s: %s (%s)\n", g.Rule, g.Propose, g.Why)
	}
	ev, err := in.Home.Evidence(in.Request, in.Lane, "deslop", fmt.Sprintf("deslop-%.12s.txt", commit), []byte(log.String()))
	if err != nil {
		return Result{}, err
	}
	rep := record.RoleReport{Role: "deslop", Request: in.Request, Lane: in.Lane, Step: "deslop", Verdict: res.Verdict, Findings: res.Findings,
		Evidence: []record.Ref{ev}, Started: started, Ended: time.Now(),
		Did: []string{fmt.Sprintf("Ran the %s Deslop pack v%d (%d rules) on %d added line(s) of %.12s.", pack.Stack, pack.Version, len(pack.Rules), added, commit)},
		NotDone: []string{"The agent's own auto-fix of over-building and docs prose: it reports instead, so a person or the Engineer decides.",
			"Auto-fix of clones and dead weight: it needs judgment, so those hits stay findings."},
		Next: "Red team and Code review", Cost: agent.Cost, Context: agent.Context}
	switch {
	case !agent.Ran:
		rep.NotDone = append(rep.NotDone, "The five-minute agent pass did not run: no session was configured (Manifesto #15).")
	case agent.Status == "failed":
		rep.NotDone = append(rep.NotDone, "The five-minute agent pass failed to run ("+agent.Detail+"); its patterns went unchecked this time (Manifesto #15).")
	case agent.Status != "accepted":
		rep.NotDone = append(rep.NotDone, "The five-minute agent pass ended without an answer ("+agent.Status+"); its patterns went unchecked this time (Manifesto #15).")
	default:
		rep.Did = append(rep.Did, fmt.Sprintf("Ran the five-minute agent pass: %d judgment finding(s), %d script hit(s) dismissed.", len(agent.Findings), len(agent.Dismissed)))
	}
	if len(res.Fixed) > 0 {
		rep.Done = append(rep.Done, fmt.Sprintf("Replaced %d em dash(es) in Markdown docs in commit %.12s; only docs changed, so tests and QC static are untouched", len(res.Fixed), res.Commit))
	}
	if dropped != "" {
		rep.NotDone = append(rep.NotDone, "The em-dash auto-fix was dropped: "+dropped)
	}
	rep.Done = append(rep.Done, fmt.Sprintf("%d finding(s); advisory rules report should-fix, blocking rules block", len(res.Findings)))
	for _, g := range escapedGuards {
		rep.NotDone = append(rep.NotDone, fmt.Sprintf("Active escaped-defect guardrail (%s) has no automated script yet: %s", g.Rule, g.Propose))
	}
	for _, p := range proposals {
		rep.NotDone = append(rep.NotDone, fmt.Sprintf("Proposal for an Operator to approve (%s): %s [%s]", p.Name, p.Propose, strings.Join(p.Manifesto, ", ")))
	}
	for _, e := range propErrs {
		rep.NotDone = append(rep.NotDone, "Guardrail proposal record problem: "+e)
	}
	if res.Verdict == record.Fail {
		rep.Next = "The Engineer fixes the blocking slop, then the checks run again."
	}
	res.Report, err = in.Home.WriteReport(rep)
	return res, err
}

func check(in Input, pack Pack, commit string) ([]Hit, int, error) {
	lines, err := qc.AddedLines(in.Worktree, in.Base, commit)
	if err != nil {
		return nil, 0, err
	}
	var added []Added
	for _, l := range lines {
		if !globs.Match(l.Path, in.Exclude) {
			added = append(added, Added{Path: l.Path, Line: l.Line, Text: l.Text})
		}
	}
	listing, err := gitio.Run(in.Worktree, "ls-tree", "-r", "-z", "--name-only", commit)
	if err != nil {
		return nil, 0, err
	}
	treeScope := []string{"src/**", "test/**", "tests/**", "e2e/**", "openspec/**", "docs/**", "**/*.md", "**/*.go", "**/*.py", "**/*.rs"}
	treeScope = mergeGlobs(treeScope, in.SourceGlobs)
	treeScope = mergeGlobs(treeScope, in.TestGlobs)
	tree := map[string]string{}
	for p := range strings.SplitSeq(listing, "\x00") {
		if p == "" || globs.Match(p, in.Exclude) || !globs.Match(p, treeScope) {
			continue
		}
		raw, err := gitio.Exec.FileAt(in.Worktree, commit, p)
		if err == nil && len(raw) < 256<<10 {
			tree[p] = string(raw)
		}
	}
	return pack.CheckWith(added, tree, in.TestGlobs), len(added), nil
}

func emDashes(hits []Hit) []Hit {
	var out []Hit
	for _, h := range hits {
		if h.Detail == "an em dash" && strings.HasSuffix(h.Path, ".md") {
			out = append(out, h)
		}
	}
	return out
}

func fixEmDashes(worktree string, hits []Hit) (commit, dropped string, err error) {
	byFile := map[string][]int{}
	for _, h := range hits {
		byFile[h.Path] = append(byFile[h.Path], h.Line)
	}
	for path, lines := range byFile {
		full := filepath.Join(worktree, filepath.FromSlash(path))
		raw, err := os.ReadFile(full)
		if err != nil {
			return "", "", err
		}
		text := strings.Split(string(raw), "\n")
		for _, n := range lines {
			if n >= 1 && n <= len(text) {
				line := strings.ReplaceAll(text[n-1], " — ", ", ")
				text[n-1] = strings.ReplaceAll(line, "—", ", ")
			}
		}
		if err := os.WriteFile(full, []byte(strings.Join(text, "\n")), 0o644); err != nil {
			return "", "", err
		}
	}
	tree := gitio.Tree{Dir: worktree}
	dirty, err := tree.DirtyPaths()
	if err != nil {
		return "", "", err
	}
	for _, p := range dirty {
		if _, ok := byFile[p]; !ok || !strings.HasSuffix(p, ".md") {
			var rollbackErrs []error
			for _, path := range slices.Sorted(maps.Keys(byFile)) {
				if _, rerr := gitio.Run(worktree, "checkout", "--", path); rerr != nil {
					rollbackErrs = append(rollbackErrs, fmt.Errorf("rollback %s: %w", path, rerr))
				}
			}
			if len(rollbackErrs) > 0 {
				return "", "", errors.Join(rollbackErrs...)
			}
			return "", "a file other than the Markdown docs changed (" + p + ")", nil
		}
	}
	if len(dirty) == 0 {
		return "", "", nil
	}
	if commit, err = tree.CommitAll("deslop: commas for em dashes in the docs (DS-F20)"); err != nil {
		return "", "", err
	}
	if _, err := gitio.Run(worktree, "update-ref", "HEAD", commit); err != nil {
		return "", "", err
	}
	if _, err := gitio.Run(worktree, "reset", "-q"); err != nil {
		return "", "", err
	}
	return commit, "", nil
}
