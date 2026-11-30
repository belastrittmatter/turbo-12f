package ui

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// The mock UI of a conversation: the factory's chosen template rendered as a sandboxed page, and the pins and
// comments a person leaves on it. Pins are events on the conversation; the next intake turn reads the sent ones.

type mockUICommentView = rolecontext.MockComment

func (s *Server) registerMockUIRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/mock-ui/frame", s.signedIn(s.mockUIFrame))
	mux.HandleFunc("POST "+prefix+"/mock-ui/comments", s.signedIn(s.addMockUIComment))
	mux.HandleFunc("POST "+prefix+"/mock-ui/comments/send", s.signedIn(s.sendMockUIComments))
	mux.HandleFunc("POST "+prefix+"/mock-ui/comments/{comment}/resolve", s.signedIn(s.resolveMockUIComment))
	mux.HandleFunc("POST "+prefix+"/mock-ui/comments/{comment}/delete", s.signedIn(s.deleteMockUIComment))
}

// fallbackMockSpec draws the dashboard for a conversation whose factory has not chosen a template (older
// conversations): the screens and requirements the draft already has.
func fallbackMockSpec(c rolecontext.Conversation) *rolecontext.MockUISpec {
	mv := mockUIBase(c, nil)
	if mv == nil {
		return nil
	}
	spec := &rolecontext.MockUISpec{
		Template: rolecontext.TemplateDashboard, Mood: "calm", Font: "sans", Brand: mv.Title,
		Theme: rolecontext.MockTheme{
			Background: "#f8fafc", Surface: "#ffffff", Text: "#0f172a", Muted: "#64748b",
			Primary: "#2563eb", Secondary: "#7c3aed", Accent: "#d97706",
		},
	}
	for _, sc := range mv.Screens {
		ms := rolecontext.MockScreen{ID: sc.ID, Name: sc.Name, Layout: "list", Headline: firstNonEmpty(sc.Description, mv.Summary, sc.Name)}
		for i, r := range sc.Requirements {
			if i == 8 {
				break
			}
			title := r
			if _, after, ok := strings.Cut(r, ":"); ok {
				title = strings.TrimSpace(after)
			}
			ms.Items = append(ms.Items, rolecontext.MockItem{Title: title})
		}
		spec.Screens = append(spec.Screens, ms)
	}
	return spec
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// mockSpecOf is the factory's mock, or the dashboard drawn from the draft when it has not sent one.
func mockSpecOf(c rolecontext.Conversation) (spec *rolecontext.MockUISpec, designed bool) {
	if c.MockUI != nil && len(c.MockUI.Screens) > 0 {
		return c.MockUI, true
	}
	return fallbackMockSpec(c), false
}

func (s *Server) mockUIFrame(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	c, err := rolecontext.View(s.Home, a.ID)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: mock frame of %s: %v\n", a.ID, err)
		s.writeMockNote(w, http.StatusInternalServerError, "The mock could not be read. Reload the page, or ask the factory to redraw it.")
		return
	}
	spec, _ := mockSpecOf(c)
	if spec == nil {
		s.writeMockNote(w, http.StatusNotFound, "There is no mock to show yet. It appears once the factory has drafted the plan.")
		return
	}
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		s.fail(w, err)
		return
	}
	nonce := base64.StdEncoding.EncodeToString(raw[:])
	q := r.URL.Query()
	doc := renderMockUI(*spec, q.Get("screen"), q.Get("device"), q.Get("design"), nonce, time.Now())
	s.writeMockFrame(w, doc, nonce)
}

// writeMockFrame sends the mock as its own document. It may carry inline styles and one nonced script, and nothing
// else: it runs in a sandbox without the app's origin, cannot fetch anything and cannot submit a form.
func (s *Server) writeMockFrame(w http.ResponseWriter, doc, nonce string) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'nonce-"+nonce+"'; sandbox allow-scripts; frame-ancestors 'self'; base-uri 'none'; form-action 'none'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(doc))
}

// writeMockNote answers a frame request that has no mock with a readable page: the frame shows it where the mock
// would be, instead of raw JSON or nothing.
func (s *Server) writeMockNote(w http.ResponseWriter, status int, msg string) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox; frame-ancestors 'self'; base-uri 'none'; form-action 'none'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(mockNote(msg)))
}

func (s *Server) mockEditor(w http.ResponseWriter, r *http.Request, v viewer) (reqAccess, bool) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return a, false
	}
	if !a.Editor {
		deny(w, http.StatusForbidden, "only an Editor comments on the mock UI")
		return a, false
	}
	return a, true
}

func formFloat(r *http.Request, k string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(r.PostFormValue(k)), 64)
	return f
}

func formInt(r *http.Request, k string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue(k)))
	return n
}

func (s *Server) addMockUIComment(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.mockEditor(w, r, v)
	if !ok {
		return
	}
	saved, err := rolecontext.AddMockComment(s.Home, a.ID, rolecontext.MockComment{
		Screen: r.PostFormValue("screen"), Device: r.PostFormValue("device"),
		Selector: strings.TrimSpace(r.PostFormValue("selector")), Label: r.PostFormValue("label"),
		X: formFloat(r, "x"), Y: formFloat(r, "y"), PageX: formFloat(r, "page_x"), PageY: formFloat(r, "page_y"),
		ViewW: formInt(r, "view_w"), ViewH: formInt(r, "view_h"),
		Note: r.PostFormValue("note"), By: v.User.Email,
	})
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	okJSON(w, fields{"comment": saved})
}

func (s *Server) resolveMockUIComment(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.mockEditor(w, r, v)
	if !ok {
		return
	}
	if err := rolecontext.ResolveMockComment(s.Home, a.ID, r.PathValue("comment"), r.PostFormValue("resolved") != "0"); err != nil {
		deny(w, http.StatusNotFound, err.Error())
		return
	}
	okJSON(w)
}

func (s *Server) deleteMockUIComment(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.mockEditor(w, r, v)
	if !ok {
		return
	}
	if err := rolecontext.DeleteMockComment(s.Home, a.ID, r.PathValue("comment")); err != nil {
		deny(w, http.StatusNotFound, err.Error())
		return
	}
	okJSON(w)
}

// sendMockUIComments hands the open comments to the factory: they are recorded as change requests the next intake
// turn reads, and a turn starts now so the factory redraws the mock.
func (s *Server) sendMockUIComments(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.mockEditor(w, r, v)
	if !ok {
		return
	}
	sent, err := rolecontext.SubmitMockComments(s.Home, a.ID, v.User.Email)
	if err != nil {
		deny(w, http.StatusConflict, err.Error())
		return
	}
	text := mockCommentsMessage(len(sent))
	if err := s.submitAnswer(a, v, turnSubmission{text: text}, false); err != nil {
		s.writeActionResult(w, fmt.Errorf("the comments are saved and reach the factory with your next message, but it could not start on them now: %w", err))
		return
	}
	okJSON(w, fields{"sent": len(sent)})
}

func mockCommentsMessage(n int) string {
	if n == 1 {
		return "I left 1 comment on the mock UI. Please change it and show me the new mock."
	}
	return "I left " + strconv.Itoa(n) + " comments on the mock UI. Please change it and show me the new mock."
}
