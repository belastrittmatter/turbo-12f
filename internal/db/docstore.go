package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrRevMismatch: a document write expected a revision that is no longer current.
var ErrRevMismatch = errors.New("db: document revision changed")

// Any and Absent are the special expected revisions of PutDoc.
const (
	// Any writes whatever is there (a blind upsert).
	Any int64 = -1
	// Absent writes only if the document does not exist yet.
	Absent int64 = 0
)

// Doc is one row of documents: small mutable JSON with a revision for optimistic concurrency.
type Doc struct {
	Kind      string
	Key       string
	Rev       int64
	Data      json.RawMessage
	UpdatedAt time.Time
}

// Decode unmarshals the document into v.
func (d Doc) Decode(v any) error { return json.Unmarshal(d.Data, v) }

const docCols = `kind, key, rev, doc, updated_at`

func scanDoc(r Row) (Doc, error) {
	var d Doc
	return d, r.Scan(&d.Kind, &d.Key, &d.Rev, &d.Data, &d.UpdatedAt)
}

// GetDoc reads one document; ErrNotFound if there is none.
func (c *Client) GetDoc(ctx context.Context, kind, key string) (Doc, error) {
	row, err := c.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE kind = $1 AND key = $2`, kind, key)
	if err != nil {
		return Doc{}, err
	}
	return scanDoc(row)
}

// PutDoc writes v (marshalled as JSON) as the document kind/key and returns it with its new revision. ifRev is
// the revision the caller read, Absent to require that the document is new, or Any to overwrite. A mismatch is
// ErrRevMismatch. PutDoc with Any is idempotent and retried; the others are not.
func (c *Client) PutDoc(ctx context.Context, kind, key string, v any, ifRev int64) (Doc, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return Doc{}, err
	}
	var st Stmt
	switch {
	case ifRev == Any:
		st = Idem(`
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
RETURNING `+docCols, kind, key, json.RawMessage(raw))
	case ifRev == Absent:
		st = S(`
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO NOTHING
RETURNING `+docCols, kind, key, json.RawMessage(raw))
	default:
		st = S(`
UPDATE documents SET doc = $3::jsonb, rev = rev + 1, updated_at = now()
WHERE kind = $1 AND key = $2 AND rev = $4
RETURNING `+docCols, kind, key, json.RawMessage(raw), ifRev)
	}
	res, err := c.Do(ctx, st)
	if err != nil {
		return Doc{}, err
	}
	if res.Len() == 0 {
		return Doc{}, fmt.Errorf("%w: %s/%s", ErrRevMismatch, kind, key)
	}
	return scanDoc(res.Row(0))
}

// maxDocAttempts bounds UpdateDoc's retries of a lost race.
const maxDocAttempts = 16

// UpdateDoc is a read-modify-write of one document without a lock: fn gets the current JSON (exists false and
// nil when there is none) and returns the new value; if another writer got in between, fn runs again on the
// fresh value, so fn must be pure. It replaces "take the flock, load, change, save".
func (c *Client) UpdateDoc(ctx context.Context, kind, key string, fn func(cur json.RawMessage, exists bool) (any, error)) (Doc, error) {
	for attempt := 0; ; attempt++ {
		cur, err := c.GetDoc(ctx, kind, key)
		exists := err == nil
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Doc{}, err
		}
		next, err := fn(cur.Data, exists)
		if err != nil {
			return Doc{}, err
		}
		rev := Absent
		if exists {
			rev = cur.Rev
		}
		d, err := c.PutDoc(ctx, kind, key, next, rev)
		if !errors.Is(err, ErrRevMismatch) {
			return d, err
		}
		if attempt+1 >= maxDocAttempts {
			return Doc{}, fmt.Errorf("db: update %s/%s: %w after %d attempts", kind, key, err, attempt+1)
		}
		if err := sleepJitter(ctx, attempt); err != nil {
			return Doc{}, err
		}
	}
}

// ListDocs lists the documents of a kind whose key starts with prefix, ordered by key.
func (c *Client) ListDocs(ctx context.Context, kind, prefix string) ([]Doc, error) {
	res, err := c.Query(ctx, `SELECT `+docCols+` FROM documents WHERE kind = $1 AND starts_with(key, $2) ORDER BY key`, kind, prefix)
	if err != nil {
		return nil, err
	}
	return Collect(res, scanDoc)
}

// DeleteDoc removes a document; deleting one that is not there is not an error.
func (c *Client) DeleteDoc(ctx context.Context, kind, key string) error {
	_, err := c.ExecIdem(ctx, `DELETE FROM documents WHERE kind = $1 AND key = $2`, kind, key)
	return err
}

// LogEntry is one line of a plain append-only log (table log_entries).
type LogEntry struct {
	ID   int64
	At   time.Time
	Line json.RawMessage
}

// AppendLog appends v as one JSON line of stream and returns its id. It is not retried: a repeat would add a
// second line. Streams that must not lose or duplicate a line across a lost response use a hash-chained event
// stream instead.
func (c *Client) AppendLog(ctx context.Context, stream string, v any) (int64, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	res, err := c.Exec(ctx, `INSERT INTO log_entries (stream, line) VALUES ($1, $2::jsonb) RETURNING id`, stream, json.RawMessage(raw))
	if err != nil {
		return 0, err
	}
	var id int64
	return id, res.Row(0).Scan(&id)
}

// ReadLog returns the lines of stream with id > after, oldest first; limit <= 0 means all.
func (c *Client) ReadLog(ctx context.Context, stream string, after int64, limit int) ([]LogEntry, error) {
	q := `SELECT id, at, line FROM log_entries WHERE stream = $1 AND id > $2 ORDER BY id`
	args := []any{stream, after}
	if limit > 0 {
		q += ` LIMIT $3`
		args = append(args, limit)
	}
	res, err := c.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return Collect(res, func(r Row) (LogEntry, error) {
		var e LogEntry
		return e, r.Scan(&e.ID, &e.At, &e.Line)
	})
}

func sleepJitter(ctx context.Context, attempt int) error {
	t := time.NewTimer(time.Duration(5+randInt64n(20)<<min(attempt, 5)) * time.Millisecond)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
