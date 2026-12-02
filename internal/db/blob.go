package db

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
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

const (
	EncodingIdentity = "identity"
	EncodingGzip     = "gzip"

	minSavingPercent = 10
)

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

func BlobHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (c *Client) PutBlob(ctx context.Context, data []byte) (string, error) {
	sum := BlobHash(data)
	if ok, err := c.HasBlob(ctx, sum); err != nil || ok {
		return sum, err
	}
	if o := c.cfg.Objects; o != nil {
		if err := o.Put(ctx, blobObjectKey(sum), data); err != nil {
			return "", err
		}
		_, err := c.ExecIdem(ctx, `INSERT INTO blobs (sha256, size, chunks, store) VALUES ($1, $2, 0, 'r2') ON CONFLICT (sha256) DO NOTHING`, sum, int64(len(data)))
		if err != nil {
			return "", err
		}
		return sum, nil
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

func (c *Client) HasBlob(ctx context.Context, sha string) (bool, error) {
	res, err := c.Query(ctx, `SELECT 1 FROM blobs WHERE sha256 = $1`, sha)
	if err != nil {
		return false, err
	}
	return res.Len() > 0, nil
}

func (c *Client) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	if data, ok := c.blobs().get(sha); ok {
		return data, nil
	}
	var size int64
	var data []byte
	for attempt := 0; ; attempt++ {
		row, err := c.QueryRow(ctx, `SELECT size, chunks, store FROM blobs WHERE sha256 = $1`, sha)
		if err != nil {
			return nil, err
		}
		var chunks int
		var store string
		if err := row.Scan(&size, &chunks, &store); err != nil {
			return nil, err
		}
		if store == storeR2 {
			data, err = c.objectBlob(ctx, sha)
		} else {
			data, err = c.chunkBlob(ctx, sha, size, chunks)
			// `t12 db move-blobs` may have moved it to the bucket between the two reads.
			if errors.Is(err, errChunksGone) && attempt == 0 {
				continue
			}
		}
		if err != nil {
			return nil, err
		}
		break
	}
	if int64(len(data)) != size || BlobHash(data) != sha {
		return nil, fmt.Errorf("db: blob %s does not match its hash", sha)
	}
	c.blobs().put(sha, data)
	return data, nil
}

func (c *Client) objectBlob(ctx context.Context, sha string) ([]byte, error) {
	if c.cfg.Objects == nil {
		return nil, fmt.Errorf("db: blob %s is in the R2 bucket and this process has none configured (%s and the rest)", sha, EnvR2Bucket)
	}
	data, err := c.cfg.Objects.Get(ctx, blobObjectKey(sha))
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("db: blob %s is recorded in the R2 bucket but is not there", sha)
	}
	return data, err
}

var errChunksGone = errors.New("db: blob chunks are missing")

// chunkBlob reads a blob kept in blob_chunks.
func (c *Client) chunkBlob(ctx context.Context, sha string, size int64, chunks int) ([]byte, error) {
	data := make([]byte, 0, size)
	per := max(1, blobReadBytes/BlobChunkSize)
	for from := 0; from < chunks; from += per {
		// base64 without the line breaks encode() puts in every 76 characters: two thirds of what bytea's hex would cost.
		res, err := c.Query(ctx, `SELECT replace(encode(data, 'base64'), E'\n', ''), encoding FROM blob_chunks WHERE sha256 = $1 AND idx >= $2 AND idx < $3 ORDER BY idx`, sha, from, from+per)
		if err != nil {
			return nil, err
		}
		if res.Len() != min(per, chunks-from) {
			return nil, fmt.Errorf("%w: blob %s has %d of its chunks at %d", errChunksGone, sha, res.Len(), from)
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
	return data, nil
}

// MoveBlobs moves every blob still kept in blob_chunks to the bucket and deletes its chunks, a blob at a time, so it
// can stop anywhere and be run again. progress, when set, hears after each blob. Neon reuses the freed space after
// VACUUM.
func (c *Client) MoveBlobs(ctx context.Context, progress func(moved int, bytes int64)) (moved int, bytes int64, err error) {
	if c.cfg.Objects == nil {
		return 0, 0, fmt.Errorf("db: no R2 bucket is configured (%s and the rest)", EnvR2Bucket)
	}
	for {
		res, err := c.Query(ctx, `SELECT sha256, size, chunks FROM blobs WHERE store = 'db' ORDER BY sha256 LIMIT 100`)
		if err != nil || res.Len() == 0 {
			return moved, bytes, err
		}
		for i := range res.Len() {
			var sha string
			var size int64
			var chunks int
			if err := res.Row(i).Scan(&sha, &size, &chunks); err != nil {
				return moved, bytes, err
			}
			data, err := c.chunkBlob(ctx, sha, size, chunks)
			if err != nil {
				return moved, bytes, err
			}
			if int64(len(data)) != size || BlobHash(data) != sha {
				return moved, bytes, fmt.Errorf("db: blob %s does not match its hash; left where it is", sha)
			}
			if err := c.cfg.Objects.Put(ctx, blobObjectKey(sha), data); err != nil {
				return moved, bytes, err
			}
			if _, err := c.Batch(ctx,
				Idem(`UPDATE blobs SET store = 'r2', chunks = 0 WHERE sha256 = $1 AND store = 'db'`, sha),
				Idem(`DELETE FROM blob_chunks WHERE sha256 = $1`, sha)); err != nil {
				return moved, bytes, err
			}
			moved++
			bytes += size
			if progress != nil {
				progress(moved, bytes)
			}
		}
	}
}
