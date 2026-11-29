package cloudapi

import (
	"context"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/board"
)

// The GitHub App (or the repository webhook) must subscribe to these events for the project board to follow GitHub
// while nobody has the page open: issues, issue_comment, pull_request, pull_request_review,
// pull_request_review_comment, check_suite and check_run (board.WebhookEvents). Repository permissions: Issues,
// Pull requests and Checks read, so the board can read pull requests and their status checks.

// boardWebhook applies a verified webhook event to the project board. It answers the delivery and returns true,
// except for issue_comment, which it applies and then leaves to the decision-reply handler (a comment can be both
// a pull request comment and the answer to a decision issue).
func (c *cloudRuntime) boardWebhook(ctx context.Context, w http.ResponseWriter, event string, body []byte) bool {
	if !board.HandlesEvent(event) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	res, err := c.server.BoardEvent(ctx, event, body)
	if event == "issue_comment" {
		return false
	}
	if err != nil {
		writeConfigError(w, http.StatusInternalServerError, "board: "+err.Error())
		return true
	}
	resp := map[string]any{"board": true, "imported": res.Imported, "updated": res.Updated, "moved": res.Moved, "conflicts": res.Conflicts}
	if res.Ignored != "" {
		resp["ignored"] = res.Ignored
	}
	if len(res.Notes) > 0 {
		resp["notes"] = res.Notes
	}
	if len(res.Warnings) > 0 {
		resp["warnings"] = res.Warnings
	}
	writeJSONResponse(w, http.StatusOK, resp)
	return true
}
