package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// EvidenceDir is the folder in a lane's worktree that holds the screen shots a send-back names. It is ignored by
// git (the clone's info/exclude), so nothing in it reaches the candidate.
const EvidenceDir = ".t12-evidence"

var evidenceRef = regexp.MustCompile(`evidence/[A-Za-z0-9._-]+\.(?:png|jpe?g|webp)`)

// engineerResume makes a send-back workable for an Engineer whose sandbox refuses commands (agy under an
// enterprise policy denies git and test runs): the screen shots it names are copied into the worktree, where the
// Engineer can open them, and the lane's changes against its base are listed, so it need not run git to find them.
func engineerResume(h record.Home, req, worktree, base, resume string) (string, error) {
	if strings.TrimSpace(resume) == "" {
		return resume, nil
	}
	resume, err := localEvidence(h, req, worktree, resume)
	if err != nil {
		return "", err
	}
	if base != "" {
		if stat, err := gitio.Run(worktree, "diff", "--stat", base); err == nil && strings.TrimSpace(stat) != "" {
			resume += "\n\nYour lane's changes against its base so far (`git diff --stat`), so you need not run git for them:\n```\n" +
				strings.TrimSpace(stat) + "\n```"
		}
	}
	return resume, nil
}

// localEvidence copies the screen shots text names into the worktree's EvidenceDir and points text at the copies.
func localEvidence(h record.Home, req, worktree, text string) (string, error) {
	refs := evidenceRef.FindAllString(text, -1)
	if len(refs) == 0 {
		return text, nil
	}
	if err := excludeFromGit(worktree, EvidenceDir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(worktree, EvidenceDir), 0o755); err != nil {
		return "", err
	}
	copied := map[string]bool{}
	for _, rel := range refs {
		if copied[rel] {
			continue
		}
		data, err := h.ReadFile(record.RequestScope(req), rel)
		if err != nil {
			continue // the text keeps the factory's path; the Engineer reads the finding's words instead
		}
		local := path.Join(EvidenceDir, path.Base(rel))
		if err := os.WriteFile(filepath.Join(worktree, filepath.FromSlash(local)), data, 0o644); err != nil {
			return "", err
		}
		copied[rel] = true
		text = strings.ReplaceAll(text, rel, local)
	}
	if len(copied) > 0 {
		text += fmt.Sprintf("\n\nThe screen shots named above are in `%s/` in your worktree: open them to compare before and after.", EvidenceDir)
	}
	return text, nil
}
