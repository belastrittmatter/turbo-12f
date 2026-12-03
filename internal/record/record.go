package record

import (
	"cmp"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Home struct {
	DB          *db.Client
	Dir         string
	Preferences string
	cacheEvents bool
	logCache    bool
	snapEvery   int
}

func (h Home) WithEventCache() Home {
	h.cacheEvents = true
	return h
}

func (h Home) WithLogCache() Home {
	h.logCache = true
	return h
}

func (h Home) cachesLogs() bool { return h.cacheEvents || h.logCache }

func (h Home) eventTTL() time.Duration {
	if h.cacheEvents {
		return EventCacheTTL
	}
	return 0
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func Open(c *db.Client, dir string) (Home, error) {
	if c == nil {
		return Home{}, db.ErrNoDatabaseURL
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return Home{}, fmt.Errorf("state home must be an absolute path, got %q", dir)
	}
	if err := store.MkdirPrivate(dir); err != nil {
		return Home{}, err
	}
	return Home{DB: c, Dir: dir}, nil
}

func (h Home) ctx() context.Context { return context.Background() }

func NewRequestID(now time.Time) string {
	b := make([]byte, 2)
	_, _ = crand.Read(b)
	return "r-" + now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func checkID(kind, id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("bad %s id %q", kind, id)
	}
	return nil
}

func RequestStream(req string) string { return "request:" + req }
func RequestScope(req string) string  { return "request:" + req }

func (h Home) RequestDir(req string) string { return filepath.Join(h.Dir, "requests", req) }

func (h Home) LaneDir(req, lane string) string {
	return filepath.Join(h.RequestDir(req), "lanes", lane)
}

func (h Home) EventsStat(req string) (seq, modNano int64, ok bool) {
	row, err := h.DB.QueryRow(h.ctx(), `SELECT last_seq, coalesce(extract(epoch FROM last_event_at) * 1e9, 0)::bigint FROM conversations WHERE request_id = $1`, req)
	if err != nil {
		return 0, 0, false
	}
	if row.Scan(&seq, &modNano) != nil {
		return 0, 0, false
	}
	return seq, modNano, true
}

func (h Home) ConversationProject(req string) string {
	row, err := h.DB.QueryRow(h.ctx(), `SELECT project FROM conversations WHERE request_id = $1`, req)
	if err != nil {
		return ""
	}
	var project string
	if row.Scan(&project) != nil {
		return ""
	}
	return project
}

func (h Home) Requests() ([]string, error) {
	res, err := h.DB.Query(h.ctx(), `SELECT request_id FROM conversations ORDER BY request_id`)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
}

type Event struct {
	Seq     int            `json:"seq"`
	TS      float64        `json:"ts"`
	Request string         `json:"request"`
	Lane    string         `json:"lane,omitempty"`
	Role    string         `json:"role,omitempty"`
	Step    string         `json:"step,omitempty"`
	Type    string         `json:"type"`
	Detail  map[string]any `json:"detail,omitempty"`
	Prev    string         `json:"prev"`
	Hash    string         `json:"hash"`
}

const (
	EvRequestOpened  = "request-opened"
	EvInput          = "input"
	EvQuestion       = "question"
	EvAnswer         = "answer"
	EvSpecWritten    = "spec-written"
	EvConfirmed      = "confirmed"
	EvStepStarted    = "step-started"
	EvStepDone       = "step-done"
	EvRoleReport     = "role-report"
	EvDecision       = "decision"
	EvEvidence       = "evidence"
	EvMerged         = "merged"
	EvReleasePR      = "release-pr"
	EvDelivered      = "delivered"
	EvUATResult      = "uat-result"
	EvBugReported    = "bug-reported"
	EvLaneDone       = "lane-done"
	EvProblem        = "problem"
	EvRequestBlocked = "request-blocked"
	EvProjectBound   = "project-bound"

	EvRepoNameSuggested = "repo-name-suggested"
	EvRepoNameConfirmed = "repo-name-confirmed"

	FallbackRepoName = "new-project"
)

const legacyEvProductBound = "product-bound"

func Genesis(req string) string { return store.SHA256([]byte("t12-request-genesis:" + req)) }

func eventHash(e Event) (string, error) {
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	var m map[string]any
	if err := store.Decode(raw, &m); err != nil {
		return "", err
	}
	delete(m, "hash")
	data, err := store.Canonical(m)
	return store.SHA256(data), err
}

func (h Home) Create(req string, detail map[string]any) (Event, error) {
	if err := checkID("request", req); err != nil {
		return Event{}, err
	}
	head, err := h.DB.EventHead(h.ctx(), RequestStream(req))
	if err != nil {
		return Event{}, err
	}
	if head.Seq > 0 {
		return Event{}, fmt.Errorf("request %s already exists", req)
	}
	str := func(k string) string { s, _ := detail[k].(string); return s }
	if _, err := h.DB.ExecIdem(h.ctx(), `
INSERT INTO conversations (request_id, project, team, created_by, title) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (request_id) DO NOTHING`, req, str("project"), str("team"), cmp.Or(str("created_by"), strings.TrimPrefix(str("opened_by"), "person:")), str("title")); err != nil {
		return Event{}, err
	}
	return h.appendEvent(appendSpec{req: req, build: func(int64) (Event, []blobWrite, error) {
		return Event{Type: EvRequestOpened, Detail: detail}, nil, nil
	}})
}

func (h Home) Append(req string, e Event) (Event, error) {
	if err := checkID("request", req); err != nil {
		return Event{}, err
	}
	return h.appendEvent(appendSpec{req: req, build: func(int64) (Event, []blobWrite, error) { return e, nil, nil }})
}

type blobWrite struct {
	Path string
	Data []byte
}

type appendSpec struct {
	req   string
	guard func(head db.EventHead) error
	build func(seq int64) (Event, []blobWrite, error)
}

var errStale = errors.New("record: the log moved")

const maxAppendAttempts = 100

func (h Home) appendEvent(s appendSpec) (Event, error) {
	ctx, stream, genesis := h.ctx(), RequestStream(s.req), Genesis(s.req)
	put := map[string]string{}
	var lease *db.Lease
	defer func() {
		if lease != nil {
			rel, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = lease.Release(rel)
		}
	}()
	for attempt := 0; ; attempt++ {
		head, err := h.DB.EventHead(ctx, stream)
		if err != nil {
			return Event{}, err
		}
		if s.guard != nil {
			if err := s.guard(head); err != nil {
				return Event{}, err
			}
		}
		e, writes, err := s.build(head.Seq + 1)
		if err != nil {
			return Event{}, err
		}
		if head.Seq == 0 && e.Type != EvRequestOpened {
			return Event{}, fmt.Errorf("no request %s", s.req)
		}
		prev := head.Hash
		if head.Seq == 0 {
			prev = genesis
		}
		e.Seq, e.TS, e.Request, e.Prev = int(head.Seq+1), float64(time.Now().UnixMicro())/1e6, s.req, prev
		if e.Hash, err = eventHash(e); err != nil {
			return Event{}, err
		}
		line, err := json.Marshal(e)
		if err != nil {
			return Event{}, err
		}
		var paths, sums, sizes db.TextArray
		for _, w := range writes {
			sum, ok := put[string(w.Data)]
			if !ok {
				if sum, err = h.DB.PutBlob(ctx, w.Data); err != nil {
					return Event{}, err
				}
				put[string(w.Data)] = sum
			}
			paths, sums, sizes = append(paths, w.Path), append(sums, sum), append(sizes, strconv.Itoa(len(w.Data)))
		}
		res, err := h.DB.Exec(ctx, appendSQL, stream, int64(e.Seq), prev, e.Hash, line, genesis, RequestScope(s.req), paths, sums, sizes, s.req)
		if err == nil && res.Affected > 0 {
			h.eventCache().stale(s.req)
			h.observe(s.req, e)
			return e, nil
		}
		if err != nil && !db.IsUnique(err, "") {
			return Event{}, err
		}
		if attempt+1 >= maxAppendAttempts {
			return Event{}, fmt.Errorf("append to request %s: %w after %d attempts", s.req, db.ErrChainConflict, attempt+1)
		}
		if lease == nil {
			if lease, err = h.serializeAppends(ctx, stream); err != nil {
				return Event{}, err
			}
		}
	}
}

func (h Home) serializeAppends(ctx context.Context, stream string) (*db.Lease, error) {
	owner := db.NewOwner("append")
	for {
		l, err := h.DB.AcquireLease(ctx, "append:"+stream, owner, 30*time.Second)
		if !errors.Is(err, db.ErrLeaseHeld) {
			return l, err
		}
		t := time.NewTimer(time.Duration(10+rand.IntN(30)) * time.Millisecond)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		}
	}
}

const appendSQL = `
WITH ins AS (
  INSERT INTO events (stream, seq, prev_hash, hash, line, doc)
  SELECT $1::text, $2::bigint, $3::text, $4::text, $5::bytea, convert_from($5::bytea, 'UTF8')::jsonb
  WHERE CASE WHEN $2::bigint = 1 THEN $3::text = $6::text
             ELSE EXISTS (SELECT 1 FROM events WHERE stream = $1::text AND seq = $2::bigint - 1 AND hash = $3::text) END
  RETURNING seq),
f AS (
  INSERT INTO files (scope, path, sha256, bytes)
  SELECT $7::text, t.p, t.s, t.b::bigint FROM ins, unnest($8::text[], $9::text[], $10::text[]) AS t(p, s, b)
  ON CONFLICT (scope, path) DO UPDATE SET sha256 = EXCLUDED.sha256, bytes = EXCLUDED.bytes, rev = files.rev + 1, updated_at = now()
  WHERE files.sha256 <> EXCLUDED.sha256
  RETURNING 1),
c AS (
  UPDATE conversations SET last_seq = $2::bigint, last_event_at = now()
  WHERE request_id = $11::text AND last_seq < $2::bigint AND EXISTS (SELECT 1 FROM ins)
  RETURNING 1)
SELECT seq FROM ins`

func (h Home) Events(req string) ([]Event, error) {
	events, _, err := h.readEvents(req)
	for i := range events {
		events[i] = legacyEvent(events[i])
	}
	return events, err
}

func legacyEvent(e Event) Event {
	if e.Type == legacyEvProductBound {
		e.Type = EvProjectBound
	}
	if old, ok := e.Detail["product"]; ok {
		detail := make(map[string]any, len(e.Detail))
		maps.Copy(detail, e.Detail)
		delete(detail, "product")
		if _, has := detail["project"]; !has {
			detail["project"] = old
		}
		e.Detail = detail
	}
	return e
}

func (h Home) readEvents(req string) ([]Event, []db.EventRow, error) {
	if h.cachesLogs() {
		events, err := h.cachedEvents(req)
		return events, nil, err
	}
	return h.uncachedEvents(req)
}

func (h Home) Verify(req string) []string {
	if h.cacheEvents {
		return h.verifyIncremental(req)
	}
	stamp, err := h.fileStamp(req)
	if err != nil {
		return []string{err.Error()}
	}
	events, rows, err := h.uncachedEvents(req)
	if err != nil {
		return []string{err.Error()}
	}
	if len(events) == 0 {
		return []string{"request " + req + " has no events"}
	}
	sums, err := h.fileSums(req, nil)
	if err != nil {
		return []string{err.Error()}
	}
	problems := checkChain(req, Genesis(req), 1, events, rows, sums)
	if len(problems) == 0 {
		h.snapshotAfterFullVerify(req, events, stamp, time.Now())
	}
	return problems
}

func checkChain(req, prev string, first int, events []Event, rows []db.EventRow, sums map[string]string) []string {
	var problems []string
	for i, e := range events {
		if e.Seq != first+i {
			problems = append(problems, fmt.Sprintf("event %d has seq %d", first+i, e.Seq))
		}
		if e.Request != req {
			problems = append(problems, fmt.Sprintf("event %d names request %q", e.Seq, e.Request))
		}
		if e.Prev != prev {
			problems = append(problems, fmt.Sprintf("event %d does not link to the event before it", e.Seq))
		}
		if want, _ := eventHash(e); want != e.Hash {
			problems = append(problems, fmt.Sprintf("event %d was edited (hash mismatch)", e.Seq))
		}
		if rows[i].Hash != e.Hash || rows[i].Prev != e.Prev {
			problems = append(problems, fmt.Sprintf("event %d: the stored line and its hash columns disagree", e.Seq))
		}
		prev = e.Hash
		if ref, ok := refOf(e.Detail); ok {
			if err := checkRef(sums, ref); err != nil {
				problems = append(problems, fmt.Sprintf("event %d: %v", e.Seq, err))
			}
		}
	}
	return problems
}

type Ref struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

func refOf(detail map[string]any) (Ref, bool) {
	m, ok := detail["ref"].(map[string]any)
	if !ok {
		return Ref{}, false
	}
	p, _ := m["path"].(string)
	s, _ := m["sha256"].(string)
	return Ref{Path: p, SHA256: s}, p != ""
}

func (r Ref) detail() map[string]any {
	return map[string]any{"path": r.Path, "sha256": r.SHA256, "bytes": r.Bytes}
}

func blobPath(rel string) (string, error) {
	clean := path.Clean(filepath.ToSlash(rel))
	if rel == "" || clean == "." || !filepath.IsLocal(clean) {
		return "", fmt.Errorf("blob %q leaves the request folder", rel)
	}
	return clean, nil
}

func (h Home) fileSums(req string, paths []string) (map[string]string, error) {
	q, args := `SELECT path, sha256 FROM files WHERE scope = $1`, []any{RequestScope(req)}
	if paths != nil {
		if len(paths) == 0 {
			return map[string]string{}, nil
		}
		q, args = q+` AND path = ANY($2::text[])`, append(args, db.TextArray(paths))
	}
	res, err := h.DB.Query(h.ctx(), q, args...)
	if err != nil {
		return nil, err
	}
	sums := make(map[string]string, res.Len())
	err = res.Each(func(r db.Row) error {
		var p, s string
		if err := r.Scan(&p, &s); err != nil {
			return err
		}
		sums[p] = s
		return nil
	})
	return sums, err
}

func checkRef(sums map[string]string, r Ref) error {
	p, err := blobPath(r.Path)
	if err != nil {
		return err
	}
	got, ok := sums[p]
	if !ok {
		return fmt.Errorf("blob %q: %w", r.Path, ErrNoFile)
	}
	if got != r.SHA256 {
		return fmt.Errorf("blob %q was changed", r.Path)
	}
	return nil
}

func (h Home) VerifyRef(req string, r Ref) error {
	p, err := blobPath(r.Path)
	if err != nil {
		return err
	}
	sum, err := h.FileSum(RequestScope(req), p)
	if errors.Is(err, ErrNoFile) {
		return fmt.Errorf("blob %q: %w", r.Path, err)
	}
	if err != nil {
		return err
	}
	return checkRef(map[string]string{p: sum}, r)
}

func (h Home) Blob(req, rel string, data []byte) (Ref, error) {
	p, err := blobPath(rel)
	if err != nil {
		return Ref{}, err
	}
	sum, err := h.WriteFile(RequestScope(req), p, data)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Path: p, SHA256: sum, Bytes: len(data)}, nil
}

