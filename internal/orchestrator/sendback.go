package orchestrator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func syncWorktreeIfPending(cfg Config, id string, state *lane, ctx *Ctx) error {
	if !state.syncStaging || cfg.Staging == "" {
		return nil
	}
	clean, err := gitio.Exec.IsClean(ctx.Worktree)
	if err != nil {
		return blocked(cfg, id, Engineer, "could not inspect worktree before sync: "+err.Error())
	}
	if clean {
		newBase, didSync, serr := gitio.SyncOntoStaging(ctx.Worktree, cfg.Staging)
		if serr != nil {
			return blocked(cfg, id, Engineer, "could not sync worktree onto "+cfg.Staging+": "+serr.Error())
		}
		if didSync {
			ctx.Base = newBase
		}
	}
	state.syncStaging = false
	return nil
}

func (r *run) handleSendBack(ctx *Ctx, state *lane, step string, out Outcome, queued, holding *bool) (int, error) {
	cfg, tokens := r.cfg, r.tokens
	id := ctx.Lane
	to, kind := route(cfg.Rules, step, out)
	findings := summary(out.Findings, step+" failed")
	sizeCap := isSizeCap(step, out)
	hashInput := out.Findings
	if sizeCap {
		hashInput = []record.Finding{{Rule: "diff-cap"}}
	}
	hash := rootHash(step, hashInput)
	var advice StrategistChoice
	if _, matched := cfg.Rules.Match(step, record.Blocking); cfg.Strategist != nil && !out.Conflict && !sizeCap && (!matched || state.hashes[hash] == 1) {
		c, err := cfg.Strategist(StrategistCall{Ctx: *ctx, Step: step, Findings: out.Findings, Repeat: matched})
		switch {
		case err != nil:
			advice.Reason = "the Strategist agent failed, so the default route stands: " + err.Error()
		case c.Route == strategist.ToEngineer:
			to, kind, advice = Engineer, "fix-attempt", c
		case c.Route == strategist.ToAnalyzer:
			to, kind, advice = Analyze, "retry-token", c
		default:
			advice.Reason = fmt.Sprintf("the Strategist agent chose %q, which is not a lane route, so the default route stands", c.Route)
		}
	}
	repeat := kind == "retry-token" && state.hashes[hash] == 1
	free, reason := false, ""
	switch {
	case kind == "fix-attempt":
		if state.fixes >= cfg.FixAttempts {
			reason = fmt.Sprintf("%s failed and the lane has used its %d fix attempts", step, cfg.FixAttempts)
		}
	case state.hashes[hash] >= 2:
		if sizeCap {
			reason = sizeCapRepeatReason(out.Findings)
		} else {
			reason = fmt.Sprintf("the same %s finding came back a third time: no progress", step)
		}
	case sizeCap:
		free = true
	case repeat:
		free = true
	case !tokens.take():
		reason = fmt.Sprintf("%s failed and the request's %d retry tokens are used up", step, tokens.size)
	}
	if reason != "" {
		if err := problem(cfg, id, step, reason, findings); err != nil {
			return 0, err
		}
		return 0, errPaused
	}
	var kept *Oversize
	if sizeCap && to == Analyze && ctx.Worktree != "" && ctx.Base != "" && gitio.Exec.IsRepo(ctx.Worktree) {
		if cand, _ := out.Detail["candidate"].(string); cand != "" {
			branch := OversizeBranch(cfg.Request, id)
			if _, err := gitio.Run(ctx.Worktree, "branch", "-f", branch, cand); err == nil {
				kept = &Oversize{Branch: branch, Commit: cand, Base: ctx.Base}
			}
		}
		if err := (gitio.Tree{Dir: ctx.Worktree}).ResetHard(ctx.Base); err != nil {
			return 0, blocked(cfg, id, step, "could not reset worktree after diff-cap: "+err.Error())
		}
	}
	needSync := step == Merge && to == Engineer && cfg.Staging != ""
	resume := sendBackPrompt(cfg.Staging, step, findings, out.Conflict, needSync, repeat, advice.Guidance)
	detail := map[string]any{"from": step, "to": to, "kind": kind, "resume": resume, "hash": hash, "free": free}
	if needSync {
		detail["sync_staging"] = true
	}
	if sizeCap {
		detail["size_cap"] = true
	}
	if kept != nil {
		detail["oversize_branch"], detail["oversize_commit"], detail["oversize_base"] = kept.Branch, kept.Commit, kept.Base
	}
	if advice.Reason != "" {
		detail["strategist"] = advice.Reason
	}
	if _, err := cfg.Home.Append(cfg.Request, record.Event{Lane: id, Step: to, Type: EvSendBack, Detail: detail}); err != nil {
		return 0, err
	}
	state.syncStaging = needSync
	state.sizeCap = sizeCap
	if kind == "fix-attempt" {
		state.fixes++
	}
	if kind == "retry-token" {
		state.hashes[hash]++
	}
	for _, s := range r.flow.Steps[r.flow.Index(to):] {
		delete(state.done, s)
	}
	if *queued {
		r.queue.add(-1)
		*queued = false
	}
	if *holding && to == Analyze {
		r.locks.release(id)
		*holding = false
	}
	ctx.Resume = resume
	return r.flow.Index(to) - 1, nil
}

