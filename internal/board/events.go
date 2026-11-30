package board

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// WebhookEvents are the GitHub webhook events the board acts on. The GitHub App (or the repository webhook) must
// subscribe to all of them for the board to follow GitHub with nobody looking at the page:
//
//	issues                       a new or edited issue arrives in Backlog (or the column of its status label when the factory
//	                             opened it); a "t12:ready" label hands it to the factory; closing it moves the card to Done
//	issue_comment                a person's comment on a pull request triggers "Addresses pull request comments"
//	pull_request                 opens, closes and merges link, move and close cards ("Closes tasks when pull requests merge")
//	pull_request_review          a review with comments triggers "Addresses pull request comments"
//	pull_request_review_comment  an inline review comment does the same
//	check_suite, check_run       a finished check triggers "Fixes failing status checks" and refreshes Confidence
var WebhookEvents = []string{"issues", "issue_comment", "pull_request", "pull_request_review", "pull_request_review_comment", "check_suite", "check_run"}

// HandlesEvent reports whether ApplyEvent acts on the named webhook event.
func HandlesEvent(event string) bool {
	for _, e := range WebhookEvents {
		if e == event {
			return true
		}
	}
	return false
}

type eventUser struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type eventPulls []struct {
	Number int `json:"number"`
}

type eventPayload struct {
	Action     string `json:"action"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Issue *struct {
		Number    int    `json:"number"`
		NodeID    string `json:"node_id"`
		Title     string `json:"title"`
		Body      string `json:"body"`
		State     string `json:"state"`
		HTMLURL   string `json:"html_url"`
		UpdatedAt string `json:"updated_at"`
		Labels    []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Assignees []struct {
			Login string `json:"login"`
		} `json:"assignees"`
		PullRequest *struct {
			HTMLURL string `json:"html_url"`
		} `json:"pull_request"`
	} `json:"issue"`
	PullRequest *struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	} `json:"pull_request"`
	Comment *struct {
		Body string    `json:"body"`
		User eventUser `json:"user"`
	} `json:"comment"`
	Review *struct {
		User eventUser `json:"user"`
	} `json:"review"`
	CheckSuite *struct {
		PullRequests eventPulls `json:"pull_requests"`
	} `json:"check_suite"`
	CheckRun *struct {
		PullRequests eventPulls `json:"pull_requests"`
	} `json:"check_run"`
}

// EventRepository reads the repository ("owner/name") a webhook payload is about, or "".
func EventRepository(body []byte) string {
	var p struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &p) != nil {
		return ""
	}
	return strings.TrimSpace(p.Repository.FullName)
}

// EventResult is what applying a webhook event did. Ignored says why nothing was done.
type EventResult struct {
	Ignored   string
	Imported  int
	Updated   int
	Moved     int
	Conflicts int
	Notes     []string
	Warnings  []string
}

var closingRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s*:?\s+(?:[\w.-]+/[\w.-]+)?#(\d+)`)

// ApplyEvent applies one GitHub webhook event to the project's board and runs the automations it triggers. It takes
// the same per-project lease as Sync, so an event never races a sync or another event on the board. A delivery
// GitHub repeats changes nothing: pulls compare GitHub's update time, and the Verify automations remember what they
// already handled.
func (s *Service) ApplyEvent(ctx context.Context, p Project, actor Actor, event string, body []byte) (EventResult, error) {
	var out EventResult
	if !HandlesEvent(event) {
		out.Ignored = "event " + event
		return out, nil
	}
	if !s.ghOn(p) {
		out.Ignored = "the project has no GitHub access"
		return out, nil
	}
	var pl eventPayload
	if err := json.Unmarshal(body, &pl); err != nil {
		return out, invalid("the webhook payload is not JSON")
	}
	if !strings.EqualFold(strings.TrimSpace(pl.Repository.FullName), p.Repository) {
		out.Ignored = "repository " + pl.Repository.FullName
		return out, nil
	}
	err := s.Store.db.WithLease(ctx, "board-sync:"+p.Name, 3*time.Minute, true, func(ctx context.Context, _ *db.Lease) error {
		var res SyncResult
		var err error
		switch event {
		case "issues":
			out.Ignored = s.eventIssue(ctx, p, actor, pl, &res)
		case "issue_comment":
			out.Ignored, err = s.eventIssueComment(ctx, p, actor, pl, &res)
		case "pull_request", "pull_request_review", "pull_request_review_comment":
			out.Ignored, err = s.eventPullRequest(ctx, p, actor, event, pl, &res)
		case "check_suite", "check_run":
			out.Ignored, err = s.eventChecks(ctx, p, actor, event, pl, &res)
		}
		out.Imported, out.Updated, out.Moved, out.Conflicts = res.Imported, res.Updated, res.Moved, res.Conflicts
		out.Notes, out.Warnings = res.Notes, res.Warnings
		return err
	})
	return out, err
}

var issueActions = map[string]bool{"opened": true, "edited": true, "closed": true, "reopened": true, "labeled": true, "unlabeled": true, "assigned": true, "unassigned": true}

