package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

const (
	maxFeedbackBody = imginput.MaxPerTurn*imginput.MaxBytes + 1<<20
	feedbackPerPage = 100
)

// openFeedback gives the server a feedback store when none was set: the factory database, with the pictures in the R2
// bucket when one is configured.
func (s *Server) openFeedback() {
	if s.Feedback != nil || s.Home.DB == nil {
		return
	}
	st, err := feedbackdb.Open(func(string) string { return "" }, s.Home.DB)
	if err != nil {
		if s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: feedback storage: %v\n", err)
		}
		return
	}
	s.Feedback = st
}

// appVersion is the build the person is using: this server's commit, or the one Vercel deployed.
func (s *Server) appVersion() string {
	if c := strings.TrimSpace(s.BuildCommit); c != "" {
		return shortVersion(c)
	}
	return shortVersion(os.Getenv("VERCEL_GIT_COMMIT_SHA"))
}

func shortVersion(commit string) string {
	commit = strings.TrimSpace(commit)
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return commit
}

// samePath keeps a page path only when it is a path of this app: the Operator opens it from the triage page.
func samePath(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") || strings.ContainsAny(p, "\r\n\t") {
		return ""
	}
	return p
}

func (s *Server) postFeedback(w http.ResponseWriter, r *http.Request, v viewer) {
	name := ""
	if prof, ok, err := s.readProfile("feedback", v.User.Email); err == nil && ok {
		name = displayNameOf(prof, v.User, true)
	}
	receiveFeedback(w, r, s.Feedback, v.User.Email, name, s.appVersion(), s.Log)
}

// receiveFeedback reads one report from a signed-in person's POST and stores it in st. The offline handler
// (ChatOnly) calls it too, with a person the chat database vouched for.
func receiveFeedback(w http.ResponseWriter, r *http.Request, st *feedbackdb.Store, email, name, version string, log io.Writer) {
	if st == nil {
		deny(w, http.StatusServiceUnavailable, "feedback is not available on this factory")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFeedbackBody)
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		deny(w, http.StatusRequestEntityTooLarge, "that report is too large; send fewer or smaller pictures")
		return
	}
	var files []*multipart.FileHeader
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
		files = r.MultipartForm.File["images"]
	}
	images, err := readUploadedImages(files)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, fields{"error": err.Error(), "fields": fields{"images": err.Error()}})
		return
	}
	draft := feedbackdb.Draft{
		Key:          r.PostFormValue("key"),
		Email:        email,
		Name:         name,
		Team:         r.PostFormValue("team"),
		Page:         samePath(r.PostFormValue("page")),
		Conversation: r.PostFormValue("conversation"),
		Project:      r.PostFormValue("project"),
		Version:      version,
		Browser:      r.PostFormValue("browser"),
		Detail:       r.PostFormValue("detail"),
		WentWrong:    r.PostFormValue("wentWrong"),
		Goal:         r.PostFormValue("goal"),
		Suggestion:   r.PostFormValue("suggestion"),
	}
	if t, err := time.Parse(time.RFC3339, r.PostFormValue("clientTime")); err == nil {
		draft.ClientTime = t
	}
	it, err := st.Post(r.Context(), draft, images)
	var fe *feedbackdb.FieldError
	switch {
	case errors.As(err, &fe):
		writeJSON(w, http.StatusBadRequest, fields{"error": fe.Message, "fields": fields{fe.Field: fe.Message}})
	case errors.Is(err, feedbackdb.ErrRateLimited):
		w.Header().Set("Retry-After", strconv.Itoa(int(feedbackdb.RateWindow/time.Second)))
		deny(w, http.StatusTooManyRequests, fmt.Sprintf("you have sent %d reports in the last hour; try again later", feedbackdb.MaxPerHour))
	case err != nil:
		if log != nil {
			fmt.Fprintf(log, "t12 ui: feedback from %s: %v\n", email, err)
		}
		deny(w, http.StatusServiceUnavailable, "the report could not be saved just now; your text is still here, try again in a minute")
	default:
		okJSON(w, fields{"id": it.ID})
	}
}

type feedbackPicture struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Bytes    int    `json:"bytes"`
	URL      string `json:"url"`
}

type feedbackItem struct {
	ID           int64             `json:"id"`
	Status       string            `json:"status"`
	Email        string            `json:"email"`
	Name         string            `json:"name"`
	Team         string            `json:"team"`
	Page         string            `json:"page"`
	Conversation string            `json:"conversation"`
	Project      string            `json:"project"`
	Version      string            `json:"version"`
	Browser      string            `json:"browser"`
	Detail       string            `json:"detail"`
	ClientTime   string            `json:"clientTime"`
	At           string            `json:"at"`
	WentWrong    string            `json:"wentWrong"`
	Goal         string            `json:"goal"`
	Suggestion   string            `json:"suggestion"`
	Pictures     []feedbackPicture `json:"pictures"`
}

