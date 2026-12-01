package db_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestBlobRoundTrip(t *testing.T) {
	c := dbtest.New(t)
	random := func(n int) []byte {
		b := make([]byte, n)
		_, _ = rand.Read(b)
		return b
	}
	cases := map[string][]byte{
		"empty":       {},
		"small":       []byte("hello evidence"),
		"binary":      {0, 255, 0, 1, 254},
		"one chunk":   random(db.BlobChunkSize),
		"two chunks+": random(db.BlobChunkSize + 17),
		// crosses the per-request chunk budget, so the blob is written over several requests
		"5 MiB": random(5 << 20),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			sum, err := c.PutBlob(ctx(t), data)
			if err != nil || sum != db.BlobHash(data) {
				t.Fatalf("put: %q %v", sum, err)
			}
			if again, err := c.PutBlob(ctx(t), data); err != nil || again != sum {
				t.Fatalf("storing the same content twice: %q %v", again, err)
			}
			got, err := c.GetBlob(ctx(t), sum)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("get: %d bytes, err %v, want %d bytes", len(got), err, len(data))
			}
			if ok, err := c.HasBlob(ctx(t), sum); err != nil || !ok {
				t.Fatalf("has = %v %v", ok, err)
			}
		})
	}
	if _, err := c.GetBlob(ctx(t), db.BlobHash([]byte("never stored"))); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing blob = %v", err)
	}
}

func TestBlobDetectsCorruption(t *testing.T) {
	c := dbtest.New(t)
	sum, err := c.PutBlob(ctx(t), []byte("original"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx(t), `UPDATE blob_chunks SET data = 'tampered'::bytea WHERE sha256 = $1`, sum); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetBlob(ctx(t), sum); err == nil {
		t.Fatal("a blob whose bytes changed must fail its hash check")
	}
}

func TestBlobWriteIsRetriedAfterHalfWrite(t *testing.T) {
	c := dbtest.New(t)
	data := bytes.Repeat([]byte("x"), db.BlobChunkSize+5)
	sum := db.BlobHash(data)
	// a crashed writer left the first chunk and no blobs row
	if _, err := c.Exec(ctx(t), `INSERT INTO blob_chunks (sha256, idx, data) VALUES ($1, 0, $2)`, sum, data[:db.BlobChunkSize]); err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.HasBlob(ctx(t), sum); ok {
		t.Fatal("a blob without its row must not exist")
	}
	if _, err := c.PutBlob(ctx(t), data); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetBlob(ctx(t), sum); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("completed blob: %v", err)
	}
}

func TestABlobReadTwiceIsReadFromTheDatabaseOnce(t *testing.T) {
	c := dbtest.New(t)
	sum, err := c.PutBlob(ctx(t), []byte("a picture"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetBlob(ctx(t), sum); err != nil {
		t.Fatal(err)
	}
	before := c.Calls()
	for range 5 {
		data, err := c.GetBlob(ctx(t), sum)
		if err != nil || string(data) != "a picture" {
			t.Fatalf("GetBlob = %q, %v", data, err)
		}
	}
	if n := c.Calls() - before; n != 0 {
		t.Fatalf("five repeat reads cost %d database calls, want none", n)
	}
	if _, err := c.GetBlob(ctx(t), db.BlobHash([]byte("never stored"))); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("an unknown blob: %v, want ErrNotFound", err)
	}
}
