package ui

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// While the factory database is down or over its quota nothing in it can say who is signed in, so the chat database
// answers for the three requests a conversation needs: the session, the transcript, and a new message. It trusts only
// what the factory database confirmed in the last chatdb.GrantTTL, and nothing else works until the factory is back.

var offlineRoute = regexp.MustCompile(`^/api/[cr]/([A-Za-z0-9][A-Za-z0-9_-]*)/(conversation|answer)$`)

const maxOfflineBody = 1 << 20

type offlineChat struct {
	chat     *chatdb.Store
	feedback *feedbackdb.Store
	log      io.Writer
}

// ChatOnly serves what the chat database can serve alone, for a process that cannot reach the factory database at
// all; everything it cannot serve is a 503. With a feedback database of its own (feedback, may be nil) a signed-in
// person can still send a report: the Feedback button is how they tell us the factory is down.
func ChatOnly(chat *chatdb.Store, feedback *feedbackdb.Store, log io.Writer) http.Handler {
	off := &offlineChat{chat: chat, feedback: feedback, log: log}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !off.serve(w, r) {
			deny(w, http.StatusServiceUnavailable, "the factory's database is not reachable, so this page is unavailable until it is back")
		}
	})
}

func (o *offlineChat) serve(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && r.URL.Path == "/api/session" {
		return o.session(w, r)
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/feedback" && o.feedback.Separate() {
		return o.report(w, r)
	}
	m := offlineRoute.FindStringSubmatch(r.URL.Path)
	switch {
	case m == nil:
		return false
	case m[2] == "conversation" && r.Method == http.MethodGet:
		return o.conversation(w, r, m[1])
	case m[2] == "answer" && r.Method == http.MethodPost:
		return o.answer(w, r, m[1])
	}
	return false
}

func (o *offlineChat) grant(r *http.Request, request string) (chatdb.Grant, string, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return chatdb.Grant{}, "", false
	}
	g, ok, err := o.chat.Granted(r.Context(), chatdb.SessionKey(c.Value), request)
	if err != nil {
		fmt.Fprintf(o.log, "t12 ui: chat database: %v\n", err)
		return chatdb.Grant{}, "", false
	}
	return g, c.Value, ok
}

func (o *offlineChat) session(w http.ResponseWriter, r *http.Request) bool {
	g, cookie, ok := o.grant(r, "")
	if !ok {
		return false
	}
	writeJSON(w, http.StatusOK, signedInSession{SignedIn: true, Email: g.Email, Operator: g.Operator, ProfileReady: true, DisplayName: g.Email, CSRF: csrf(cookie)})
	return true
}

func (o *offlineChat) report(w http.ResponseWriter, r *http.Request) bool {
	g, cookie, ok := o.grant(r, "")
	if !ok {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf(cookie))) != 1 {
		deny(w, http.StatusForbidden, "this page is out of date; reload it")
		return true
	}
	receiveFeedback(w, r, o.feedback, g.Email, "", shortVersion(os.Getenv("VERCEL_GIT_COMMIT_SHA")), o.log)
	return true
}

func (o *offlineChat) conversation(w http.ResponseWriter, r *http.Request, id string) bool {
	g, _, ok := o.grant(r, id)
	if !ok {
		return false
	}
	msgs, err := o.chat.Transcript(r.Context(), id)
	if err != nil || len(msgs) == 0 {
		if err != nil {
			fmt.Fprintf(o.log, "t12 ui: chat database: transcript of %s: %v\n", id, err)
		}
		return false
	}
	page := conversationPage{
		pageBase: pageBase{ID: id, Access: accessView{Editor: g.Answer, Run: g.Answer}, Title: offlineTitle(msgs), FullTitle: offlineTitle(msgs)},
		Messages: []message{},
		Gate:     gateView{},
		Lanes:    []rollup.Lane{},
		Recent:   []rollup.EventRow{},
		Release:  releaseState{State: "none", Reasons: []string{}},
		Offline:  true,
	}
	turn := 0
	for _, m := range msgs {
		if m.Turn > 0 {
			turn = m.Turn
		} else {
			turn++
		}
		page.Messages = append(page.Messages, chatMessage(m, turn, g.Email))
	}
	writeJSON(w, http.StatusOK, page)
	return true
}

