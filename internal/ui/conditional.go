package ui

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// A polled page that has not changed costs one tiny read instead of a rebuild. The page's version is the revisions of
// the scopes it reads (the changes table, kept current by triggers: migration 0015), the person asking, the build and
// the minute. A request that names that version in If-None-Match gets 304 without the page being built.
//
// The version is a keyed hash, so a version that matches was issued by a server to this person for this page, and
// only after the page answered 200: whatever access the page checks was decided then, and anything that could change
// the decision (accounts, teams, projects, the conversation itself) is in the version. Nobody can make one up.
//
// What the scopes cannot see is bounded by the minute: a job status that comes from GitHub, a file on the disk of a
// self-hosted server, a lease that lapsed. A page is never older than a minute, except the page of a paused conversation
// (one that waited on a person for longer than its limit, see pause.go): it changes only with an event, so it keeps an hour.

const (
	etagKeyKind = "etag-key"
	etagBucket  = time.Minute
	archivedKey = "!archived"
)

// conditionalState is what the conditional pages keep between requests.
type conditionalState struct {
	keyMu sync.Mutex
	key   []byte
	// writes counts the POSTs this process has answered: whatever a POST changes in this process's own memory (a job
	// that started, the observer's mode) shows in the next version without waiting for the minute.
	writes atomic.Int64
	// now is the clock the minute is read from; tests set it.
	now func() time.Time
}

// pageSpec says what one route's answer depends on.
type pageSpec struct {
	// scopes are the change scopes the page reads.
	scopes func(r *http.Request, v viewer) []string
	// conversation is the conversation the page belongs to, or "": a finished-with (archived) one does not change
	// again, so its version does not expire.
	conversation func(r *http.Request) string
	// local is the page's state that lives in this process and no trigger sees.
	local func(s *Server, r *http.Request) string
}

// The scopes of change_scope in migration 0015.
const (
	scopeAccess    = "access"
	scopeGlobal    = "global"
	scopeConvs     = "convs"
	scopeApprovals = "approvals"
)

func userScopes(v viewer) []string { return []string{scopeAccess, "u:" + v.User.Email, scopeGlobal} }

// convPage is a page about one conversation.
var convPage = pageSpec{
	scopes: func(r *http.Request, v viewer) []string {
		return append(userScopes(v), "c:"+r.PathValue("id"))
	},
	conversation: func(r *http.Request) string { return r.PathValue("id") },
	local: func(s *Server, r *http.Request) string {
		id := r.PathValue("id")
		return s.jobsStamp(true, id, runJob(id), previewKey)
	},
}

// listPage is a page that reads every conversation (the home page, the projects, the observer).
var listPage = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return append(userScopes(v), scopeConvs, scopeApprovals) },
	local:  func(s *Server, r *http.Request) string { return s.jobsStamp(false) },
}

// approvalsSpec is the list of commands waiting for a person.
var approvalsSpec = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return append(userScopes(v), scopeApprovals) },
	local:  func(s *Server, r *http.Request) string { return s.jobsStamp(false) },
}

// observerSpec is the list page plus the observer loop, which keeps what it is doing in memory. Its setting is a
// document, so a change of it is already a change of "global"; Status would read it again, Active does not.
var observerSpec = pageSpec{
	scopes: listPage.scopes,
	local: func(s *Server, r *http.Request) string {
		if loop := s.observerLoop(); loop != nil {
			return fmt.Sprintf("%t|%s", loop.Active(), s.jobsStamp(false))
		}
		return s.jobsStamp(false)
	},
}

// modeSpec is the approval mode: one document.
var modeSpec = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return userScopes(v) },
}

