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

const (
	KindLogSnapshot = "log-snapshot"
	KindLogBlobs    = "log-blobs"

	snapshotFormat    = 1
	snapshotEvery     = 100
	blobSnapshotEvery = 20
)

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

func (e *eventEntry) seed(req string, d snapshotDoc) {
	e.snapTried = true
	events, err := unpackEvents(req, d.Events, d.Seq)
	if err != nil || len(events) == 0 || events[len(events)-1].Hash != d.Hash {
		return
	}
	e.events, e.seeded, e.snapSeq = events, true, d.Seq
	if d.Verified != nil && d.Verified.Seq > 0 && d.Verified.Seq <= d.Seq {
		e.snapVer = *d.Verified
		e.snapVerAt = d.Verified.At
	}
}

func (h Home) seedOne(req string, e *eventEntry) {
	if len(e.events) > 0 || e.snapTried {
		return
	}
	e.snapTried = true
	if d, ok := h.loadSnapshots([]string{req})[req]; ok {
		e.seed(req, d)
	}
}

func (e *eventEntry) reset() {
	e.events, e.seeded, e.snapSeq, e.snapVer, e.snapVerSeq, e.snapVerAt = nil, false, 0, snapshotVerified{}, 0, 0
}

func (h Home) persistSnapshot(req string, e *eventEntry) {
	if !h.cachesLogs() || e.noSnap {
		return
	}
	n := len(e.events)
	var ver *snapshotVerified
	if v := h.verifiedLogs().get(req); v.seq > 0 && v.seq <= n && e.events[v.seq-1].Hash == v.hash {
		ver = &snapshotVerified{Seq: v.seq, Files: v.files, At: v.at.Unix()}
	}
	if e.seeded && ver == nil {
		return
	}
	every := h.snapshotEvery()
	if n-e.snapSeq < every && (ver == nil || ver.Seq-e.snapVerSeq < every && ver.At <= e.snapVerAt) {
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
		e.snapVerSeq, e.snapVerAt = ver.Seq, ver.At
	}
}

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
	_, err = h.DB.ExecIdem(h.ctx(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE (documents.doc->>'format')::int < (EXCLUDED.doc->>'format')::int
   OR (documents.doc->>'seq')::bigint < (EXCLUDED.doc->>'seq')::bigint
   OR ((documents.doc->>'seq')::bigint = (EXCLUDED.doc->>'seq')::bigint
       AND (coalesce((documents.doc->'verified'->>'seq')::bigint, 0) < coalesce((EXCLUDED.doc->'verified'->>'seq')::bigint, 0)
            OR coalesce((documents.doc->'verified'->>'seq')::bigint, 0) = coalesce((EXCLUDED.doc->'verified'->>'seq')::bigint, 0)
               AND coalesce((documents.doc->'verified'->>'at')::bigint, 0) < coalesce((EXCLUDED.doc->'verified'->>'at')::bigint, 0)))`,
		KindLogSnapshot, req, json.RawMessage(raw))
	return err
}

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

type blobSnapshots struct {
	mu    sync.Mutex
	state map[string]*blobSnapshotState
}

type blobSnapshotState struct {
	mu     sync.Mutex
	loaded bool
	stored int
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

func (h Home) blobSnapshotDue(req, typ string, n int) bool {
	st := h.blobSnapshots().get(blobSnapshotKey(req, typ))
	st.mu.Lock()
	defer st.mu.Unlock()
	return n-st.stored >= blobSnapshotEvery
}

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
