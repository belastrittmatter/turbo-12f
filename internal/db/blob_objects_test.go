package db_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

type bucket struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (b *bucket) Get(_ context.Context, key string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.m[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return bytes.Clone(d), nil
}

func (b *bucket) Put(_ context.Context, key string, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string][]byte{}
	}
	b.m[key] = bytes.Clone(data)
	return nil
}

func (b *bucket) set(key string, data []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.m[key] = data
}

func count(t *testing.T, c *db.Client, sql string, args ...any) int {
	t.Helper()
	row, err := c.QueryRow(ctx(t), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := row.Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cold is a Client on the same schema with nothing cached, as another process would be.
func cold(t *testing.T, c *db.Client, b db.ObjectStore) *db.Client {
	t.Helper()
	fresh, err := c.WithSchema(c.Schema())
	if err != nil {
		t.Fatal(err)
	}
	return fresh.WithObjects(b)
}

func TestWithABucketANewBlobsBytesStayOutOfTheDatabase(t *testing.T) {
	b := &bucket{}
	c := dbtest.New(t).WithObjects(b)
	data := make([]byte, db.BlobChunkSize+5)
	_, _ = rand.Read(data)
	sum, err := c.PutBlob(ctx(t), data)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, c, `SELECT count(*) FROM blob_chunks WHERE sha256 = $1`, sum); n != 0 {
		t.Fatalf("%d chunks in the database, want none", n)
	}
	if ok, err := c.HasBlob(ctx(t), sum); err != nil || !ok {
		t.Fatalf("HasBlob = %v, %v", ok, err)
	}
	if got, err := cold(t, c, b).GetBlob(ctx(t), sum); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("GetBlob from another process: %d bytes, %v", len(got), err)
	}

	b.set("blobs/"+sum, append(bytes.Clone(data[:len(data)-1]), 'x'))
	if _, err := cold(t, c, b).GetBlob(ctx(t), sum); err == nil {
		t.Fatal("a changed object was served")
	}
	if _, err := cold(t, c, nil).GetBlob(ctx(t), sum); err == nil || !strings.Contains(err.Error(), db.EnvR2Bucket) {
		t.Fatalf("no bucket: err = %v, want it to name what to configure", err)
	}
}

func TestMoveBlobsEmptiesBlobChunksAndKeepsEveryBlobReadable(t *testing.T) {
	c := dbtest.New(t)
	blobs := [][]byte{[]byte("transcript text " + strings.Repeat("word ", 400)), make([]byte, 2*db.BlobChunkSize+3), {}}
	_, _ = rand.Read(blobs[1])
	var sums []string
	for _, d := range blobs {
		s, err := c.PutBlob(ctx(t), d)
		if err != nil {
			t.Fatal(err)
		}
		sums = append(sums, s)
	}
	if _, _, err := c.MoveBlobs(ctx(t), nil); err == nil {
		t.Fatal("MoveBlobs without a bucket did something")
	}
	b := &bucket{}
	moved, _, err := c.WithObjects(b).MoveBlobs(ctx(t), nil)
	if err != nil || moved != len(blobs) {
		t.Fatalf("moved %d, %v; want %d", moved, err, len(blobs))
	}
	if n := count(t, c, `SELECT count(*) FROM blob_chunks`); n != 0 {
		t.Fatalf("%d chunks left", n)
	}
	for i, s := range sums {
		if got, err := cold(t, c, b).GetBlob(ctx(t), s); err != nil || !bytes.Equal(got, blobs[i]) {
			t.Fatalf("blob %d after the move: %d bytes, %v", i, len(got), err)
		}
	}
	if moved, _, err := c.WithObjects(b).MoveBlobs(ctx(t), nil); err != nil || moved != 0 {
		t.Fatalf("second run moved %d, %v; want 0", moved, err)
	}
}
