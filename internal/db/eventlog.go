package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var ErrChainConflict = errors.New("db: event log head moved")

type EventRow struct {
	Seq  int64
	Prev string
	Hash string
	Line []byte
}

type EventHead struct {
	Seq  int64
	Hash string
}

func (c *Client) AppendEvent(ctx context.Context, stream, genesis string, e EventRow) error {
	if e.Seq < 1 {
		return fmt.Errorf("db: event seq %d: seq starts at 1", e.Seq)
	}
	res, err := c.Exec(ctx, `
INSERT INTO events (stream, seq, prev_hash, hash, line, doc)
SELECT $1::text, $2::bigint, $3::text, $4::text, $5::bytea, convert_from($5::bytea, 'UTF8')::jsonb
WHERE CASE WHEN $2::bigint = 1 THEN $3::text = $6::text
           ELSE EXISTS (SELECT 1 FROM events WHERE stream = $1::text AND seq = $2::bigint - 1 AND hash = $3::text) END`,
		stream, e.Seq, e.Prev, e.Hash, e.Line, genesis)
	if IsUnique(err, "") {
		return ErrChainConflict
	}
	if err != nil {
		return err
	}
	if res.Affected == 0 {
		return ErrChainConflict
	}
	return nil
}

func (c *Client) EventHead(ctx context.Context, stream string) (EventHead, error) {
	res, err := c.Query(ctx, `SELECT seq, hash FROM events WHERE stream = $1 ORDER BY seq DESC LIMIT 1`, stream)
	if err != nil {
		return EventHead{}, err
	}
	if res.Len() == 0 {
		return EventHead{}, nil
	}
	var h EventHead
	return h, res.Row(0).Scan(&h.Seq, &h.Hash)
}

const maxChainAttempts = 12

func (c *Client) AppendChained(ctx context.Context, stream, genesis string, build func(seq int64, prev string) (EventRow, error)) (EventRow, error) {
	for attempt := 0; ; attempt++ {
		head, err := c.EventHead(ctx, stream)
		if err != nil {
			return EventRow{}, err
		}
		prev := head.Hash
		if head.Seq == 0 {
			prev = genesis
		}
		row, err := build(head.Seq+1, prev)
		if err != nil {
			return EventRow{}, err
		}
		row.Seq, row.Prev = head.Seq+1, prev
		err = c.AppendEvent(ctx, stream, genesis, row)
		if !errors.Is(err, ErrChainConflict) {
			return row, err
		}
		if attempt+1 >= maxChainAttempts {
			return EventRow{}, fmt.Errorf("db: append to %s: %w after %d attempts", stream, err, attempt+1)
		}
		wait := time.Duration(5+rand.IntN(20)<<min(attempt, 5)) * time.Millisecond
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return EventRow{}, ctx.Err()
		}
	}
}

const eventPage = 500

func (c *Client) ReadEvents(ctx context.Context, stream string, after int64, limit int) ([]EventRow, error) {
	var out []EventRow
	for limit <= 0 || len(out) < limit {
		page := eventPage
		if limit > 0 {
			page = min(page, limit-len(out))
		}
		res, err := c.Query(ctx, `SELECT seq, prev_hash, hash, convert_from(line, 'UTF8') FROM events WHERE stream = $1 AND seq > $2 ORDER BY seq LIMIT $3`,
			stream, after, page)
		if err != nil {
			return nil, err
		}
		rows, err := Collect(res, func(r Row) (EventRow, error) {
			var e EventRow
			return e, r.Scan(&e.Seq, &e.Prev, &e.Hash, &e.Line)
		})
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < page {
			break
		}
		after = rows[len(rows)-1].Seq
	}
	return out, nil
}

func (c *Client) EventLines(ctx context.Context, stream string, after int64, limit int) ([]EventRow, error) {
	var out []EventRow
	for limit <= 0 || len(out) < limit {
		page := eventPage
		if limit > 0 {
			page = min(page, limit-len(out))
		}
		res, err := c.Query(ctx, `SELECT seq, convert_from(line, 'UTF8') FROM events WHERE stream = $1 AND seq > $2 ORDER BY seq LIMIT $3`,
			stream, after, page)
		if err != nil {
			return nil, err
		}
		rows, err := Collect(res, func(r Row) (EventRow, error) {
			var e EventRow
			return e, r.Scan(&e.Seq, &e.Line)
		})
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < page {
			break
		}
		after = rows[len(rows)-1].Seq
	}
	return out, nil
}

func (c *Client) EventStreams(ctx context.Context, prefix string) ([]string, error) {
	res, err := c.Query(ctx, `SELECT DISTINCT stream FROM events WHERE starts_with(stream, $1) ORDER BY stream`, prefix)
	if err != nil {
		return nil, err
	}
	return Collect(res, func(r Row) (string, error) {
		var s string
		return s, r.Scan(&s)
	})
}

func (c *Client) PurgeEvents(ctx context.Context, stream string) error {
	_, err := c.Batch(ctx,
		S(`SELECT set_config('t12.purge', 'on', true)`),
		S(`DELETE FROM events WHERE stream = $1`, stream))
	return err
}

func ChainHash(line []byte) (string, error) {
	var m map[string]any
	if err := store.Decode(line, &m); err != nil {
		return "", err
	}
	if m == nil {
		return "", errors.New("event line is not a JSON object")
	}
	delete(m, "hash")
	data, err := store.Canonical(m)
	if err != nil {
		return "", err
	}
	return store.SHA256(data), nil
}

func VerifyChain(rows []EventRow, genesis string) []string {
	var problems []string
	prev := genesis
	for i, r := range rows {
		n := i + 1
		if r.Seq != int64(n) {
			problems = append(problems, fmt.Sprintf("event %d has seq %d", n, r.Seq))
		}
		if r.Prev != prev {
			problems = append(problems, fmt.Sprintf("event %d does not link to the event before it", n))
		}
		var in struct {
			Seq  json.Number `json:"seq"`
			Prev string      `json:"prev"`
			Hash string      `json:"hash"`
		}
		if err := store.Decode(r.Line, &in); err != nil {
			problems = append(problems, fmt.Sprintf("event %d is not JSON: %v", n, err))
		} else if in.Seq.String() != strconv.Itoa(n) || in.Prev != r.Prev || in.Hash != r.Hash {
			problems = append(problems, fmt.Sprintf("event %d: the line and its seq/prev/hash disagree", n))
		}
		if want, err := ChainHash(r.Line); err != nil || want != r.Hash {
			problems = append(problems, fmt.Sprintf("event %d was edited (hash mismatch)", n))
		}
		prev = r.Hash
	}
	return problems
}