type feedbackCounts struct {
	New  int `json:"new"`
	Seen int `json:"seen"`
	Done int `json:"done"`
}

type feedbackListPage struct {
	Status string         `json:"status"`
	Counts feedbackCounts `json:"counts"`
	Items  []feedbackItem `json:"items"`
	More   bool           `json:"more"`
}

func feedbackView(it feedbackdb.Item) feedbackItem {
	out := feedbackItem{
		ID: it.ID, Status: it.Status, Email: it.Email, Name: it.Name, Team: it.Team, Page: it.Page, Conversation: it.Conversation,
		Project: it.Project, Version: it.Version, Browser: it.Browser, Detail: it.Detail, At: it.CreatedAt.UTC().Format(time.RFC3339),
		WentWrong: it.WentWrong, Goal: it.Goal, Suggestion: it.Suggestion, Pictures: []feedbackPicture{},
	}
	if !it.ClientTime.IsZero() {
		out.ClientTime = it.ClientTime.UTC().Format(time.RFC3339)
	}
	for n, p := range it.Pictures {
		out.Pictures = append(out.Pictures, feedbackPicture{Name: p.Name, MimeType: p.MIME, Bytes: p.Bytes, URL: fmt.Sprintf("/api/feedback/%d/images/%d", it.ID, n)})
	}
	return out
}

func (s *Server) feedbackPage(w http.ResponseWriter, r *http.Request, v viewer) {
	if s.Feedback == nil {
		deny(w, http.StatusServiceUnavailable, "feedback is not available on this factory")
		return
	}
	status := r.URL.Query().Get("status")
	if status == "all" {
		status = ""
	}
	if status != "" && !feedbackStatus(status) {
		deny(w, http.StatusBadRequest, "status is new, seen, done or all")
		return
	}
	counts, err := s.Feedback.Counts(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	items, err := s.Feedback.List(r.Context(), status, feedbackPerPage+1)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := feedbackListPage{
		Status: status, Items: []feedbackItem{}, More: len(items) > feedbackPerPage,
		Counts: feedbackCounts{New: counts[feedbackdb.StatusNew], Seen: counts[feedbackdb.StatusSeen], Done: counts[feedbackdb.StatusDone]},
	}
	if page.Status == "" {
		page.Status = "all"
	}
	for _, it := range items[:min(len(items), feedbackPerPage)] {
		page.Items = append(page.Items, feedbackView(it))
	}
	writeJSON(w, http.StatusOK, page)
}

func feedbackStatus(s string) bool {
	return s == feedbackdb.StatusNew || s == feedbackdb.StatusSeen || s == feedbackdb.StatusDone
}

func (s *Server) feedbackSetStatus(w http.ResponseWriter, r *http.Request, v viewer) {
	if s.Feedback == nil {
		deny(w, http.StatusServiceUnavailable, "feedback is not available on this factory")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w)
		return
	}
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read the form")
		return
	}
	status := r.PostFormValue("status")
	if !feedbackStatus(status) {
		deny(w, http.StatusBadRequest, "status is new, seen or done")
		return
	}
	it, err := s.Feedback.SetStatus(r.Context(), id, status, v.User.Email)
	switch {
	case errors.Is(err, db.ErrNotFound):
		notFound(w)
	case err != nil:
		s.fail(w, err)
	default:
		okJSON(w, fields{"item": feedbackView(it)})
	}
}

// feedbackImage serves a picture of a report to the person who sent it and to Operators, nobody else (a report of
// someone else answers "not found", as if it were not there).
func (s *Server) feedbackImage(w http.ResponseWriter, r *http.Request, v viewer) {
	if s.Feedback == nil {
		notFound(w)
		return
	}
	id, err1 := strconv.ParseInt(r.PathValue("id"), 10, 64)
	n, err2 := strconv.Atoi(r.PathValue("n"))
	if err1 != nil || err2 != nil {
		notFound(w)
		return
	}
	it, err := s.Feedback.Get(r.Context(), id)
	if errors.Is(err, db.ErrNotFound) || (err == nil && !v.User.Operator && !strings.EqualFold(it.Email, v.User.Email)) {
		notFound(w)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	p, data, err := s.Feedback.Picture(r.Context(), id, n)
	if errors.Is(err, db.ErrNotFound) {
		notFound(w)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	img, err := imginput.ValidateBytes(p.Name, data)
	if err != nil {
		notFound(w)
		return
	}
	w.Header().Set("Content-Type", img.MIMEType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("ETag", `"`+p.SHA+`"`)
	http.ServeContent(w, r, p.Name, time.Time{}, bytes.NewReader(img.Data))
}
