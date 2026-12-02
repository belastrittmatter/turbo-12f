package db

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
)

// Neon's HTTPS SQL endpoint accepts a request body and returns a response of up to 64 MB each (Neon serverless
// driver docs, "Use the driver over HTTP"). Blobs are content-addressed by sha256 and stored as bytea chunks of
// BlobChunkSize. A bytea parameter travels as hex inside JSON, so a written chunk costs twice its size on the wire: a
// 1 MiB chunk is a 2 MiB string, and a request carries up to blobBatchBytes of raw chunk data (4 MiB, 8 MiB on the
// wire). Reads, which are what Neon's transfer allowance counts, come back as base64 instead (4/3 of the size), a
// response up to blobReadBytes (16 MiB raw, under 22 MiB on the wire): both stay well under the limit even with JSON
// overhead, and a blob of any size is moved in as many requests as it needs.
const (
	BlobChunkSize  = 1 << 20
	blobBatchBytes = 4 << 20
	blobReadBytes  = 16 << 20
)

// Chunks are stored gzip-compressed when that saves at least minSavingPercent of the chunk (text such as
// transcripts shrinks ~13x; PNGs and other compressed media do not and stay as they are). The raw chunk is still
// at most BlobChunkSize, so a compressed chunk is smaller: rows are small, and the byte budgets above count
// the stored (compressed) size on writes and the raw size on reads, which is the conservative direction both ways.
// The sha256 of a blob is always over the raw bytes.
const (
	EncodingIdentity = "identity"
	EncodingGzip     = "gzip"

	minSavingPercent = 10
)

// packChunk returns the form a chunk is stored in and its encoding.
func packChunk(raw []byte) ([]byte, string) {
	if len(raw) < 64 {
		return raw, EncodingIdentity
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(raw)
	if err := zw.Close(); err != nil || buf.Len() > len(raw)*(100-minSavingPercent)/100 {
		return raw, EncodingIdentity
	}
	return buf.Bytes(), EncodingGzip
}

// UnpackChunk is packChunk's inverse: it decodes one stored blob_chunks row (data, encoding). A raw chunk never
// exceeds BlobChunkSize, so a gzip stream that expands past it is corrupt (or hostile) and is refused. Code that
// reads blob_chunks directly instead of through GetBlob must decode every chunk with it.
func UnpackChunk(stored []byte, encoding string) ([]byte, error) {
	switch encoding {
	case EncodingIdentity:
		return stored, nil
	case EncodingGzip:
		zr, err := gzip.NewReader(bytes.NewReader(stored))
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(zr, BlobChunkSize+1))
		if err != nil {
			return nil, err
		}
		if len(raw) > BlobChunkSize {
			return nil, fmt.Errorf("gzip chunk expands past %d bytes", BlobChunkSize)
		}
		return raw, nil
	}
	return nil, fmt.Errorf("unknown chunk encoding %q", encoding)
}

// BlobHash is the key a blob is stored under: the lower-case hex sha256 of its content.
func BlobHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// PutBlob stores data under its sha256 and returns the hash. Storing content that is already there is a
// no-op, so the call is idempotent and is retried on a transient failure. A blob appears (table blobs) only
// when all its chunks are in; chunks of a half-written blob are orphans that blob GC removes.
func (c *Client) PutBlob(ctx context.Context, data []byte) (string, error) {
	sum := BlobHash(data)
	if ok, err := c.HasBlob(ctx, sum); err != nil || ok {
		return sum, err
	}
	chunks := (len(data) + BlobChunkSize - 1) / BlobChunkSize
	insertBlob := Idem(`
INSERT INTO blobs (sha256, size, chunks)
SELECT $1::text, $2::bigint, $3::int WHERE (SELECT count(*) FROM blob_chunks WHERE sha256 = $1::text) = $3::int
ON CONFLICT (sha256) DO NOTHING`, sum, int64(len(data)), chunks)
	var group []Stmt
	size := 0
	flush := func(last bool) error {
		if last {
			group = append(group, insertBlob)
		}
		if len(group) == 0 {
			return nil
		}
		_, err := c.Batch(ctx, group...)
		group, size = nil, 0
		return err
	}
	for i := range chunks {
		stored, enc := packChunk(data[i*BlobChunkSize : min(len(data), (i+1)*BlobChunkSize)])
		group = append(group, Idem(`INSERT INTO blob_chunks (sha256, idx, data, encoding, gzip_tried) VALUES ($1, $2, $3, $4, true) ON CONFLICT (sha256, idx) DO NOTHING`,
			sum, i, stored, enc))
		size += len(stored)
		if size >= blobBatchBytes && i < chunks-1 {
			if err := flush(false); err != nil {
				return "", err
			}
		}
	}
	if err := flush(true); err != nil {
		return "", err
	}
	if ok, err := c.HasBlob(ctx, sum); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("db: blob %s is missing chunks after write", sum)
	}
	return sum, nil
}

// HasBlob reports whether a complete blob with this hash is stored.
func (c *Client) HasBlob(ctx context.Context, sha string) (bool, error) {
	res, err := c.Query(ctx, `SELECT 1 FROM blobs WHERE sha256 = $1`, sha)
	if err != nil {
		return false, err
	}
	return res.Len() > 0, nil
}

// GetBlob reads a blob back and checks its content against its hash; ErrNotFound if it is not stored. The bytes may
// be shared with other readers (see blobCache): do not modify them.
func (c *Client) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	if data, ok := c.blobs().get(sha); ok {
		return data, nil
	}
	row, err := c.QueryRow(ctx, `SELECT size, chunks FROM blobs WHERE sha256 = $1`, sha)
	if err != nil {
		return nil, err
	}
	var size int64
	var chunks int
	if err := row.Scan(&size, &chunks); err != nil {
		return nil, err
	}
	data := make([]byte, 0, size)
	per := max(1, blobReadBytes/BlobChunkSize)
	for from := 0; from < chunks; from += per {
		// base64 without the line breaks encode() puts in every 76 characters: two thirds of what bytea's hex would cost.
		res, err := c.Query(ctx, `SELECT replace(encode(data, 'base64'), E'\n', ''), encoding FROM blob_chunks WHERE sha256 = $1 AND idx >= $2 AND idx < $3 ORDER BY idx`, sha, from, from+per)
		if err != nil {
			return nil, err
		}
		if res.Len() != min(per, chunks-from) {
			return nil, fmt.Errorf("db: blob %s has %d of its chunks at %d", sha, res.Len(), from)
		}
		for i := range res.Len() {
			var b64, enc string
			if err := res.Row(i).Scan(&b64, &enc); err != nil {
				return nil, err
			}
			stored, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return nil, fmt.Errorf("db: blob %s chunk %d: %w", sha, from+i, err)
			}
			part, err := UnpackChunk(stored, enc)
			if err != nil {
				return nil, fmt.Errorf("db: blob %s chunk %d: %w", sha, from+i, err)
			}
			data = append(data, part...)
		}
	}
	if int64(len(data)) != size || BlobHash(data) != sha {
		return nil, fmt.Errorf("db: blob %s does not match its hash", sha)
	}
	c.blobs().put(sha, data)
	return data, nil
}
