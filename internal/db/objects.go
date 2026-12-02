package db

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Neon's free plan allows 5 GB of network transfer a month, and stored files (pictures above all) were about 40% of
// what the factory read: every process starts cold, so a picture left the database once per process that showed or
// sent it. With a bucket configured, a new blob's bytes go to Cloudflare R2 instead of blob_chunks (R2 charges
// nothing for what is read out of it) and the database keeps only its row in blobs, with store = 'r2'. Blobs written
// before stay in blob_chunks until `t12 db move-blobs` moves them. A blob is named by its sha256, so the object never
// changes once written and every reader checks the bytes against the name.

// The variables that name the bucket. All four of account, bucket, key id and secret, or none.
const (
	EnvR2Account = "T12_R2_ACCOUNT_ID"
	EnvR2Bucket  = "T12_R2_BUCKET"
	EnvR2KeyID   = "T12_R2_ACCESS_KEY_ID"
	EnvR2Secret  = "T12_R2_SECRET_ACCESS_KEY"
	// EnvR2Endpoint replaces https://<account>.r2.cloudflarestorage.com, for tests (https, or http to a loopback host).
	EnvR2Endpoint = "T12_R2_ENDPOINT"
)

// Where a blob's bytes are: the store column of blobs.
const (
	storeDB = "db"
	storeR2 = "r2"
)

// ObjectStore keeps whole blobs by key. Get returns ErrNotFound for a key that was never put.
type ObjectStore interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, data []byte) error
}

func blobObjectKey(sha string) string { return "blobs/" + sha }

var blobSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ObjectsFromEnv is the bucket the T12_R2_* variables name, or nil when none is set.
func ObjectsFromEnv() (ObjectStore, error) {
	vals := map[string]string{}
	var missing []string
	for _, k := range []string{EnvR2Account, EnvR2Bucket, EnvR2KeyID, EnvR2Secret} {
		vals[k] = strings.TrimSpace(os.Getenv(k))
		if vals[k] == "" {
			missing = append(missing, k)
		}
	}
	// The secret decides: a sandbox strips it from an agent's environment (internal/sandbox), and a process without
	// it has no bucket, whatever else is set.
	if vals[EnvR2Secret] == "" {
		return nil, nil
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("db: the R2 bucket is half configured: %s not set", strings.Join(missing, ", "))
	}
	endpoint := strings.TrimSpace(os.Getenv(EnvR2Endpoint))
	if endpoint == "" {
		endpoint = "https://" + vals[EnvR2Account] + ".r2.cloudflarestorage.com"
	}
	return NewBucket(endpoint, vals[EnvR2Bucket], vals[EnvR2KeyID], vals[EnvR2Secret])
}

// Bucket is an S3-compatible bucket (Cloudflare R2) reached with an access key, signed with AWS Signature Version 4.
type Bucket struct {
	base   *url.URL
	keyID  string
	secret string
	http   *http.Client
	now    func() time.Time
}

// NewBucket addresses bucket at endpoint path-style (<endpoint>/<bucket>/<key>).
func NewBucket(endpoint, bucket, keyID, secret string) (*Bucket, error) {
	if err := checkEndpoint(endpoint); err != nil {
		return nil, fmt.Errorf("db: R2 endpoint: %w", err)
	}
	u, err := url.Parse(strings.TrimRight(endpoint, "/") + "/" + url.PathEscape(bucket) + "/")
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("db: R2 endpoint %q is not a URL", endpoint)
	}
	return &Bucket{base: u, keyID: keyID, secret: secret, http: &http.Client{Timeout: 2 * time.Minute}, now: time.Now}, nil
}

// emptySHA256 is the payload hash of a request without a body.
const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func (b *Bucket) do(ctx context.Context, method, key string, body []byte) (*http.Response, error) {
	u := *b.base
	u.Path += key
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	sum := emptySHA256
	if body != nil {
		h := sha256.Sum256(body)
		sum = hex.EncodeToString(h[:])
		req.ContentLength = int64(len(body))
	}
	signV4(req, sum, b.keyID, b.secret, "auto", b.now())
	resp, err := b.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, &transportError{err}
	}
	return resp, nil
}

