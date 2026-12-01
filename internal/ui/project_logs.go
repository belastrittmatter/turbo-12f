package ui

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	logsDefaultLimit = 50
	logsMaxLimit     = 200
	logSummaryRunes  = 200
)

type projectLogRow struct {
	Request string `json:"request"`
	Title   string `json:"title"`
	Seq     int    `json:"seq"`
	TS      int64  `json:"ts"`
	Lane    string `json:"lane,omitempty"`
	Role    string `json:"role,omitempty"`
	Step    string `json:"step,omitempty"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
}

type projectLogKind struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

type projectLogConversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

type projectLogsPage struct {
	Project       string                   `json:"project"`
	Total         int                      `json:"total"`
	Offset        int                      `json:"offset"`
	Limit         int                      `json:"limit"`
	Conversation  string                   `json:"conversation"`
	Kind          string                   `json:"kind"`
	Rows          []projectLogRow          `json:"rows"`
	Kinds         []projectLogKind         `json:"kinds"`
	Conversations []projectLogConversation `json:"conversations"`
}

func (s *Server) projectLogsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	q := r.URL.Query()
	conv := strings.TrimSpace(q.Get("conversation"))
	kind := strings.TrimSpace(q.Get("kind"))
	limit := logsDefaultLimit
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		limit = min(n, logsMaxLimit)
	}
	offset := 0
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		offset = n
	}
	if conv != "" && !pc.idsSet[conv] {
		notFound(w)
		return
	}

	titles := map[string]string{}
	convCounts := map[string]int{}
	kindCounts := map[string]int{}
	var rows []projectLogRow
	for _, id := range pc.ids {
		events, err := s.Home.Events(id)
		if err != nil {
			continue
		}
		title := id
		if st, err := s.Home.LogStatus(id); err == nil {
			title = s.title(id, st.Title)
		}
		titles[id] = title
		convCounts[id] = len(events)
		if conv != "" && id != conv {
			continue
		}
		for _, e := range events {
			kindCounts[e.Type]++
			if kind != "" && e.Type != kind {
				continue
			}
			rows = append(rows, projectLogRow{Request: id, Title: title, Seq: e.Seq, TS: int64(e.TS), Lane: e.Lane, Role: e.Role,
				Step: e.Step, Kind: e.Type, Summary: eventSummary(e)})
		}
	}
	slices.SortFunc(rows, func(a, b projectLogRow) int {
		return cmp.Or(cmp.Compare(b.TS, a.TS), strings.Compare(a.Request, b.Request), cmp.Compare(b.Seq, a.Seq))
	})
	total := len(rows)
	offset = min(offset, total)
	page := rows[offset:min(offset+limit, total)]

	kinds := make([]projectLogKind, 0, len(kindCounts))
	for _, k := range slices.Sorted(maps.Keys(kindCounts)) {
		kinds = append(kinds, projectLogKind{Kind: k, Count: kindCounts[k]})
	}
	convs := make([]projectLogConversation, 0, len(convCounts))
	for _, id := range slices.Sorted(maps.Keys(convCounts)) {
		convs = append(convs, projectLogConversation{ID: id, Title: titles[id], Count: convCounts[id]})
	}
	writeJSON(w, http.StatusOK, projectLogsPage{Project: pc.name, Total: total, Offset: offset, Limit: limit, Conversation: conv, Kind: kind,
		Rows: nonNil(page), Kinds: kinds, Conversations: convs})
}

var eventSummaryKeys = []string{"summary", "message", "text", "reason", "question", "answer", "title", "decision", "note", "what", "verdict", "name"}

// sensitiveDetailKey names the event fields the log never prints: credentials and hashes.
var sensitiveDetailKey = regexp.MustCompile(`(?i)secret|token|password|passwd|credential|api[_-]?key|auth|cookie|session|hash`)

// eventSummary is one line of what an event says: the first familiar text field of its detail,
// else its fields in name order.
func eventSummary(e record.Event) string {
	for _, key := range eventSummaryKeys {
		if text, ok := e.Detail[key].(string); ok && strings.TrimSpace(text) != "" {
			return plainLine(text, logSummaryRunes)
		}
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(e.Detail)) {
		if sensitiveDetailKey.MatchString(k) {
			continue
		}
		switch val := e.Detail[k].(type) {
		case string:
			if val != "" {
				parts = append(parts, k+"="+val)
			}
		case bool, float64, int, int64:
			parts = append(parts, fmt.Sprintf("%s=%v", k, val))
		}
	}
	return plainLine(strings.Join(parts, " · "), logSummaryRunes)
}
