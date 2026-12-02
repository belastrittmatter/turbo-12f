package ui

import (
	"cmp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func draftProjectName(repoName, changeID, firstInput, title string) string {
	if n := strings.TrimSpace(repoName); n != "" {
		return n
	}
	if slugRe.MatchString(changeID) && !record.ReservedProjectNames[changeID] {
		return changeID
	}
	return cmp.Or(repoSlugOf(firstInput), repoSlugOf(title), record.FallbackRepoName)
}
