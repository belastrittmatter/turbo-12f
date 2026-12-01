// Package record is the factory's request log: a request's hash-chained events, its blobs and evidence, its role
// reports and decisions, the connected projects, and the locks that keep two commands off one record. All of it
// lives in Postgres (internal/db); Home.Dir is only the scratch root for worktrees, checkouts and caches.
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

// Home is the factory's state: the database every record lives in, and Dir, a scratch root on local disk
// for what can be rebuilt (worktrees, checkouts, caches, agent scratch). Nothing durable is written under Dir.
type Home struct {
	DB          *db.Client
	Dir         string
	Preferences string
	cacheEvents bool
	logCache    bool
	snapEvery   int
}

// WithEventCache is a Home whose reads of request logs are served from the process's incremental event cache
// (eventcache.go) instead of reading the whole log each time. The web server uses it, where a page reads the same
// logs many times; a command that verifies or repairs a log reads the database directly.
func (h Home) WithEventCache() Home {
	h.cacheEvents = true
	return h
}

// WithLogCache is a Home for a process that acts on the logs, and must never act on one that is behind: the cloud
// worker and every `t12` command. It keeps what the process has read of a log (as WithEventCache does) and starts a cold
// process from the log's stored snapshot, but it asks the database for the events after the held ones on every read, so
// a read is always exactly as new as the log, at the price of one small request. It has none of the web server's
// conveniences that trade freshness for requests: no event TTL, no cached view of the live leases, no partial verify.
func (h Home) WithLogCache() Home {
	h.logCache = true
	return h
}

// cachesLogs says the Home holds the logs and the blobs its events refer to between reads.
func (h Home) cachesLogs() bool { return h.cacheEvents || h.logCache }

// eventTTL is how long the Home trusts that a log has not grown since it last looked: the web server's TTL, and none
// for a Home that must be exact.
func (h Home) eventTTL() time.Duration {
	if h.cacheEvents {
		return EventCacheTTL
	}
	return 0
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Open binds the database and the scratch root dir (absolute; created when missing).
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

// RequestStream is the event stream of a request, and RequestScope the scope of its files.
func RequestStream(req string) string { return "request:" + req }
func RequestScope(req string) string  { return "request:" + req }

// RequestDir is a scratch folder for a request's local files; durable state is in the database.
func (h Home) RequestDir(req string) string { return filepath.Join(h.Dir, "requests", req) }

// LaneDir is a scratch folder for a lane's agent sessions.
func (h Home) LaneDir(req, lane string) string {
	return filepath.Join(h.RequestDir(req), "lanes", lane)
}

// EventsStat is a cache key for a request's log: its last seq and the time of its last event (Unix ns). ok is
// false when the request does not exist.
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

// ConversationProject is the project SetProject recorded for a conversation ("" when none or unknown request).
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

// Requests lists every request id, sorted.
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

	// EvRepoNameSuggested is the repository name the factory proposed for a new project when the conversation began;
	// EvRepoNameConfirmed is the name a person chose for it. Detail["name"] holds the name; a confirmed one may also
	// carry Detail["owner"], the GitHub account (the person's own or an organisation they belong to) to create it in.
	EvRepoNameSuggested = "repo-name-suggested"
	EvRepoNameConfirmed = "repo-name-confirmed"

	// FallbackRepoName is the placeholder name for a conversation nothing could be slugged from; it is never a suggestion.
	FallbackRepoName = "new-project"
)

// legacyEvProductBound is how EvProjectBound was written before the project rename; logs are append-only and
// hash-chained, so old lines keep it and Events maps it.
const legacyEvProductBound = "product-bound"

// Genesis is the prev hash of a request log's first event.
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

// Create opens a request: its conversation row and its first event. A request that exists is refused.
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

// blobWrite is a file an event refers to; it is written to the request's scope in the same statement as the event.
type blobWrite struct {
	Path string
	Data []byte
}

// appendSpec describes one append. build runs once per attempt with the seq the event will take, so a file
// name derived from the seq is right even after a lost race; it must be pure. guard, if set, sees the log head
// before each attempt and may refuse (errStale lets the caller start over with fresh reads).
type appendSpec struct {
	req   string
	guard func(head db.EventHead) error
	build func(seq int64) (Event, []blobWrite, error)
}

var errStale = errors.New("record: the log moved")

