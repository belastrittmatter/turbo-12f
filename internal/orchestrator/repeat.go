package orchestrator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// blockFingerprint names one block: the step, the lane's tree and the blocking finding IDs. Running a step again on
// the same tree gives the same answer, so a second block with the same fingerprint is not worth another run.
func blockFingerprint(step, tree string, fs []record.Finding) string {
	ids := make([]string, 0, len(fs))
	for _, f := range fs {
		ids = append(ids, f.ID)
	}
	slices.Sort(ids)
	sum := sha256.Sum256([]byte(step + "\n" + tree + "\n" + strings.Join(slices.Compact(ids), "\n")))
	return hex.EncodeToString(sum[:8])
}

func laneTree(worktree string) string {
	if worktree == "" {
		return ""
	}
	tree, err := gitio.Run(worktree, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return ""
	}
	return tree
}

// repeatedBlocks counts the blocks of the lane in a row that carry the fingerprint, newest first.
func repeatedBlocks(events []record.Event, lane, fingerprint string) int {
	n := 0
	for _, e := range slices.Backward(events) {
		if e.Lane != lane || e.Type != record.EvRequestBlocked {
			continue
		}
		if got, _ := e.Detail["fingerprint"].(string); got != fingerprint {
			break
		}
		n++
	}
	return n
}

func fixableByEngineer(step string) bool {
	return !slices.Contains([]string{Analyze, Engineer, Policy, Merge, Release, SRE}, step)
}

// blockedStep ends a step that came back Blocked. The first block of a tree stops the request as before. The same
// block again on the same tree means running the step again cannot help: a check's findings go to the Engineer as a
// fix attempt, and anything else (or a lane out of fix attempts) pauses the lane with what has to change.
func (r *run) blockedStep(ctx *Ctx, state *lane, step string, out Outcome, queued, holding *bool) (int, error) {
	cfg := r.cfg
	id := ctx.Lane
	fingerprint := blockFingerprint(step, laneTree(ctx.Worktree), out.Findings)
	events, err := cfg.Home.Events(cfg.Request)
	if err != nil {
		return 0, err
	}
	prior := repeatedBlocks(events, id, fingerprint)
	reason := summary(out.Findings, "the step could not run")
	if prior == 0 || len(out.Findings) == 0 {
		return 0, blockedWith(cfg, id, step, reason, map[string]any{"fingerprint": fingerprint})
	}
	if fixableByEngineer(step) && state.fixes < cfg.FixAttempts {
		out.Verdict, out.FixByEngineer = record.Fail, true
		return r.handleSendBack(ctx, state, step, out, queued, holding)
	}
	why := fmt.Sprintf("%s stopped the same way %d times on the same code, so trying again won't change this. What needs to change:\n%s", step, prior+1, reason)
	if err := problem(cfg, id, step, why, reason); err != nil {
		return 0, err
	}
	return 0, errPaused
}
