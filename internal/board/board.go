package board

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type Column string

const (
	Backlog   Column = "backlog"
	Implement Column = "implement"
	Verify    Column = "verify"
	Done      Column = "done"
)

var Columns = []Column{Backlog, Implement, Verify, Done}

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

func ParseColumn(s string) (Column, bool) {
	for _, c := range Columns {
		if string(c) == strings.TrimSpace(s) {
			return c, true
		}
	}
	return "", false
}

var (
	ErrNotFound = errors.New("board: no such issue")
	ErrInvalid  = errors.New("board: invalid")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

type Project struct {
	Name       string
	Repository string
}

type GitHubLink struct {
	Repository string
	Number     int
	URL        string
	NodeID     string
	UpdatedAt  time.Time
	SyncedAt   time.Time
}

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

func (i Issue) Dirty() bool {
	return i.GitHub != nil && i.UpdatedAt.After(i.GitHub.SyncedAt)
}

const (
	AgentPrefix  = "agent:"
	GitHubPrefix = "gh:"

	ImplementAgent = AgentPrefix + "implement"
)

func GitHubLogin(assignee string) string {
	if login, ok := strings.CutPrefix(assignee, GitHubPrefix); ok {
		return login
	}
	return ""
}

const markerPrefix = "<!-- t12-board:"

func withMarker(body, id string) string {
	body = StripMarker(body)
	m := markerPrefix + id + " -->"
	if strings.TrimSpace(body) == "" {
		return m
	}
	return strings.TrimRight(body, "\n") + "\n\n" + m
}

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