func sizeCapRepeatReason(findings []record.Finding) string {
	for _, f := range findings {
		if f.Rule == "diff-cap" && strings.TrimSpace(f.Message) != "" {
			return "the engineer diff cap failed a third time: " + strings.TrimSpace(f.Message)
		}
	}
	return "the engineer diff cap failed a third time: raise or disable budgets.diff_cap_lines in Preferences or via `t12 config set`"
}

func sendBackPrompt(staging, step, findings string, conflict, needSync, free bool, guidance string) string {
	resume := findings
	switch {
	case conflict && needSync:
		resume = "Merge conflict with " + staging + ". The factory moved this worktree onto the latest " + staging +
			" and applied your lane's changes with conflict markers. Resolve every conflict marker while keeping both " +
			staging + "'s changes and your lane's changes, run build and tests, and finish without running git commands:\n" + resume
	case conflict:
		resume = "Merge conflict. Resolve conflict markers cleanly, run build and tests, and finish without running git commands:\n" + resume
	case step == Merge && needSync:
		resume = "Merge recheck failed on the latest " + staging + ". The factory moved this worktree onto the latest " +
			staging + " with your lane's changes applied so you can fix the combined tree. Keep both " +
			staging + "'s changes and your lane's changes, run build and tests, and finish without running git commands:\n" + resume
	case free:
		resume = "The same finding came back after a fix, so the last approach did not work. Plan a different approach from scratch:\n" + resume
	}
	if guidance != "" {
		resume += "\n\nThe Strategist's guidance: " + guidance
	}
	return resume
}

// Oversize is a candidate that went over the diff cap, kept on a branch when its lane was reset for the Analyzer
// to split. The parts of the split start from its code instead of writing it again.
type Oversize struct {
	Branch, Commit, Base string
}

// OversizeBranch is the branch an over-size candidate of lane is kept on. It sits under the lane branches
// (t12/<request>/...), so a cloud runner pushes it with them.
func OversizeBranch(req, lane string) string { return "t12/" + req + "/" + lane + "--oversize" }

// OversizeOf is the latest over-size candidate kept for any of lanes (a lane and the tasks it was split from).
func OversizeOf(events []record.Event, lanes []string) (Oversize, bool) {
	var got Oversize
	found := false
	for _, e := range events {
		if e.Type != EvSendBack || !slices.Contains(lanes, e.Lane) {
			continue
		}
		commit, _ := e.Detail["oversize_commit"].(string)
		if commit == "" {
			continue
		}
		branch, _ := e.Detail["oversize_branch"].(string)
		base, _ := e.Detail["oversize_base"].(string)
		got, found = Oversize{Branch: branch, Commit: commit, Base: base}, true
	}
	return got, found
}
