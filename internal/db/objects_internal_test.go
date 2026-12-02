package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memObjects struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (o *memObjects) Get(_ context.Context, key string) ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	d, ok := o.m[key]
	if !ok {
		return nil, ErrNotFound
	}
	return d, nil
}

func (o *memObjects) Put(_ context.Context, key string, data []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[string][]byte{}
	}
	o.m[key] = bytes.Clone(data)
	return nil
}

// The "GET Object" example of AWS's Signature Version 4 documentation, signed header for header.
func TestSignV4MatchesTheAWSExample(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	signV4(req, emptySHA256, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1",
		time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, " +
		"Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("Authorization =\n%s\nwant\n%s", got, want)
	}
}

func TestBucketPutsAndGetsPathStyleWithASignedPayload(t *testing.T) {
	stored := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=kid/") {
			http.Error(w, "<Error><Code>AccessDenied</Code></Error>", http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			sum := sha256.Sum256(body)
			if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
				http.Error(w, "<Error><Code>XAmzContentSHA256Mismatch</Code></Error>", http.StatusBadRequest)
				return
			}
			stored[r.URL.Path] = body
		case http.MethodGet:
			d, ok := stored[r.URL.Path]
			if !ok {
				http.Error(w, "<Error><Code>NoSuchKey</Code></Error>", http.StatusNotFound)
				return
			}
			_, _ = w.Write(d)
		}
	}))
	defer srv.Close()
	b, err := NewBucket(srv.URL, "factory", "kid", "secret")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	data := []byte("a picture")
	key := blobObjectKey(BlobHash(data))
	if err := b.Put(ctx, key, data); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored["/factory/"+key]; !ok {
		t.Fatalf("stored under %v, want /factory/%s", stored, key)
	}
	if got, err := b.Get(ctx, key); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if _, err := b.Get(ctx, blobObjectKey(BlobHash([]byte("never")))); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing key: err = %v, want ErrNotFound", err)
	}
	bad, _ := NewBucket(srv.URL, "factory", "other", "secret")
	if err := bad.Put(ctx, key, data); err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Fatalf("refused put: err = %v, want the S3 code", err)
	}
}

func TestObjectsFromEnvNeedsTheSecretAndThenEverything(t *testing.T) {
	for _, k := range []string{EnvR2Account, EnvR2Bucket, EnvR2KeyID, EnvR2Secret, EnvR2Endpoint} {
		t.Setenv(k, "")
	}
	if o, err := ObjectsFromEnv(); o != nil || err != nil {
		t.Fatalf("none set: %v, %v; want nil, nil", o, err)
	}
	t.Setenv(EnvR2Account, "acct")
	t.Setenv(EnvR2Bucket, "factory")
	t.Setenv(EnvR2KeyID, "kid")
	if o, err := ObjectsFromEnv(); o != nil || err != nil {
		t.Fatalf("secret stripped (a sandbox): %v, %v; want no bucket and no error", o, err)
	}
	t.Setenv(EnvR2Secret, "s")
	t.Setenv(EnvR2Bucket, "")
	if _, err := ObjectsFromEnv(); err == nil || !strings.Contains(err.Error(), EnvR2Bucket) {
		t.Fatalf("half set: err = %v, want it to name what is missing", err)
	}
	t.Setenv(EnvR2Bucket, "factory")
	if o, err := ObjectsFromEnv(); err != nil || o == nil {
		t.Fatalf("all set: %v, %v", o, err)
	}
}

func TestBrokerKeepsBlobsInTheHostsBucket(t *testing.T) {
	host := &memObjects{}
	b, err := NewBroker(Config{URL: "postgres://u:p@host.example/db", Endpoint: "http://127.0.0.1:1/sql", Objects: host})
	if err != nil {
		t.Fatal(err)
	}
	dir, stop, err := b.Serve()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := os.Stat(filepath.Join(dir, brokerBlobsMarker)); err != nil {
		t.Fatalf("a broker with a bucket leaves no marker: %v", err)
	}
	t.Setenv(EnvBroker, BrokerSocket(dir))
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	inside, ok := c.cfg.Objects.(brokerObjects)
	if !ok {
		t.Fatalf("a client behind the broker keeps blobs in %T, want the broker's bucket", c.cfg.Objects)
	}
	ctx := context.Background()
	data := []byte("evidence from the cage")
	key := blobObjectKey(BlobHash(data))
	if err := inside.Put(ctx, key, data); err != nil {
		t.Fatal(err)
	}
	if got, _ := host.Get(ctx, key); !bytes.Equal(got, data) {
		t.Fatalf("the host's bucket has %q", got)
	}
	if got, err := inside.Get(ctx, key); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Get through the broker = %q, %v", got, err)
	}
	if err := inside.Put(ctx, blobObjectKey(BlobHash([]byte("other"))), data); err == nil {
		t.Fatal("the broker stored bytes under a name that is not their hash")
	}
	if _, err := inside.Get(ctx, blobObjectKey(BlobHash([]byte("never")))); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing blob: err = %v, want ErrNotFound", err)
	}
}

func TestABrokerWithoutABucketLeavesBlobsInTheDatabase(t *testing.T) {
	b, err := NewBroker(Config{URL: "postgres://u:p@host.example/db", Endpoint: "http://127.0.0.1:1/sql"})
	if err != nil {
		t.Fatal(err)
	}
	dir, stop, err := b.Serve()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	t.Setenv(EnvBroker, BrokerSocket(dir))
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.Objects != nil {
		t.Fatalf("objects = %T, want none: the host has no bucket", c.cfg.Objects)
	}
}
