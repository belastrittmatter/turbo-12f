package ui

import (
	"net/http"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

type notificationItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Request string `json:"request"`
	Title   string `json:"title"`
	What    string `json:"what"`
	Read    bool   `json:"read"`
	// A team access request carries who asks, for which team and the check code to compare with them.
	Team  string `json:"team,omitempty"`
	Email string `json:"email,omitempty"`
	Code  string `json:"code,omitempty"`
}

func inboxNotificationID(request, what string) string {
	return "inbox:" + request + ":" + what
}

func testingNotificationID(request string) string {
	return "testing:" + request
}

func teamRequestNotificationID(slug, email, code string) string {
	return "team-request:" + slug + ":" + email + ":" + code
}

// teamAsks are the requests for team access the viewer may answer, as notifications: the check code is part of
// the id, so a request asked for again is new news again.
func teamAsks(st access.State, u access.User, read access.NotificationState) []notificationItem {
	var out []notificationItem
	for _, r := range st.RequestsToAnswer(u) {
		id := teamRequestNotificationID(r.Slug, r.Email, r.Code)
		if read.Dismissed[id] > 0 {
			continue
		}
		out = append(out, notificationItem{
			ID:    id,
			Kind:  "access",
			Title: r.Email + " asks to join " + st.Workspaces[r.Slug].Name,
			What:  "Check code " + r.Code,
			Read:  read.Read[id] > 0,
			Team:  r.Slug,
			Email: r.Email,
			Code:  r.Code,
		})
	}
	return out
}

func (s *Server) buildNotifications(st access.NotificationState, inbox []InboxItem, testing []string, titleByID map[string]string, asks []notificationItem) []notificationItem {
	out := make([]notificationItem, 0, len(asks)+len(inbox)+len(testing))
	out = append(out, asks...)
	for _, it := range inbox {
		id := inboxNotificationID(it.Request, it.What)
		if st.Dismissed[id] > 0 {
			continue
		}
		out = append(out, notificationItem{
			ID:      id,
			Kind:    "needs",
			Request: it.Request,
			Title:   it.Title,
			What:    it.What,
			Read:    st.Read[id] > 0,
		})
	}
	for _, reqID := range testing {
		id := testingNotificationID(reqID)
		if st.Dismissed[id] > 0 {
			continue
		}
		title := titleByID[reqID]
		if title == "" {
			title = reqID
		}
		out = append(out, notificationItem{
			ID:      id,
			Kind:    "testing",
			Request: reqID,
			Title:   title,
			What:    "Bug bash invitation",
			Read:    st.Read[id] > 0,
		})
	}
	return out
}

func (s *Server) updateNotificationState(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	action := strings.TrimSpace(r.PostFormValue("action"))
	singleID := strings.TrimSpace(r.PostFormValue("id"))
	var ids []string
	for _, raw := range r.PostForm["ids"] {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			ids = append(ids, trimmed)
		}
	}
	if singleID != "" {
		ids = append(ids, singleID)
	}
	switch action {
	case "read", "unread", "remove":
		if len(ids) == 0 {
			deny(w, http.StatusBadRequest, "notification id is required")
			return
		}
	case "read-all", "clear-all":
	default:
		deny(w, http.StatusBadRequest, "unknown notification action")
		return
	}
	now := time.Now().Unix()
	if err := s.Access.UpdateNotifications(v.User.Email, func(st *access.NotificationState) {
		switch action {
		case "read", "read-all":
			for _, id := range ids {
				st.Read[id] = now
			}
		case "unread":
			for _, id := range ids {
				delete(st.Read, id)
			}
		case "remove", "clear-all":
			for _, id := range ids {
				st.Dismissed[id] = now
				delete(st.Read, id)
			}
		}
	}); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}
