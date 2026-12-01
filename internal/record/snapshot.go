package record

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// A process that has just started holds no log. Reading a long one whole costs the database's network transfer (a
// conversation of 2,000 events is 1.4 MB with its hashes), and every page of the conversation starts by reading it.
// So a process that has read a log keeps a snapshot of it in the database: the decoded events up to some seq, packed,
// and the point up to which the web server had verified them. A process that starts cold loads the snapshot (about a
// tenth of the log's bytes), checks that the log still has the snapshot's last event at that seq with that hash, and
// reads only the events after it.
//
// A snapshot holds no prev and no hash. Both are derived from the event's content (the chain starts at Genesis and an
// event's hash covers its prev), so loading one checks the whole chain by construction, and the last hash it arrives at
// is compared with the one the snapshot names and with the log's own row. A snapshot that does not match (another
// format, a log that was removed and made again, a chain that does not recompute) is ignored and the log is read whole.

const (
	// KindLogSnapshot is the documents kind of a request's event snapshot (key: the request id).
	KindLogSnapshot = "log-snapshot"
	// KindLogBlobs is the documents kind of the blobs of one event type a request's events refer to (role reports,
	// decisions), key "<request>/<event type>".
	KindLogBlobs = "log-blobs"

	snapshotFormat = 1
	// snapshotEvery is how many events, or verified events, a process lets pass before it stores a newer snapshot. A
	// cold reader pays for those on top of the snapshot.
	snapshotEvery = 100
	// blobSnapshotEvery is the same for the blobs of one event type.
	blobSnapshotEvery = 20
)

// snapshotVerified is how far the log was verified, in the sense of verifiedLog, when the snapshot was written.
type snapshotVerified struct {
	Seq   int    `json:"seq"`
	Files string `json:"files"`
	At    int64  `json:"at"`
}

type snapshotDoc struct {
	Format   int               `json:"format"`
	Seq      int               `json:"seq"`
	Hash     string            `json:"hash"`
	Events   string            `json:"events"`
	Verified *snapshotVerified `json:"verified,omitempty"`
}

// WithSnapshotEvery is a Home that stores a log snapshot every n events instead of every 100 (for tests that do not
// want to write a hundred events).
func (h Home) WithSnapshotEvery(n int) Home {
	h.snapEvery = n
	return h
}

func (h Home) snapshotEvery() int {
	if h.snapEvery > 0 {
		return h.snapEvery
	}
	return snapshotEvery
}

var errSnapshotRoundTrip = errors.New("record: an event does not hash to itself after decoding")

