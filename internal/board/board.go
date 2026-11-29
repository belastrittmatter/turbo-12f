// Package board is the per-project board: issues in four columns (Backlog, Implement, Verify, Done), kept in
// Postgres (board_issues, board_sync) and synced both ways with the project's GitHub issues.
//
// The package owns the board's rules: where a card sits, what moves it, which automations run when it moves,
// how a card's Confidence is derived from real signals, and how GitHub and the board settle a disagreement.
// What it needs from outside is behind two seams: GitHub (the issues and pull requests of one repository) and
// Factory (starting and steering the conversation that works on a card). Both are interfaces so the tests
// drive them with stubs and the UI wires the real ones.
package board

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Column is one of the four board columns.
type Column string

const (
	Backlog   Column = "backlog"
	Implement Column = "implement"
	Verify    Column = "verify"
	Done      Column = "done"
)

// Columns is the board's columns, left to right.
var Columns = []Column{Backlog, Implement, Verify, Done}

// Name is the column's heading.
func (c Column) Name() string {
	switch c {
	case Backlog:
		return "Backlog"
	case Implement:
		return "Implement"
	case Verify:
		return "Verify"
	case Done:
		return "Done"
	}
	return string(c)
}

// ParseColumn reads a column id.
func ParseColumn(s string) (Column, bool) {
	for _, c := range Columns {
		if string(c) == strings.TrimSpace(s) {
			return c, true
		}
	}
	return "", false
}

// Errors the API maps onto HTTP statuses.
var (
	ErrNotFound = errors.New("board: no such issue")
	ErrInvalid  = errors.New("board: invalid")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Project names the project a board belongs to and the GitHub repository ("owner/name") its issues live in.
// Repository is empty for a project that is not on GitHub: the board then works without a sync.
type Project struct {
	Name       string
	Repository string
}

// GitHubLink ties an issue to its GitHub twin.
type GitHubLink struct {
	Repository string
	Number     int
	URL        string
	NodeID     string
	UpdatedAt  time.Time
	SyncedAt   time.Time
}

// Issue is one card.
type Issue struct {
	ID         string
	Project    string
	Number     int
	Title      string
	Body       string
	Column     Column
	Position   float64
	Confidence int
	Assignee   string
	Labels     []string
	RequestID  string
	PRURL      string
	CreatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ClosedAt   *time.Time
	GitHub     *GitHubLink
	SyncError  string
}

// Dirty reports whether the card holds a local change GitHub has not seen yet.
func (i Issue) Dirty() bool {
	return i.GitHub != nil && i.UpdatedAt.After(i.GitHub.SyncedAt)
}

// Assignees are written as "<kind>:<id>" for an agent and "gh:<login>" for a GitHub account; anything else is
// a person's email.
const (
	AgentPrefix  = "agent:"
	GitHubPrefix = "gh:"

	// ImplementAgent is the assignee a card takes when the Implement agent picks it up.
	ImplementAgent = AgentPrefix + "implement"
)

// GitHubLogin is the GitHub account an assignee names, or "".
func GitHubLogin(assignee string) string {
	if login, ok := strings.CutPrefix(assignee, GitHubPrefix); ok {
		return login
	}
	return ""
}

// marker is the hidden comment that ties a GitHub issue body to a card: when a create reaches GitHub but its
// answer is lost, the next sync finds the issue by its marker instead of importing a duplicate.
const markerPrefix = "<!-- t12-board:"

func withMarker(body, id string) string {
	body = StripMarker(body)
	m := markerPrefix + id + " -->"
	if strings.TrimSpace(body) == "" {
		return m
	}
	return strings.TrimRight(body, "\n") + "\n\n" + m
}

// StripMarker removes the card marker from an issue body, returning the body a person wrote.
func StripMarker(body string) string {
	body, _ = splitMarker(body)
	return body
}

func markerID(body string) string {
	_, id := splitMarker(body)
	return id
}

func splitMarker(body string) (clean, id string) {
	i := strings.LastIndex(body, markerPrefix)
	if i < 0 {
		return body, ""
	}
	rest := body[i+len(markerPrefix):]
	end := strings.Index(rest, "-->")
	if end < 0 {
		return body, ""
	}
	return strings.TrimRight(body[:i], " \n\r\t"), strings.TrimSpace(rest[:end])
}
