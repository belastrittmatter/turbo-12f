package record

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Home struct {
	Dir         string
	Preferences string
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func Open(dir string) (Home, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return Home{}, fmt.Errorf("state home must be an absolute path, got %q", dir)
	}
	if err := store.MkdirPrivate(filepath.Join(dir, "requests")); err != nil {
		return Home{}, err
	}
	return Home{Dir: dir}, nil
}

func NewRequestID(now time.Time) string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return "r-" + now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func checkID(kind, id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("bad %s id %q", kind, id)
	}
	return nil
}

func (h Home) RequestDir(req string) string { return filepath.Join(h.Dir, "requests", req) }
func (h Home) eventsPath(req string) string { return filepath.Join(h.RequestDir(req), "events.jsonl") }
func (h Home) lockPath(req string) string   { return filepath.Join(h.RequestDir(req), "events.lock") }

func (h Home) EventsStat(req string) (size, modNano int64, ok bool) {
	info, err := os.Stat(h.eventsPath(req))
	if err != nil {
		return 0, 0, false
	}
	return info.Size(), info.ModTime().UnixNano(), true
}

func (h Home) LaneDir(req, lane string) string {
	return filepath.Join(h.RequestDir(req), "lanes", lane)
}

func (h Home) Requests() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(h.Dir, "requests"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && idPattern.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	return ids, nil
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
)

// legacyEvProductBound is how EvProjectBound was written before the project rename; logs are append-only and
// hash-chained, so old lines keep it and Events maps it.
const legacyEvProductBound = "product-bound"

func genesis(req string) string { return store.SHA256([]byte("t12-request-genesis:" + req)) }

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
	dir := h.RequestDir(req)
	if _, err := os.Stat(dir); err == nil {
		return Event{}, fmt.Errorf("request %s already exists", req)
	}
	if err := store.MkdirPrivate(dir); err != nil {
		return Event{}, err
	}
	return h.Append(req, Event{Type: EvRequestOpened, Detail: detail})
}

// locked: a caller that picks a blob name from the event count writes the blob and appends its event
// inside one call, so two lanes never pick the same name.
func (h Home) locked(req string, fn func() error) error {
	if err := checkID("request", req); err != nil {
		return err
	}
	if _, err := os.Stat(h.RequestDir(req)); err != nil {
		return fmt.Errorf("no request %s in %s", req, h.Dir)
	}
	return withFlock(h.lockPath(req), false, fn)
}

func (h Home) Append(req string, e Event) (Event, error) {
	var out Event
	err := h.locked(req, func() (err error) {
		out, err = h.appendLocked(req, e)
		return err
	})
	return out, err
}

func (h Home) appendLocked(req string, e Event) (Event, error) {
	events, torn, err := h.readEvents(req)
	if err != nil {
		return Event{}, err
	}
	if torn > 0 {
		info, err := os.Stat(h.eventsPath(req))
		if err != nil {
			return Event{}, err
		}
		if err := os.Truncate(h.eventsPath(req), info.Size()-int64(torn)); err != nil {
			return Event{}, err
		}
	}
	e.Seq = len(events) + 1
	e.TS = float64(time.Now().UnixMicro()) / 1e6
	e.Request = req
	e.Prev = genesis(req)
	if len(events) > 0 {
		e.Prev = events[len(events)-1].Hash
	}
	if e.Hash, err = eventHash(e); err != nil {
		return Event{}, err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return Event{}, err
	}
	f, err := os.OpenFile(h.eventsPath(req), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return Event{}, err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return Event{}, err
	}
	return e, f.Sync()
}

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

func (h Home) readEvents(req string) ([]Event, int, error) {
	data, err := os.ReadFile(h.eventsPath(req))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	torn := len(data) - (bytes.LastIndexByte(data, '\n') + 1)
	var events []Event
	for i, line := range bytes.Split(data[:len(data)-torn], []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e Event
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, 0, fmt.Errorf("%s line %d: %v", h.eventsPath(req), i+1, err)
		}
		events = append(events, e)
	}
	return events, torn, nil
}

