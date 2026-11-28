package release

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

type Merge struct {
	Request, Lane, Commit string
}

func MergesSince(h record.Home, repo, base, tip string) ([]Merge, error) {
	list, err := gitio.Run(repo, "rev-list", "--reverse", base+".."+tip)
	if err != nil {
		return nil, err
	}
	order := strings.Fields(list)
	ids, err := h.Requests()
	if err != nil {
		return nil, err
	}
	var out []Merge
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			return nil, err
		}
		bound := slices.ContainsFunc(events, func(e record.Event) bool {
			r, _ := e.Detail["repo"].(string)
			return e.Type == record.EvProductBound && r == repo
		})
		if !bound {
			continue
		}
		for _, e := range events {
			commit, _ := e.Detail["staging"].(string)
			if e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator" && slices.Contains(order, commit) {
				out = append(out, Merge{Request: id, Lane: e.Lane, Commit: commit})
			}
		}
	}
	slices.SortFunc(out, func(a, b Merge) int { return slices.Index(order, a.Commit) - slices.Index(order, b.Commit) })
	return out, nil
}

// LaneWorkStart is staging as it stood just before the first lane merge after base, or base when no lane merged since.
// Commits between base and it reached staging outside any lane: the bootstrap, spec commits, an Operator's setup fixes.
func LaneWorkStart(h record.Home, repo, base, tip string) (string, error) {
	merges, err := MergesSince(h, repo, base, tip)
	if err != nil || len(merges) == 0 {
		return base, err
	}
	first := merges[0]
	events, err := h.Events(first.Request)
	if err != nil {
		return "", err
	}
	for _, e := range events {
		commit, _ := e.Detail["commit"].(string)
		previous, _ := e.Detail["previous"].(string)
		if e.Type != record.EvMerged || e.Lane != first.Lane || commit != first.Commit || previous == "" {
			continue
		}
		if _, err := gitio.Run(repo, "merge-base", "--is-ancestor", base, previous); err != nil {
			return base, nil
		}
		return previous, nil
	}
	return base, nil
}

// LaneJudged returns path at tip when it is unchanged since the last lane merge after base, whose QC judged it.
func LaneJudged(h record.Home, repo, base, tip, path string) (string, bool, error) {
	merges, err := MergesSince(h, repo, base, tip)
	if err != nil || len(merges) == 0 {
		return "", false, err
	}
	judged, err := gitio.Exec.FileAt(repo, merges[len(merges)-1].Commit, path)
	if err != nil {
		return "", false, nil
	}
	now, err := gitio.Exec.FileAt(repo, tip, path)
	if err != nil {
		return "", false, nil
	}
	return string(now), string(now) == string(judged), nil
}

func Bisect(merges []Merge, shows func(commit string) (bool, error)) (culprit Merge, decided bool, err error) {
	if len(merges) == 0 {
		return Merge{}, false, nil
	}
	last := len(merges) - 1
	ok, err := shows(merges[last].Commit)
	if err != nil || !ok {
		return merges[last], false, err
	}
	lo, hi := 0, last
	for lo < hi {
		mid := (lo + hi) / 2
		ok, err := shows(merges[mid].Commit)
		if err != nil {
			return Merge{}, false, err
		}
		if ok {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return merges[lo], true, nil
}

var ErrNoToken = errors.New("the request's retry tokens are used up")

func AddFixLane(h record.Home, m Merge, p served.Proof, finding string, tokensPerTask int) (string, error) {
	events, err := h.Events(m.Request)
	if err != nil {
		return "", err
	}
	var culprit map[string]any
	topLevel, spent, parts := 0, 0, 0
	for _, e := range events {
		switch {
		case e.Type == orchestrator.EvTaskAdded:
			if parent, _ := e.Detail["parent"].(string); parent == "" {
				topLevel++
			}
			if e.Lane == m.Lane {
				culprit = e.Detail
			}
			if parent, _ := e.Detail["parent"].(string); parent == m.Lane && strings.HasPrefix(e.Lane, m.Lane+"-rf") {
				parts++
				if fixes, _ := e.Detail["fixes"].(string); fixes == p.ID && !laneMerged(events, e.Lane) {
					return "", nil
				}
			}
		case e.Type == orchestrator.EvSendBack && e.Detail["kind"] == "retry-token" && e.Detail["free"] != true:
			spent++
		}
	}
	if culprit == nil {
		return "", fmt.Errorf("request %s has no task %s", m.Request, m.Lane)
	}
	noToken := spent >= topLevel*tokensPerTask
	lane := fmt.Sprintf("%s-rf%d", m.Lane, parts+1)
	title, _ := culprit["title"].(string)
	detail := map[string]any{"id": lane, "type": culprit["type"], "severity": culprit["severity"], "title": "fix after the release: " + p.Title,
		"capabilities": culprit["capabilities"], "criteria": culprit["criteria"], "depends_on": []string{}, "parent": m.Lane, "fixes": p.ID}
	if _, err := h.Append(m.Request, record.Event{Lane: lane, Type: orchestrator.EvTaskAdded, Detail: detail}); err != nil {
		return "", err
	}
	if noToken {
		_, err := h.Append(m.Request, record.Event{Lane: lane, Step: orchestrator.Analyze, Type: record.EvProblem, Detail: map[string]any{
			"reason":   fmt.Sprintf("the release found that %q (part %s) introduced %q, and the request's retry tokens are used up", title, m.Lane, p.Title),
			"findings": "- [blocking] " + finding}})
		if err != nil {
			return "", err
		}
		return lane, ErrNoToken
	}
	resume := fmt.Sprintf("The release checks found this on staging, and replaying it on each merge showed that %q (part %s, commit %.12s) "+
		"introduced it. Fix it without undoing what that part delivers:\n%s", title, m.Lane, m.Commit, finding)
	_, err = h.Append(m.Request, record.Event{Lane: lane, Step: orchestrator.Analyze, Type: orchestrator.EvSendBack, Detail: map[string]any{
		"from": "release", "to": orchestrator.Analyze, "kind": "retry-token", "resume": resume, "hash": p.ID, "free": false}})
	return lane, err
}
