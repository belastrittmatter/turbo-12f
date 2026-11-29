package db_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func transcript(n int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, `{"seq":%d,"type":"assistant","text":"the quick brown fox jumps over the lazy dog %d"}`+"\n", i, i%7)
	}
	return b.Bytes()[:n]
}

func noise(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

type chunkRow struct {
	encoding string
	stored   int
}

func chunks(t *testing.T, c *db.Client, sha string) []chunkRow {
	t.Helper()
	res, err := c.Query(ctx(t), `SELECT encoding, octet_length(data) FROM blob_chunks WHERE sha256 = $1 ORDER BY idx`, sha)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Collect(res, func(r db.Row) (chunkRow, error) {
		var x chunkRow
		return x, r.Scan(&x.encoding, &x.stored)
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestBlobCompression(t *testing.T) {
	c := dbtest.New(t)
	text := transcript(2*db.BlobChunkSize + 12345)
	sum, err := c.PutBlob(ctx(t), text)
	if err != nil {
		t.Fatal(err)
	}
	var stored int
	for _, r := range chunks(t, c, sum) {
		if r.encoding != db.EncodingGzip {
			t.Fatalf("a transcript chunk must be gzip, got %s", r.encoding)
		}
		stored += r.stored
	}
	if stored > len(text)/5 {
		t.Fatalf("compressible blob stored in %d of %d bytes", stored, len(text))
	}
	if got, err := c.GetBlob(ctx(t), sum); err != nil || !bytes.Equal(got, text) || sum != db.BlobHash(text) {
		t.Fatalf("round trip of a gzip blob: %v (hash is over the raw bytes: %v)", err, sum == db.BlobHash(text))
	}

	png := noise(db.BlobChunkSize + 100)
	psum, err := c.PutBlob(ctx(t), png)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range chunks(t, c, psum) {
		if r.encoding != db.EncodingIdentity {
			t.Fatalf("an incompressible chunk must stay raw, got %s", r.encoding)
		}
	}
	if got, err := c.GetBlob(ctx(t), psum); err != nil || !bytes.Equal(got, png) {
		t.Fatalf("round trip of a raw blob: %v", err)
	}

	// one blob whose chunks differ: text first, then noise, then text
	mixed := append(append(transcript(db.BlobChunkSize), noise(db.BlobChunkSize)...), transcript(500)...)
	msum, err := c.PutBlob(ctx(t), mixed)
	if err != nil {
		t.Fatal(err)
	}
	var encs []string
	for _, r := range chunks(t, c, msum) {
		encs = append(encs, r.encoding)
	}
	if strings.Join(encs, ",") != "gzip,identity,gzip" {
		t.Fatalf("mixed encodings = %v", encs)
	}
	if got, err := c.GetBlob(ctx(t), msum); err != nil || !bytes.Equal(got, mixed) {
		t.Fatalf("round trip of mixed encodings: %v", err)
	}
	// tiny and empty blobs are stored raw
	for _, data := range [][]byte{{}, []byte("tiny")} {
		s, err := c.PutBlob(ctx(t), data)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.GetBlob(ctx(t), s); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("tiny blob: %v", err)
		}
	}
}

func TestBlobCorruptGzipIsRefused(t *testing.T) {
	c := dbtest.New(t)
	sum, err := c.PutBlob(ctx(t), transcript(50_000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx(t), `UPDATE blob_chunks SET data = '\x1f8b0800'::bytea WHERE sha256 = $1`, sum); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetBlob(ctx(t), sum); err == nil {
		t.Fatal("a truncated gzip chunk must fail")
	}
}

func TestCompactBlobs(t *testing.T) {
	c := dbtest.New(t)
	// Old-style data: raw chunks with encoding identity and no judgement, as PutBlob wrote before compression.
	legacy := func(data []byte) string {
		t.Helper()
		sum := db.BlobHash(data)
		n := (len(data) + db.BlobChunkSize - 1) / db.BlobChunkSize
		stmts := []db.Stmt{}
		for i := range n {
			part := data[i*db.BlobChunkSize : min(len(data), (i+1)*db.BlobChunkSize)]
			stmts = append(stmts, db.S(`INSERT INTO blob_chunks (sha256, idx, data) VALUES ($1, $2, $3)`, sum, i, part))
		}
		stmts = append(stmts, db.S(`INSERT INTO blobs (sha256, size, chunks) VALUES ($1, $2, $3)`, sum, int64(len(data)), n))
		if _, err := c.Batch(ctx(t), stmts...); err != nil {
			t.Fatal(err)
		}
		return sum
	}
	text := transcript(3*db.BlobChunkSize + 5000)
	png := noise(db.BlobChunkSize + 9)
	ts, ps := legacy(text), legacy(png)
	fresh, err := c.PutBlob(ctx(t), transcript(300_000)) // already gzip, must be left alone
	if err != nil {
		t.Fatal(err)
	}

	var progress int
	st, err := c.CompactBlobs(ctx(t), db.CompactOptions{Chunks: 3, Progress: func(db.CompactStats) { progress++ }})
	if err != nil {
		t.Fatal(err)
	}
	// 4 text chunks compressed, 2 noise chunks judged and left raw, the fresh blob's chunks not touched
	if st.Chunks != 6 || st.Compressed != 4 || st.Incompress != 2 || progress != 2 {
		t.Fatalf("stats = %+v progress=%d", st, progress)
	}
	if st.StoredAfter >= st.StoredBefore/2 || st.StoredBefore <= 0 {
		t.Fatalf("stored bytes %d -> %d", st.StoredBefore, st.StoredAfter)
	}
	t.Logf("compact: %+v", st)
	for _, r := range chunks(t, c, ts) {
		if r.encoding != db.EncodingGzip {
			t.Fatalf("text chunk not compacted: %+v", r)
		}
	}
	for _, r := range chunks(t, c, ps) {
		if r.encoding != db.EncodingIdentity {
			t.Fatalf("noise chunk changed: %+v", r)
		}
	}
	for sum, want := range map[string][]byte{ts: text, ps: png} {
		if got, err := c.GetBlob(ctx(t), sum); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("blob %s after compaction: %v", sum[:8], err)
		}
	}
	if got, err := c.GetBlob(ctx(t), fresh); err != nil || len(got) != 300_000 {
		t.Fatalf("fresh blob: %v", err)
	}

	// idempotent: a second run finds nothing, the first run's judgement on the noise is remembered
	again, err := c.CompactBlobs(ctx(t), db.CompactOptions{Chunks: 3})
	if err != nil || again.Chunks != 0 || again.StoredAfter != st.StoredAfter {
		t.Fatalf("second compaction = %+v %v", again, err)
	}

	// resumable: a run that fails half way continues. Break the second batch with a bad chunk-size bound.
	more := legacy(transcript(2*db.BlobChunkSize + 1))
	cancelled, stop := newCancel(ctx(t))
	calls := 0
	_, err = c.CompactBlobs(cancelled, db.CompactOptions{Chunks: 1, Progress: func(db.CompactStats) {
		if calls++; calls == 1 {
			stop()
		}
	}})
	if err == nil {
		t.Fatal("a cancelled run must report it")
	}
	left := 0
	for _, r := range chunks(t, c, more) {
		if r.encoding == db.EncodingIdentity {
			left++
		}
	}
	if left == 0 || left == 3 {
		t.Fatalf("expected a partially compacted blob, %d of 3 chunks still raw", left)
	}
	rest, err := c.CompactBlobs(ctx(t), db.CompactOptions{Chunks: 1})
	if err != nil || rest.Chunks != left {
		t.Fatalf("resume = %+v %v, want %d chunks", rest, err, left)
	}
	if got, err := c.GetBlob(ctx(t), more); err != nil || !bytes.Equal(got, transcript(2*db.BlobChunkSize+1)) {
		t.Fatalf("resumed blob: %v", err)
	}
}

// VACUUM runs over Neon's HTTP API on an unscoped client; a schema-scoped one wraps calls in a transaction and
// must say so rather than pretend.
func TestVacuumOverHTTP(t *testing.T) {
	c := dbtest.New(t)
	if err := c.VacuumBlobs(ctx(t)); err == nil {
		t.Fatal("VACUUM on a scoped client must be refused")
	}
	base := dbtest.Base(t)
	for _, stmt := range []string{`VACUUM `, `VACUUM (FULL) `} {
		if _, err := base.Do(ctx(t), db.S(stmt+c.Schema()+`.blob_chunks`)); err != nil {
			t.Errorf("%s over HTTP: %v", stmt, err)
		}
	}
}

func newCancel(parent interface {
	Done() <-chan struct{}
	Err() error
	Deadline() (time.Time, bool)
	Value(any) any
}) (context.Context, context.CancelFunc) {
	return context.WithCancel(parent)
}