func (o *offlineChat) answer(w http.ResponseWriter, r *http.Request, id string) bool {
	g, cookie, ok := o.grant(r, id)
	if !ok {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf(cookie))) != 1 {
		deny(w, http.StatusForbidden, "this page is out of date; reload it")
		return true
	}
	if !g.Answer {
		deny(w, http.StatusForbidden, "you can read this conversation but not answer in it")
		return true
	}
	sub, err := parseTurnSubmission(w, r)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return true
	}
	if len(sub.images) > 0 {
		deny(w, http.StatusServiceUnavailable, chatPhotosNeedCopy)
		return true
	}
	text := strings.TrimSpace(sub.text)
	if sub.decide {
		text = "Decide for me."
	}
	if text == "" {
		deny(w, http.StatusConflict, "write an answer first")
		return true
	}
	if has, err := o.chat.Has(r.Context(), id); err != nil || !has {
		return false
	}
	if _, err := o.chat.Post(r.Context(), chatdb.Draft{Request: id, Writer: g.Email, Text: text}); err != nil {
		fmt.Fprintf(o.log, "t12 ui: chat database: post to %s: %v\n", id, err)
		deny(w, http.StatusServiceUnavailable, "the message could not be saved; try again in a moment")
		return true
	}
	okJSON(w, fields{"queued": true})
	return true
}

func offlineTitle(msgs []chatdb.Message) string {
	for _, m := range msgs {
		if m.From != chatdb.FromPerson {
			continue
		}
		line, _, _ := strings.Cut(strings.TrimSpace(m.Text), "\n")
		if r := []rune(line); len(r) > 80 {
			line = string(r[:80]) + "…"
		}
		return line
	}
	return "Conversation"
}

// chatMessage is how a stored message reaches the page. turn is the number to show when the factory has not
// numbered the message yet.
func chatMessage(m chatdb.Message, turn int, email string) message {
	out := message{From: m.From, Text: m.Text, Turn: turn, Took: m.Took, TS: m.At.Unix(), Delivery: string(m.Delivery)}
	out.Writer = "The factory"
	if m.From == chatdb.FromPerson {
		switch who := strings.TrimPrefix(m.Writer, "person:"); {
		case who == email:
			out.Writer = "You"
		case m.Writer != "person" && who != "":
			out.Writer = who
		default:
			out.Writer = "The person"
		}
	}
	var imgs []chatdb.Image
	if json.Unmarshal(m.Images, &imgs) == nil {
		for _, im := range imgs {
			out.Images = append(out.Images, imageView{Name: im.Name, MIMEType: im.MIMEType, Bytes: im.Bytes, URL: fmt.Sprintf("/api/c/%s/images/%s", m.Request, im.File)})
		}
	}
	var qs []rolecontext.Question
	if json.Unmarshal(m.Questions, &qs) == nil && len(qs) > 0 {
		out.Questions = qs
	}
	var as []rolecontext.GivenAnswer
	if json.Unmarshal(m.Answers, &as) == nil && len(as) > 0 {
		out.Answers = as
	}
	return out
}

type capturedResponse struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (c *capturedResponse) Header() http.Header { return c.header }
func (c *capturedResponse) WriteHeader(code int) {
	if c.code == 0 {
		c.code = code
	}
}
func (c *capturedResponse) Write(p []byte) (int, error) {
	if c.code == 0 {
		c.code = http.StatusOK
	}
	return c.body.Write(p)
}

func (c *capturedResponse) replay(w http.ResponseWriter) {
	for k, v := range c.header {
		w.Header()[k] = v
	}
	if c.code == 0 {
		c.code = http.StatusOK
	}
	w.WriteHeader(c.code)
	_, _ = w.Write(c.body.Bytes())
}

// chatFailover lets the three requests of offlineRoute fall back to the chat database when the factory's handler
// failed with a 5xx (or a 404) and the factory database does not answer a trivial query. Every other request, and every answer
// the factory gave, passes through untouched.
func (s *Server) chatFailover(next http.Handler) http.Handler {
	if s.Chat == nil {
		return next
	}
	off := &offlineChat{chat: s.Chat, log: s.Log}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isSession := r.Method == http.MethodGet && r.URL.Path == "/api/session"
		m := offlineRoute.FindStringSubmatch(r.URL.Path)
		if !isSession && m == nil {
			next.ServeHTTP(w, r)
			return
		}
		var body []byte
		if r.Method == http.MethodPost {
			if r.ContentLength < 0 || r.ContentLength > maxOfflineBody {
				next.ServeHTTP(w, r)
				return
			}
			var err error
			if body, err = io.ReadAll(r.Body); err != nil {
				deny(w, http.StatusBadRequest, "could not read submission")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		rec := &capturedResponse{header: http.Header{}}
		next.ServeHTTP(rec, r)
		// a conversation lookup that cannot reach the database reads as "no such conversation", so a 404 is probed too
		if (rec.code < http.StatusInternalServerError && rec.code != http.StatusNotFound) || !s.factoryDown() {
			rec.replay(w)
			return
		}
		if body != nil {
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		r = r.WithContext(context.WithoutCancel(r.Context()))
		if !off.serve(w, r) {
			rec.replay(w)
		}
	})
}
