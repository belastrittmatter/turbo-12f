package workersession

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

// fileMapLimit is how many paths a session's file map names one by one; the rest are counted per folder.
const fileMapLimit = 400

// FileMap is the prompt section that lists the files of the worktree dir (tracked and new, without ignored ones), or ""
// when dir is not a git worktree. Measured on a six-part production run, 129 of 150 failed tool calls were reads of
// files that do not exist (guessed names), and most refused commands were `ls`, `find` and `git status` run only to
// learn the layout; each failed call costs a whole model turn, which re-reads the session's context.
func FileMap(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := gitio.Run(dir, "ls-files", "--cached", "--others", "--exclude-standard")
	if err != nil || out == "" {
		return ""
	}
	paths := slices.Compact(slices.Sorted(slices.Values(strings.Split(out, "\n"))))
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n## Files in this worktree\n\nThe worktree holds these %d files; a path not listed does not exist yet. "+
		"Open files by these paths: do not list folders, run `find` or `git status`, or guess a name.\n\n```\n", len(paths))
	shown := paths[:min(len(paths), fileMapLimit)]
	b.WriteString(strings.Join(shown, "\n"))
	b.WriteString("\n```\n")
	if rest := paths[len(shown):]; len(rest) > 0 {
		folders := map[string]int{}
		for _, p := range rest {
			dir, _, nested := strings.Cut(p, "/")
			if !nested {
				dir = "."
			}
			folders[dir]++
		}
		var counts []string
		for _, f := range slices.Sorted(maps.Keys(folders)) {
			counts = append(counts, fmt.Sprintf("%s/ %d", f, folders[f]))
		}
		fmt.Fprintf(&b, "\n%d more files, by folder: %s.\n", len(rest), strings.Join(counts, ", "))
	}
	return b.String()
}