func (h Home) Verify(req string) []string {
	events, _, err := h.readEvents(req)
	if err != nil {
		return []string{err.Error()}
	}
	if len(events) == 0 {
		return []string{"request " + req + " has no events"}
	}
	var problems []string
	prev := genesis(req)
	for i, e := range events {
		if e.Seq != i+1 {
			problems = append(problems, fmt.Sprintf("event %d has seq %d", i+1, e.Seq))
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
		prev = e.Hash
		if ref, ok := refOf(e.Detail); ok {
			if err := h.VerifyRef(req, ref); err != nil {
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

func (h Home) VerifyRef(req string, r Ref) error {
	dir := h.RequestDir(req)
	p := filepath.Join(dir, r.Path)
	if rel, err := filepath.Rel(dir, p); err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("blob %q leaves the request folder", r.Path)
	}
	if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("blob %q is a symlink", r.Path)
	}
	got, err := store.SHA256File(p)
	if err != nil {
		return fmt.Errorf("blob %q: %v", r.Path, err)
	}
	if got != r.SHA256 {
		return fmt.Errorf("blob %q was changed", r.Path)
	}
	return nil
}

func (h Home) Blob(req, rel string, data []byte) (Ref, error) {
	dir := h.RequestDir(req)
	p := filepath.Join(dir, rel)
	if r, err := filepath.Rel(dir, p); err != nil || r == "." || strings.HasPrefix(r, "..") {
		return Ref{}, fmt.Errorf("blob %q leaves the request folder", rel)
	}
	if err := store.MkdirPrivate(filepath.Dir(p)); err != nil {
		return Ref{}, err
	}
	if err := store.AtomicWrite(p, data, 0o600); err != nil {
		return Ref{}, err
	}
	return Ref{Path: filepath.ToSlash(rel), SHA256: store.SHA256(data), Bytes: len(data)}, nil
}

func (h Home) Evidence(req, lane, role, name string, data []byte) (Ref, error) {
	var ref Ref
	err := h.locked(req, func() error {
		rel, err := h.freshName(req, filepath.Join("evidence", name))
		if err != nil {
			return err
		}
		if ref, err = h.Blob(req, rel, data); err != nil {
			return err
		}
		_, err = h.appendLocked(req, Event{Lane: lane, Role: role, Type: EvEvidence, Detail: map[string]any{"name": name, "ref": ref.detail()}})
		return err
	})
	return ref, err
}

func (h Home) freshName(req, rel string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(rel), fmt.Sprintf("%04d-%s", len(events)+1, filepath.Base(rel))), nil
}

func (h Home) ReadBlob(req string, r Ref) ([]byte, error) {
	if err := h.VerifyRef(req, r); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(h.RequestDir(req), r.Path))
}

func flockRetry(fd, mode int) error {
	for {
		err := syscall.Flock(fd, mode)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func unlockFlock(f *os.File) func() {
	return sync.OnceFunc(func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	})
}

func tryFlock(path string, mode int) (func(), bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := flockRetry(int(f.Fd()), mode|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return unlockFlock(f), false, nil
}

func acquireFlock(path string, mode int, blocking bool) (func(), error) {
	if blocking {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		if err := flockRetry(int(f.Fd()), mode); err != nil {
			_ = f.Close()
			return nil, err
		}
		return unlockFlock(f), nil
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		release, busy, err := tryFlock(path, mode)
		if err != nil {
			return nil, err
		}
		if !busy {
			return release, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s is held by another t12 command", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func withFlock(path string, wait bool, fn func() error) error {
	release, err := acquireFlock(path, syscall.LOCK_EX, wait)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

func (h Home) Lock(name string, fn func() error) error {
	return h.lock(name, false, fn)
}

// LockWait has no deadline, for a lock that serializes long work.
func (h Home) LockWait(name string, fn func() error) error {
	return h.lock(name, true, fn)
}

func (h Home) IsLocked(name string) bool {
	if h.Dir == "" || checkID("lock", name) != nil {
		return false
	}
	f, err := os.OpenFile(filepath.Join(h.Dir, name+".lock"), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := flockRetry(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

func (h Home) lock(name string, wait bool, fn func() error) error {
	if err := checkID("lock", name); err != nil {
		return err
	}
	return withFlock(filepath.Join(h.Dir, name+".lock"), wait, fn)
}

type RequestLock string

const (
	LockContext  RequestLock = "context"
	LockAsk      RequestLock = "ask"
	LockConfirm  RequestLock = "confirm"
	LockRun      RequestLock = "run"
	LockRunMerge RequestLock = "run-merge"
	LockRelease  RequestLock = "release"
)

func (l RequestLock) Name(req string) string { return string(l) + "-" + req }

func (h Home) LockRequest(kind RequestLock, req string, fn func() error) error {
	return h.Lock(kind.Name(req), fn)
}

func (h Home) RequestLocked(kind RequestLock, req string) bool {
	return h.IsLocked(kind.Name(req))
}
