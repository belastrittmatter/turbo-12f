package ui

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// draftProjectName is the temporary name of the project a new-project conversation will create, so the
// conversation has a place in the project list from its first message. It is the name a person confirmed, else
// the one suggested when the conversation began, else the draft's change id, else a slug of what the person
// first asked for (or the title when nothing was asked). A person confirms the real name when the repository is
// created; from then on the conversation belongs to that project and the draft is gone.
func draftProjectName(repoName, changeID, firstInput, title string) string {
	if n := strings.TrimSpace(repoName); n != "" {
		return n
	}
	if slugRe.MatchString(changeID) && !record.ReservedProjectNames[changeID] {
		return changeID
	}
	if strings.TrimSpace(firstInput) != "" {
		return suggestRepoSlug(firstInput)
	}
	return suggestRepoSlug(title)
}