// conditional serves next only when the page's version is not the one the browser holds. Failing to read the version
// serves the page unconditionally.
func (s *Server) conditional(spec pageSpec, next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		tag, ok := s.pageVersion(r, v, spec)
		if !ok {
			next(w, r, v)
			return
		}
		if matchesTag(r.Header.Values("If-None-Match"), tag) {
			setVersionHeaders(w.Header(), tag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		next(&versionWriter{ResponseWriter: w, tag: tag}, r, v)
	}
}

func setVersionHeaders(h http.Header, tag string) {
	h.Set("ETag", tag)
	h.Set("Cache-Control", "private, no-cache")
	h.Add("Vary", "Cookie")
}

// versionWriter marks the answer with its version, but only when it is a 200: an error is never kept.
type versionWriter struct {
	http.ResponseWriter
	tag   string
	wrote bool
}

func (w *versionWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		if code == http.StatusOK {
			setVersionHeaders(w.Header(), w.tag)
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *versionWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *versionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// matchesTag reports whether any of the If-None-Match values names tag.
func matchesTag(values []string, tag string) bool {
	for _, v := range values {
		for _, t := range strings.Split(v, ",") {
			if strings.TrimPrefix(strings.TrimSpace(t), "W/") == tag {
				return true
			}
		}
	}
	return false
}

// pageVersion is the page's version as an ETag. It reads the database once, for the revisions.
func (s *Server) pageVersion(r *http.Request, v viewer, spec pageSpec) (string, bool) {
	key, err := s.etagKey()
	if err != nil {
		return "", false
	}
	scopes := spec.scopes(r, v)
	conv := ""
	if spec.conversation != nil {
		conv = spec.conversation(r)
	}
	revs, archived, err := s.changeRevs(r, scopes, conv)
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, key)
	field := func(parts ...any) {
		fmt.Fprintln(mac, parts...)
	}
	field(s.BuildCommit)
	field(v.User.Email)
	field(r.URL.Path)
	field(r.URL.RawQuery)
	for i, sc := range scopes {
		field(sc, revs[i])
	}
	if spec.local != nil {
		field(spec.local(s, r))
	}
	field(s.cond.writes.Load())
	if !archived {
		bucket := etagBucket
		if _, paused := s.waits.paused.Load(conv); paused {
			bucket = pausedPageBucket
		}
		field(s.clock().Unix() / int64(bucket/time.Second))
	}
	return `"` + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16]) + `"`, true
}

// changeRevs reads the revision of each scope (0 for one nothing has changed yet) and whether conversation conv is
// archived, in one query that returns a row per scope.
func (s *Server) changeRevs(r *http.Request, scopes []string, conv string) (revs []int64, archived bool, err error) {
	res, err := s.Home.DB.Query(r.Context(), `
SELECT scope, rev FROM changes WHERE scope = ANY($1::text[])
UNION ALL
SELECT '`+archivedKey+`', 1 FROM conversations WHERE request_id = $2 AND archived`, db.TextArray(scopes), conv)
	if err != nil {
		return nil, false, err
	}
	byScope := make(map[string]int64, res.Len())
	if err := res.Each(func(row db.Row) error {
		var scope string
		var rev int64
		if err := row.Scan(&scope, &rev); err != nil {
			return err
		}
		byScope[scope] = rev
		return nil
	}); err != nil {
		return nil, false, err
	}
	revs = make([]int64, len(scopes))
	for i, sc := range scopes {
		revs[i] = byScope[sc]
	}
	_, archived = byScope[archivedKey]
	return revs, archived, nil
}

// etagKey is the secret the versions are signed with. It is a document, so every instance of the factory shares it;
// the first instance to need it makes it.
func (s *Server) etagKey() ([]byte, error) {
	s.cond.keyMu.Lock()
	defer s.cond.keyMu.Unlock()
	if s.cond.key != nil {
		return s.cond.key, nil
	}
	ctx := s.ctx()
	doc, err := s.Home.DB.GetDoc(ctx, etagKeyKind, "")
	if errors.Is(err, db.ErrNotFound) {
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, err
		}
		if _, err = s.Home.DB.PutDoc(ctx, etagKeyKind, "", hex.EncodeToString(raw[:]), db.Absent); err != nil && !errors.Is(err, db.ErrRevMismatch) {
			return nil, err
		}
		doc, err = s.Home.DB.GetDoc(ctx, etagKeyKind, "")
	}
	if err != nil {
		return nil, err
	}
	var key string
	if err := doc.Decode(&key); err != nil || key == "" {
		return nil, errors.New("ui: the etag key document is not a string")
	}
	s.cond.key = []byte(key)
	return s.cond.key, nil
}

// jobsStamp summarises the jobs this process runs: those under keys, or every job when there are none. withOutput
// adds how much each has printed, which a conversation page shows.
func (s *Server) jobsStamp(withOutput bool, keys ...string) string {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	one := func(key string, jb *job) uint64 {
		h := fnv.New64a()
		fmt.Fprintf(h, "%s|%t|%s|%s|%s|%d|%d|%v|%v", key, jb.running, jb.failed, jb.note, jb.kind, jb.pid, jb.startedAt, jb.paused, jb.stopped)
		if withOutput && jb.live != nil {
			jb.live.mu.Lock()
			fmt.Fprintf(h, "|%d", jb.live.seq)
			jb.live.mu.Unlock()
		}
		return h.Sum64()
	}
	// The jobs are summed, not chained: a map has no order.
	var sum uint64
	if len(keys) == 0 {
		for key, jb := range s.jobs.byID {
			sum += one(key, jb)
		}
		return fmt.Sprintf("%d/%d", len(s.jobs.byID), sum)
	}
	for _, key := range keys {
		if jb := s.jobs.byID[key]; jb != nil {
			sum += one(key, jb)
		}
	}
	return fmt.Sprint(sum)
}