const maxAppendAttempts = 100

// appendEvent appends to the request's hash chain. The event, its files and the conversation's last_seq are one
// statement, so a crash leaves all of them or none.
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
		// Lost a race. Retrying in the open starves under fan-in (every loser retries at once), so the writers that
		// lose take a short lease on the stream and append one at a time; the chain check still guards the insert.
		if lease == nil {
			if lease, err = h.serializeAppends(ctx, stream); err != nil {
				return Event{}, err
			}
		}
	}
}

// serializeAppends takes the lease that orders the appends to one stream, waiting for the writer that holds it.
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

// appendSQL inserts the event if (and only if) it extends the chain, then its files and the conversation's
// last_seq in the same statement. $1 stream, $2 seq, $3 prev, $4 hash, $5 line, $6 genesis, $7 file scope,
// $8..$10 file paths, sums and sizes, $11 request id.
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

// Events reads the log as the rest of the factory sees it: an event written before the project rename
// (type `product-bound`, detail key `product`) reads as `project-bound` with `project`. The log itself is never
// rewritten, so Verify checks the raw lines.
func (h Home) Events(req string) ([]Event, error) {
	events, _, err := h.readEvents(req)
	for i := range events {
		events[i] = legacyEvent(events[i])
	}
	return events, err
}

// legacyEvent maps an event written before the project rename onto the current names. It only reads: the stored
// line, and so its hash, is untouched.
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

// readEvents is the request's stored log, decoded. Without an event cache it also returns the stored rows, for Verify
// to compare the columns with the line; a Home made WithEventCache or WithLogCache serves it from the incremental
// event cache and has no rows, so Verify reads through uncachedEvents.
func (h Home) readEvents(req string) ([]Event, []db.EventRow, error) {
	if h.cachesLogs() {
		events, err := h.cachedEvents(req)
		return events, nil, err
	}
	return h.uncachedEvents(req)
}

// Verify checks the request's log: seq order, the hash chain, each line against its hash columns, and every file an
// event refers to. A Home made WithEventCache (the web server, which checks on every page) reads only what it has not
// checked yet (verifycache.go); everything else reads the whole log.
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

// checkChain checks events, which continue a verified prefix ending at prev with the event numbered first (the genesis
// hash and 1 for a whole log), and the stored rows they were read from.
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

// blobPath checks that rel names a file inside the request and returns its stored form.
func blobPath(rel string) (string, error) {
	clean := path.Clean(filepath.ToSlash(rel))
	if rel == "" || clean == "." || !filepath.IsLocal(clean) {
		return "", fmt.Errorf("blob %q leaves the request folder", rel)
	}
	return clean, nil
}

// fileSums is the sha256 of the request's files by path: every file, or only those named in paths when it is not nil.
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
		return fmt.Errorf("blob %q: not found", r.Path)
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
		return fmt.Errorf("blob %q: not found", r.Path)
	}
	if err != nil {
		return err
	}
	return checkRef(map[string]string{p: sum}, r)
}

// Blob stores data as the request's file rel; writing the same name again replaces it.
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

// Evidence stores data as the request's next evidence file and logs the event that names it, together.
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

// freshName puts the event's seq in front of a file name, so two writes of one name never collide.
func freshName(seq int64, rel string) string {
	return path.Join(path.Dir(rel), fmt.Sprintf("%04d-%s", seq, path.Base(rel)))
}

// ReadBlob returns the bytes of a ref after checking them against its hash.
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
		return nil, fmt.Errorf("blob %q: not found", r.Path)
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

// ListBlobs lists the request's file paths under prefix (a folder name such as "evidence"), sorted.
func (h Home) ListBlobs(req, prefix string) ([]string, error) {
	return h.ListFiles(RequestScope(req), prefix)
}

// RequestExists says the request was opened (it has a conversation row).
func (h Home) RequestExists(req string) bool {
	_, _, ok := h.EventsStat(req)
	return ok
}

// SetProject records which project a conversation belongs to (conversations.project), for the board, the metrics
// and the filters. An empty name changes nothing.
func (h Home) SetProject(req, project string) error {
	if project == "" {
		return nil
	}
	_, err := h.DB.ExecIdem(h.ctx(), `UPDATE conversations SET project = $2 WHERE request_id = $1 AND project <> $2`, req, project)
	return err
}
