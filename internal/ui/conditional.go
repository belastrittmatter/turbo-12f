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

const (
	etagKeyKind = "etag-key"
	etagBucket  = time.Minute
	archivedKey = "!archived"
)

type conditionalState struct {
	keyMu  sync.Mutex
	key    []byte
	writes atomic.Int64
	now    func() time.Time
}

type pageSpec struct {
	scopes       func(r *http.Request, v viewer) []string
	conversation func(r *http.Request) string
	local        func(s *Server, r *http.Request) string
}

const (
	scopeAccess    = "access"
	scopeGlobal    = "global"
	scopeConvs     = "convs"
	scopeApprovals = "approvals"
)

func userScopes(v viewer) []string { return []string{scopeAccess, "u:" + v.User.Email, scopeGlobal} }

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

var listPage = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return append(userScopes(v), scopeConvs, scopeApprovals) },
	local:  func(s *Server, r *http.Request) string { return s.jobsStamp(false) },
}

var approvalsSpec = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return append(userScopes(v), scopeApprovals) },
	local:  func(s *Server, r *http.Request) string { return s.jobsStamp(false) },
}

var observerSpec = pageSpec{
	scopes: listPage.scopes,
	local: func(s *Server, r *http.Request) string {
		if loop := s.observerLoop(); loop != nil {
			return fmt.Sprintf("%t|%s", loop.Active(), s.jobsStamp(false))
		}
		return s.jobsStamp(false)
	},
}

var modeSpec = pageSpec{
	scopes: func(r *http.Request, v viewer) []string { return userScopes(v) },
}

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
