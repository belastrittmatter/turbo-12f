package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
)

// CompactOptions tunes CompactBlobs.
type CompactOptions struct {
	// Chunks is how many chunks one batch reads and rewrites (default 8). A legacy chunk is up to 1 MiB raw, so a
	// batch moves at most Chunks MiB each way (twice that on the wire: bytea is hex), far under Neon's 64 MB limit.
	Chunks int
	// VacuumEvery runs VACUUM on blob_chunks after this many batches, so the space the rewrites free is reused by
	// the rewrites that follow instead of the table growing first (0 = never; the caller vacuums at the end).
	VacuumEvery int
	// Full ends with VACUUM (FULL) instead of VACUUM: it rewrites the table, returning the freed space to Neon's
	// storage meter, but takes an exclusive lock on blob_chunks (readers and writers of blobs wait) and needs
	// room for the compacted copy.
	Full bool
	// Progress is called after each batch with the running totals.
	Progress func(CompactStats)
}

// CompactStats reports what compaction did. Stored* count bytes of blob_chunks.data (what Postgres keeps for
// the chunks, before its own TOAST compression); Disk* are pg_total_relation_size of the table, which only drops
// after VACUUM.
type CompactStats struct {
	Chunks       int   // chunks examined
	Compressed   int   // chunks rewritten as gzip
	Incompress   int   // chunks left raw because gzip saved too little
	RawBytes     int64 // raw size of the examined chunks
	StoredBefore int64
	StoredAfter  int64
	DiskBefore   int64
	DiskAfter    int64
	Vacuumed     int // how many VACUUMs ran
	VacuumErr    error
}

// CompactBlobs rewrites identity chunks of blob_chunks as gzip where that saves at least 10%. It is idempotent
// and resumable: a chunk is only rewritten (or marked as not worth it) by an UPDATE guarded on its current
// encoding, each batch is one transaction, and the scan runs over chunks that are still identity and not yet
// judged, so a crashed or cancelled run continues where it stopped and a finished one finds nothing to do.
// Content is unchanged, so blob hashes and Refs still verify.
func (c *Client) CompactBlobs(ctx context.Context, opts CompactOptions) (CompactStats, error) {
	if opts.Chunks <= 0 {
		opts.Chunks = 8
	}
	var st CompactStats
	var err error
	if st.StoredBefore, st.DiskBefore, err = c.chunkSizes(ctx); err != nil {
		return st, err
	}
	afterSha, afterIdx := "", -1
	for batch := 1; ; batch++ {
		res, err := c.Query(ctx, `SELECT sha256, idx, data FROM blob_chunks
WHERE encoding = 'identity' AND NOT gzip_tried AND (sha256, idx) > ($1, $2) ORDER BY sha256, idx LIMIT $3`, afterSha, afterIdx, opts.Chunks)
		if err != nil {
			return st, err
		}
		if res.Len() == 0 {
			break
		}
		stmts := make([]Stmt, 0, res.Len())
		for i := range res.Len() {
			var sha string
			var idx int
			var raw []byte
			if err := res.Row(i).Scan(&sha, &idx, &raw); err != nil {
				return st, err
			}
			afterSha, afterIdx = sha, idx
			st.Chunks++
			st.RawBytes += int64(len(raw))
			packed, enc := packChunk(raw)
			if enc == EncodingGzip {
				if back, err := UnpackChunk(packed, enc); err != nil || !bytes.Equal(back, raw) {
					return st, fmt.Errorf("db: compact %s/%d: gzip did not round-trip: %v", sha, idx, err)
				}
				st.Compressed++
				stmts = append(stmts, Idem(`UPDATE blob_chunks SET data = $3, encoding = 'gzip', gzip_tried = true
WHERE sha256 = $1 AND idx = $2 AND encoding = 'identity'`, sha, idx, packed))
			} else {
				st.Incompress++
				stmts = append(stmts, Idem(`UPDATE blob_chunks SET gzip_tried = true WHERE sha256 = $1 AND idx = $2 AND encoding = 'identity'`, sha, idx))
			}
		}
		if _, err := c.Batch(ctx, stmts...); err != nil {
			return st, fmt.Errorf("db: compact after %s/%d: %w", afterSha, afterIdx, err)
		}
		if opts.VacuumEvery > 0 && batch%opts.VacuumEvery == 0 {
			c.vacuumInto(ctx, &st)
		}
		if opts.Progress != nil {
			opts.Progress(st)
		}
	}
	if opts.Full {
		if err := c.vacuum(ctx, "VACUUM (FULL) blob_chunks"); err != nil {
			st.VacuumErr = err
		} else {
			st.Vacuumed++
		}
	} else {
		c.vacuumInto(ctx, &st)
	}
	if st.StoredAfter, st.DiskAfter, err = c.chunkSizes(ctx); err != nil {
		return st, err
	}
	return st, nil
}

func (c *Client) vacuumInto(ctx context.Context, st *CompactStats) {
	if err := c.VacuumBlobs(ctx); err != nil {
		st.VacuumErr = err
		return
	}
	st.Vacuumed++
}

// VacuumBlobs runs VACUUM on blob_chunks. VACUUM cannot run inside a transaction block, so on a client scoped to a
// schema (which wraps every call in one) it fails; that is reported, not hidden. A plain VACUUM makes dead space
// reusable and trims empty pages at the end of the table; it does not return a table's interior to the OS.
func (c *Client) VacuumBlobs(ctx context.Context) error { return c.vacuum(ctx, "VACUUM blob_chunks") }

func (c *Client) vacuum(ctx context.Context, stmt string) error {
	if c.cfg.Schema != "" {
		return errors.New("db: VACUUM cannot run on a schema-scoped client (it needs a statement outside a transaction)")
	}
	_, err := c.Do(ctx, S(stmt))
	return err
}

func (c *Client) chunkSizes(ctx context.Context) (stored, disk int64, err error) {
	row, err := c.QueryRow(ctx, `SELECT coalesce(sum(octet_length(data)), 0)::bigint, pg_total_relation_size('blob_chunks'::regclass)::bigint FROM blob_chunks`)
	if err != nil {
		return 0, 0, err
	}
	return stored, disk, row.Scan(&stored, &disk)
}