func (b *Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	resp, err := b.do(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &transportError{err}
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, bucketError(http.MethodGet, key, resp.StatusCode, data)
	}
	return data, nil
}

func (b *Bucket) Put(ctx context.Context, key string, data []byte) error {
	if data == nil {
		data = []byte{}
	}
	resp, err := b.do(ctx, http.MethodPut, key, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return bucketError(http.MethodPut, key, resp.StatusCode, msg)
	}
	return nil
}

var s3Code = regexp.MustCompile(`<Code>([^<]{1,64})</Code>`)

// bucketError keeps S3's error code (an XML <Code>) and nothing else of the answer.
func bucketError(method, key string, status int, body []byte) error {
	code := ""
	if m := s3Code.FindSubmatch(body); m != nil {
		code = " " + string(m[1])
	}
	return fmt.Errorf("db: R2 %s %s: HTTP %d%s", method, key, status, code)
}

// signV4 adds x-amz-date, x-amz-content-sha256 and an Authorization header that signs every header the request has
// (AWS Signature Version 4, service s3).
func signV4(req *http.Request, payloadSHA, keyID, secret, region string, at time.Time) {
	at = at.UTC()
	stamp, day := at.Format("20060102T150405Z"), at.Format("20060102")
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payloadSHA)
	headers := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ",")
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	slices.Sort(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + strings.TrimSpace(headers[k]) + "\n")
	}
	signed := strings.Join(names, ";")
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonical := strings.Join([]string{req.Method, path, req.URL.Query().Encode(), canonHeaders.String(), signed, payloadSHA}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(h[:])
	key := []byte("AWS4" + secret)
	for _, part := range []string{day, region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+keyID+"/"+scope+", SignedHeaders="+signed+
		", Signature="+hex.EncodeToString(hmacSHA256(key, toSign)))
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// brokerObjects is the bucket of a process without a network: its host's broker reads and writes the objects for it
// (GET and PUT /blob/<sha256>), so the bucket's key never enters the container.
type brokerObjects struct{ http *http.Client }

func (o brokerObjects) url(key string) (string, error) {
	sha, ok := strings.CutPrefix(key, "blobs/")
	if !ok || !blobSHA.MatchString(sha) {
		return "", fmt.Errorf("db: the broker keeps blobs only, not %q", key)
	}
	return "http://" + brokerHost + "/blob/" + sha, nil
}

func (o brokerObjects) Get(ctx context.Context, key string) ([]byte, error) {
	u, err := o.url(key)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, &transportError{scrub(err)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &transportError{err}
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return data, nil
	case http.StatusNotFound:
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("db: broker GET %s: HTTP %d: %s", key, resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 200)])))
}

func (o brokerObjects) Put(ctx context.Context, key string, data []byte) error {
	u, err := o.url(key)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(data))
	if err != nil {
		return err
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return &transportError{scrub(err)}
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("db: broker PUT %s: HTTP %d: %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// serveBlob answers the broker's GET and PUT /blob/<sha256> from the host's bucket.
func (b *Broker) serveBlob(w http.ResponseWriter, r *http.Request, sha string) {
	if !blobSHA.MatchString(sha) || (r.Method != http.MethodGet && r.Method != http.MethodPut) {
		http.Error(w, "the database broker serves GET and PUT /blob/<sha256> only", http.StatusNotFound)
		return
	}
	if b.objects == nil {
		http.Error(w, "the host has no R2 bucket configured", http.StatusServiceUnavailable)
		return
	}
	key := blobObjectKey(sha)
	if r.Method == http.MethodGet {
		data, err := b.objects.Get(r.Context(), key)
		switch {
		case errors.Is(err, ErrNotFound):
			http.Error(w, "no such blob", http.StatusNotFound)
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadGateway)
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(data)
		}
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBrokerBody))
	if err != nil {
		http.Error(w, "the blob is too large for the broker", http.StatusRequestEntityTooLarge)
		return
	}
	if BlobHash(data) != sha {
		http.Error(w, "the blob does not match its name", http.StatusBadRequest)
		return
	}
	if err := b.objects.Put(r.Context(), key, data); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusOK)
}
