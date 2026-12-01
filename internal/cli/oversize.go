package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

// oversizeFor is the over-size candidate kept for c's lane or a task it was split from, when its commit is in the
// lane's clone (fetched from origin when a new runner does not have it).
func (s *runSession) oversizeFor(c orchestrator.Ctx) (orchestrator.Oversize, bool, error) {
	lanes := []string{c.Lane}
	for parent := c.Task.Parent; parent != "" && len(lanes) < 8; {
		lanes = append(lanes, parent)
		i := slices.IndexFunc(c.Tasks, func(t strategist.Task) bool { return t.ID == parent })
		if i < 0 {
			break
		}
		parent = c.Tasks[i].Parent
	}
	events, err := s.h.Events(c.Request)
	if err != nil {
		return orchestrator.Oversize{}, false, err
	}
	o, ok := orchestrator.OversizeOf(events, lanes)
	if !ok || o.Base == "" {
		return o, false, nil
	}
	have := func() bool {
		_, err := gitio.Run(c.Worktree, "cat-file", "-e", o.Commit+"^{commit}")
		return err == nil
	}
	if !have() && o.Branch != "" {
		_, _ = gitio.Run(c.Worktree, "fetch", "-q", "origin", "+refs/heads/"+o.Branch+":refs/heads/"+o.Branch)
	}
	return o, have(), nil
}

// oversizeBrief tells the Analyzer what an over-size attempt already wrote, file by file, so a split hands that
// code to the parts instead of having it written again.
func oversizeBrief(c orchestrator.Ctx, o orchestrator.Oversize) string {
	stat, err := gitio.Run(c.Worktree, "diff", "--numstat", o.Base, o.Commit)
	if err != nil || strings.TrimSpace(stat) == "" {
		return ""
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(stat), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 {
			lines = append(lines, fmt.Sprintf("- %s (+%s, -%s)", f[2], f[0], f[1]))
		}
	}
	return "## An earlier, over-size attempt\n\nAn earlier candidate for this task (or the task it was split from) went over the diff cap. " +
		"Its code is kept, and each part's Engineer starts from the files of it the part's plan lists. Its changes by file:\n" +
		strings.Join(lines, "\n") + "\n\nSplit along these files where you can, so no part needs code another part holds."
}

// seedFromOversize puts the code an over-size attempt wrote into the lane's fresh worktree, for the files the
// lane's plan lists, so the Engineer trims and finishes it instead of writing it again. A file staging changed
// since that attempt is not overwritten: its earlier version goes to EvidenceDir/earlier for reference. It returns
// the part of the brief that says so, or "" when there was nothing to place.
func seedFromOversize(c orchestrator.Ctx, wt string, o orchestrator.Oversize, plan *analyzer.Plan) (string, error) {
	if c.Resume != "" || plan == nil {
		return "", nil
	}
	if head, err := gitio.Run(wt, "rev-parse", "HEAD"); err != nil || head != c.Base {
		return "", nil
	}
	if dirty, err := gitio.Run(wt, "status", "--porcelain", "--untracked-files=no"); err != nil || dirty != "" {
		return "", nil
	}
	changed, err := gitio.Run(wt, "diff", "--name-only", o.Base, o.Commit)
	if err != nil {
		return "", err
	}
	inAttempt := map[string]bool{}
	for p := range strings.SplitSeq(changed, "\n") {
		if p != "" {
			inAttempt[p] = true
		}
	}
	var planned []string
	for _, f := range plan.Files {
		planned = append(planned, f.Path)
	}
	for _, t := range plan.TestChanges {
		planned = append(planned, t.Path)
	}
	blob := func(rev, p string) string {
		id, _ := gitio.Run(wt, "rev-parse", "--verify", "-q", rev+":"+p)
		return id
	}
	var placed, earlier []string
	for _, p := range planned {
		if !inAttempt[p] || slices.Contains(placed, p) || slices.Contains(earlier, p) {
			continue
		}
		content, err := gitio.Exec.FileAt(wt, o.Commit, p)
		if err != nil || content == nil {
			continue // deleted by the attempt: the Engineer decides
		}
		dest, list := filepath.Join(wt, filepath.FromSlash(p)), &placed
		if blob(c.Base, p) != blob(o.Base, p) {
			if err := excludeFromGit(wt, EvidenceDir); err != nil {
				return "", err
			}
			dest, list = filepath.Join(wt, EvidenceDir, "earlier", filepath.FromSlash(p)), &earlier
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, content, 0o644); err != nil {
			return "", err
		}
		*list = append(*list, p)
	}
	if len(placed) == 0 && len(earlier) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("## Code from an earlier attempt\n\nAn earlier attempt at this work went over the diff cap; the factory kept its code.")
	if len(placed) > 0 {
		fmt.Fprintf(&b, " It is already in these files of your worktree, uncommitted:\n- %s\n\n", strings.Join(placed, "\n- "))
		b.WriteString("It may hold code that belongs to the other parts of the split (see the parallel context): keep what your part needs, " +
			"remove the rest, fix what the checks refuse, then finish. Do not write it again from scratch.")
	}
	if len(earlier) > 0 {
		fmt.Fprintf(&b, "\n\nStaging changed these files since, so their earlier versions are only for reference, in `%s/earlier/`:\n- %s",
			EvidenceDir, strings.Join(earlier, "\n- "))
	}
	return b.String(), nil
}