// packEvents is the snapshot form of a verified prefix of a log.
func packEvents(events []Event) (string, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", err
	}
	enc := json.NewEncoder(zw)
	enc.SetEscapeHTML(false)
	for _, e := range events {
		if want, err := eventHash(e); err != nil || want != e.Hash {
			return "", errSnapshotRoundTrip
		}
		e.Prev, e.Hash = "", ""
		if err := enc.Encode(e); err != nil {
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// unpackEvents decodes a snapshot's events and chains them from the genesis of req.
func unpackEvents(req, packed string, n int) ([]Event, error) {
	raw, err := base64.StdEncoding.DecodeString(packed)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(zr)
	events := make([]Event, 0, n)
	prev := Genesis(req)
	for dec.More() {
		var e Event
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		if e.Seq != len(events)+1 || e.Request != req {
			return nil, fmt.Errorf("snapshot of %s: event %d is out of place", req, len(events)+1)
		}
		e.Prev = prev
		if e.Hash, err = eventHash(e); err != nil {
			return nil, err
		}
		prev = e.Hash
		events = append(events, e)
	}
	if len(events) != n {
		return nil, fmt.Errorf("snapshot of %s holds %d events, not %d", req, len(events), n)
	}
	return events, nil
}

// loadSnapshots reads the stored snapshots of reqs in one request. A snapshot that cannot be read is absent.
func (h Home) loadSnapshots(reqs []string) map[string]snapshotDoc {
	out := map[string]snapshotDoc{}
	if len(reqs) == 0 {
		return out
	}
	res, err := h.DB.Query(h.ctx(), `SELECT key, doc FROM documents WHERE kind = $1 AND key = ANY($2::text[])`, KindLogSnapshot, db.TextArray(reqs))
	if err != nil {
		return out
	}
	_ = res.Each(func(r db.Row) error {
		var key string
		var raw json.RawMessage
		var d snapshotDoc
		if r.Scan(&key, &raw) == nil && json.Unmarshal(raw, &d) == nil && d.Format == snapshotFormat {
			out[key] = d
		}
		return nil
	})
	return out
}

// seed fills an entry that holds nothing from the snapshot d. The entry then expects its next read to begin with the
// snapshot's last event, which proves the log still has it (see extend). e.mu is held.
func (e *eventEntry) seed(req string, d snapshotDoc) {
	e.snapTried = true
	events, err := unpackEvents(req, d.Events, d.Seq)
	if err != nil || len(events) == 0 || events[len(events)-1].Hash != d.Hash {
		return
	}
	e.events, e.seeded, e.snapSeq = events, true, d.Seq
	if d.Verified != nil && d.Verified.Seq > 0 && d.Verified.Seq <= d.Seq {
		e.snapVer = *d.Verified
	}
}

// seedOne loads the snapshot of req into e if e holds nothing and has not tried. e.mu is held.
func (h Home) seedOne(req string, e *eventEntry) {
	if len(e.events) > 0 || e.snapTried {
		return
	}
	e.snapTried = true
	if d, ok := h.loadSnapshots([]string{req})[req]; ok {
		e.seed(req, d)
	}
}

// reset drops what e holds, for a log that does not continue from it.
func (e *eventEntry) reset() {
	e.events, e.seeded, e.snapSeq, e.snapVer, e.snapVerSeq = nil, false, 0, snapshotVerified{}, 0
}

// persistSnapshot stores a newer snapshot of the log e holds when it has moved a snapshot's worth past the stored one,
// in events or in how far they were verified. It does nothing for a Home that does not hold logs. e.mu is held.
func (h Home) persistSnapshot(req string, e *eventEntry) {
	if !h.cachesLogs() || e.seeded || e.noSnap {
		return
	}
	n := len(e.events)
	var ver *snapshotVerified
	if v := h.verifiedLogs().get(req); v.seq > 0 && v.seq <= n && e.events[v.seq-1].Hash == v.hash {
		ver = &snapshotVerified{Seq: v.seq, Files: v.files, At: v.at.Unix()}
	}
	every := h.snapshotEvery()
	if n-e.snapSeq < every && (ver == nil || ver.Seq-e.snapVerSeq < every) {
		return
	}
	if err := h.writeSnapshot(req, e.events, ver); err != nil {
		if errors.Is(err, errSnapshotRoundTrip) {
			e.noSnap = true
		}
		return
	}
	e.snapSeq = n
	if ver != nil {
		e.snapVerSeq = ver.Seq
	}
}

// writeSnapshot stores events as the request's snapshot unless the stored one is newer.
func (h Home) writeSnapshot(req string, events []Event, ver *snapshotVerified) error {
	if len(events) == 0 {
		return nil
	}
	packed, err := packEvents(events)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(snapshotDoc{Format: snapshotFormat, Seq: len(events), Hash: events[len(events)-1].Hash, Events: packed, Verified: ver})
	if err != nil {
		return err
	}
	// No RETURNING: the document would come back to the writer, and the transfer is what snapshots exist to save.
	_, err = h.DB.ExecIdem(h.ctx(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE (documents.doc->>'format')::int < (EXCLUDED.doc->>'format')::int
   OR (documents.doc->>'seq')::bigint < (EXCLUDED.doc->>'seq')::bigint
   OR ((documents.doc->>'seq')::bigint = (EXCLUDED.doc->>'seq')::bigint
       AND coalesce((documents.doc->'verified'->>'seq')::bigint, 0) < coalesce((EXCLUDED.doc->'verified'->>'seq')::bigint, 0))`,
		KindLogSnapshot, req, json.RawMessage(raw))
	return err
}

// storedProgress is how far the stored snapshot of req goes, and how far it was verified; 0, 0 when there is none.
func (h Home) storedProgress(req string) (seq, verified int) {
	row, err := h.DB.QueryRow(h.ctx(), `
SELECT coalesce((doc->>'seq')::bigint, 0), coalesce((doc->'verified'->>'seq')::bigint, 0) FROM documents WHERE kind = $1 AND key = $2`, KindLogSnapshot, req)
	if err != nil {
		return 0, 0
	}
	var s, v int64
	if row.Scan(&s, &v) != nil {
		return 0, 0
	}
	return int(s), int(v)
}

// snapshotAfterFullVerify stores a snapshot of a log a complete Verify has just found sound, so the web server that
// starts next does not read it whole. It is for a Home without the event cache (the commands that merge and release).
func (h Home) snapshotAfterFullVerify(req string, events []Event, stamp string, at time.Time) {
	n := len(events)
	if n < h.snapshotEvery() {
		return
	}
	seq, verified := h.storedProgress(req)
	if n-seq < h.snapshotEvery() && n-verified < h.snapshotEvery() {
		return
	}
	_ = h.writeSnapshot(req, events, &snapshotVerified{Seq: n, Files: stamp, At: at.Unix()})
}

// SaveSnapshot stores a snapshot of what the process holds of the request's log now, whatever its distance from the
// stored one (the web server does it by itself every snapshotEvery events).
func (h Home) SaveSnapshot(req string) error {
	e := h.eventCache().entry(req)
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.events) == 0 || e.seeded {
		return fmt.Errorf("request %s: no log held to snapshot", req)
	}
	var ver *snapshotVerified
	if v := h.verifiedLogs().get(req); v.seq > 0 && v.seq <= len(e.events) && e.events[v.seq-1].Hash == v.hash {
		ver = &snapshotVerified{Seq: v.seq, Files: v.files, At: v.at.Unix()}
	}
	if err := h.writeSnapshot(req, e.events, ver); err != nil {
		return err
	}
	e.snapSeq = len(e.events)
	return nil
}

// ---- blobs

// blobSnapshots is, per request and event type, what this process knows of the stored blob snapshot.
type blobSnapshots struct {
	mu    sync.Mutex
	state map[string]*blobSnapshotState
}

type blobSnapshotState struct {
	mu     sync.Mutex
	loaded bool
	stored int // how many blobs the stored snapshot holds
}

func (h Home) blobSnapshots() *blobSnapshots {
	return h.DB.Memo("record.blobsnaps", func() any { return &blobSnapshots{state: map[string]*blobSnapshotState{}} }).(*blobSnapshots)
}

func blobSnapshotKey(req, typ string) string { return req + "/" + typ }

func (b *blobSnapshots) get(key string) *blobSnapshotState {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.state[key]
	if s == nil {
		s = &blobSnapshotState{}
		b.state[key] = s
	}
	return s
}

func (b *blobSnapshots) forget(req string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k := range b.state {
		if strings.HasPrefix(k, req+"/") {
			delete(b.state, k)
		}
	}
}

type blobSnapshotDoc struct {
	Format int    `json:"format"`
	N      int    `json:"n"`
	Data   string `json:"data"`
}

// packBlobs frames each blob as "<sha256> <length>\n<bytes>" and packs the lot.
func packBlobs(blobs map[string][]byte) (string, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", err
	}
	for sha, data := range blobs {
		fmt.Fprintf(zw, "%s %d\n", sha, len(data))
		zw.Write(data)
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// unpackBlobs returns the blobs of a snapshot that hash to the name they are filed under.
func unpackBlobs(packed string) (map[string][]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(packed)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	all, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for len(all) > 0 {
		nl := bytes.IndexByte(all, '\n')
		if nl < 0 {
			return nil, errors.New("blob snapshot is cut short")
		}
		sha, size, ok := strings.Cut(string(all[:nl]), " ")
		n, err := strconv.Atoi(size)
		if !ok || err != nil || n < 0 || nl+1+n > len(all) {
			return nil, errors.New("blob snapshot is damaged")
		}
		data := all[nl+1 : nl+1+n]
		all = all[nl+1+n:]
		if db.BlobHash(data) == sha {
			out[sha] = data
		}
	}
	return out, nil
}

// snapshotBlobs loads the stored blob snapshot of (req, typ) once per process.
func (h Home) snapshotBlobs(req, typ string) map[string][]byte {
	st := h.blobSnapshots().get(blobSnapshotKey(req, typ))
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loaded {
		return nil
	}
	st.loaded = true
	row, err := h.DB.QueryRow(h.ctx(), `SELECT doc FROM documents WHERE kind = $1 AND key = $2`, KindLogBlobs, blobSnapshotKey(req, typ))
	if err != nil {
		return nil
	}
	var raw json.RawMessage
	var d blobSnapshotDoc
	if row.Scan(&raw) != nil || json.Unmarshal(raw, &d) != nil || d.Format != snapshotFormat {
		return nil
	}
	blobs, err := unpackBlobs(d.Data)
	if err != nil {
		return nil
	}
	st.stored = len(blobs)
	return blobs
}

// blobSnapshotDue says whether holding n blobs of (req, typ) is enough past the stored snapshot to store a new one.
func (h Home) blobSnapshotDue(req, typ string, n int) bool {
	st := h.blobSnapshots().get(blobSnapshotKey(req, typ))
	st.mu.Lock()
	defer st.mu.Unlock()
	return n-st.stored >= blobSnapshotEvery
}

// saveBlobSnapshot stores the blobs of (req, typ) once the process holds blobSnapshotEvery more than the stored
// snapshot does.
func (h Home) saveBlobSnapshot(req, typ string, blobs map[string][]byte) {
	st := h.blobSnapshots().get(blobSnapshotKey(req, typ))
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(blobs)-st.stored < blobSnapshotEvery {
		return
	}
	packed, err := packBlobs(blobs)
	if err != nil {
		return
	}
	raw, err := json.Marshal(blobSnapshotDoc{Format: snapshotFormat, N: len(blobs), Data: packed})
	if err != nil {
		return
	}
	_, err = h.DB.ExecIdem(h.ctx(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE (documents.doc->>'n')::bigint < (EXCLUDED.doc->>'n')::bigint`, KindLogBlobs, blobSnapshotKey(req, typ), json.RawMessage(raw))
	if err == nil {
		st.stored = len(blobs)
	}
}