func (s *Service) eventIssue(ctx context.Context, p Project, actor Actor, pl eventPayload, res *SyncResult) string {
	if pl.Issue == nil || pl.Issue.PullRequest != nil {
		return "not an issue"
	}
	if !issueActions[pl.Action] {
		return "action " + pl.Action
	}
	if !s.enabled(ctx, p, AutoListen) {
		return "the board is not listening to GitHub issues"
	}
	remote := GHIssue{Number: pl.Issue.Number, NodeID: pl.Issue.NodeID, Title: pl.Issue.Title, Body: pl.Issue.Body, State: pl.Issue.State, URL: pl.Issue.HTMLURL,
		Labels: []string{}, Assignees: []string{}}
	remote.UpdatedAt, _ = time.Parse(time.RFC3339, pl.Issue.UpdatedAt)
	if remote.UpdatedAt.IsZero() {
		remote.UpdatedAt = s.now()
	}
	for _, l := range pl.Issue.Labels {
		remote.Labels = append(remote.Labels, l.Name)
	}
	for _, a := range pl.Issue.Assignees {
		remote.Assignees = append(remote.Assignees, a.Login)
	}
	s.applyRemote(ctx, p, actor, remote, res)
	if card, err := s.Store.ByGitHub(ctx, p.Repository, remote.Number); err == nil && s.settleReady(ctx, p, actor, card, res) == collectWaiting {
		res.Notes = append(res.Notes, waitingNote(1))
	}
	return ""
}

func (s *Service) eventIssueComment(ctx context.Context, p Project, actor Actor, pl eventPayload, res *SyncResult) (string, error) {
	if pl.Issue == nil || pl.Issue.PullRequest == nil {
		return "a comment on an issue", nil
	}
	if pl.Action != "created" || pl.Comment == nil || pl.Comment.User.Type == "Bot" || strings.Contains(pl.Comment.Body, markerPrefix) {
		return "not a person's new comment", nil
	}
	return s.eventCard(ctx, p, actor, pl.Issue.Number, pl.Issue.PullRequest.HTMLURL, "", res)
}

func (s *Service) eventPullRequest(ctx context.Context, p Project, actor Actor, event string, pl eventPayload, res *SyncResult) (string, error) {
	if pl.PullRequest == nil || pl.PullRequest.Number == 0 {
		return "no pull request in the payload", nil
	}
	if event != "pull_request" && (pl.Action != "created" && pl.Action != "submitted") {
		return "action " + pl.Action, nil
	}
	if pl.Comment != nil && pl.Comment.User.Type == "Bot" || pl.Review != nil && pl.Review.User.Type == "Bot" {
		return "a bot's comment", nil
	}
	return s.eventCard(ctx, p, actor, pl.PullRequest.Number, pl.PullRequest.HTMLURL, pl.PullRequest.Body, res)
}

func (s *Service) eventChecks(ctx context.Context, p Project, actor Actor, event string, pl eventPayload, res *SyncResult) (string, error) {
	if pl.Action != "completed" {
		return "action " + pl.Action, nil
	}
	var pulls eventPulls
	switch {
	case event == "check_suite" && pl.CheckSuite != nil:
		pulls = pl.CheckSuite.PullRequests
	case event == "check_run" && pl.CheckRun != nil:
		pulls = pl.CheckRun.PullRequests
	}
	if len(pulls) == 0 {
		return "the check is not on a pull request", nil
	}
	handled := false
	for _, pr := range pulls {
		why, err := s.eventCard(ctx, p, actor, pr.Number, "", "", res)
		if err != nil {
			return "", err
		}
		handled = handled || why == ""
	}
	if !handled {
		return "no card follows these pull requests", nil
	}
	return "", nil
}

// eventCard finds the card that follows pull request number (linking it by a closing keyword in body when no card
// does yet) and lets the automations act on it.
func (s *Service) eventCard(ctx context.Context, p Project, actor Actor, number int, htmlURL, body string, res *SyncResult) (string, error) {
	issues, err := s.Store.List(ctx, p.Name)
	if err != nil {
		return "", err
	}
	var card *Issue
	for i := range issues {
		if n, ok := parsePR(issues[i].PRURL, p.Repository); ok && n == number {
			card = &issues[i]
			break
		}
	}
	if card == nil && htmlURL != "" {
		if _, ok := parsePR(htmlURL, p.Repository); ok {
			for _, m := range closingRe.FindAllStringSubmatch(body, -1) {
				var ghNumber int
				if _, err := fmt.Sscanf(m[1], "%d", &ghNumber); err != nil {
					continue
				}
				c, err := s.Store.ByGitHub(ctx, p.Repository, ghNumber)
				if err != nil || c.Column == Done || c.PRURL != "" {
					continue
				}
				if err := s.Store.SetPR(ctx, c.ID, htmlURL); err != nil {
					return "", err
				}
				c.PRURL = htmlURL
				s.audit(ctx, p, Audit{By: "webhook", Action: "pr-linked", Issue: c.ID, Number: c.Number, Detail: map[string]any{"url": htmlURL, "by": "closing keyword"}})
				card = &c
				break
			}
		}
	}
	if card == nil || card.Column == Done {
		return "no card follows this pull request", nil
	}
	st, err := s.Store.Sync(ctx, p.Name)
	if err != nil {
		return "", err
	}
	if st.RetryAfter.After(s.now()) {
		res.Warnings = append(res.Warnings, "GitHub rate limit: the card is refreshed on the next sync after "+st.RetryAfter.UTC().Format("15:04 MST")+".")
		return "", nil
	}
	gh := true
	s.reconcileCard(ctx, p, actor, *card, &gh, res)
	return "", nil
}