func (h Home) Evidence(req, lane, role, name string, data []byte) (Ref, error) {
	var ref Ref
	_, err := h.appendEvent(appendSpec{req: req, build: func(seq int64) (Event, []blobWrite, error) {
		rel := freshName(seq, path.Join("evidence", name))
		ref = Ref{Path: rel, SHA256: db.BlobHash(data), Bytes: len(data)}
		return Event{Lane: lane, Role: role, Type: EvEvidence, Detail: map[string]any{"name": name, "ref": ref.detail()}},
			[]blobWrite{{rel, data}}, nil
	}})
	return ref, err
}

func freshName(seq int64, rel string) string {
	return path.Join(path.Dir(rel), fmt.Sprintf("%04d-%s", seq, path.Base(rel)))
}

func (h Home) ReadBlob(req string, r Ref) ([]byte, error) {
	p, err := blobPath(r.Path)
	if err != nil {
		return nil, err
	}
	if data, ok := h.cachedBlob(r.SHA256); ok {
		return data, nil
	}
	data, err := h.ReadFile(RequestScope(req), p)
	if errors.Is(err, ErrNoFile) {
		return nil, fmt.Errorf("blob %q: %w", r.Path, err)
	}
	if err != nil {
		return nil, err
	}
	if db.BlobHash(data) != r.SHA256 {
		return nil, fmt.Errorf("blob %q was changed", r.Path)
	}
	h.keepBlob(r.SHA256, data)
	return data, nil
}

func (h Home) ListBlobs(req, prefix string) ([]string, error) {
	return h.ListFiles(RequestScope(req), prefix)
}

func (h Home) RequestExists(req string) bool {
	_, _, ok := h.EventsStat(req)
	return ok
}

func (h Home) SetProject(req, project string) error {
	if project == "" {
		return nil
	}
	_, err := h.DB.ExecIdem(h.ctx(), `UPDATE conversations SET project = $2 WHERE request_id = $1 AND project <> $2`, req, project)
	return err
}
