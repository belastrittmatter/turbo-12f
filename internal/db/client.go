package db

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// traceEnv names a file every process appends one line to per database response: its bytes, the command that read it
// and the statement. Unset, nothing is traced. It answers "which statement spends Neon's transfer" for one run or one
// test, across every process it spawns.
const traceEnv = "T12_DB_TRACE"

var trace = sync.OnceValue(func() *os.File {
	path := os.Getenv(traceEnv)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		slog.Warn("db trace not written", "path", path, "err", err)
		return nil
	}
	return f
})

// traceProc is the command a trace line is for: the binary and its first word ("t12 run", "t12-ui").
var traceProc = sync.OnceValue(func() string {
	p := filepath.Base(os.Args[0])
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		p += " " + os.Args[1]
	}
	return p
})

// Stmt is one SQL statement with its parameters ($1, $2, ...).
type Stmt struct {
	SQL  string
	Args []any
	// Idempotent says applying the statement twice leaves the same state as applying it once (an upsert,
	// a delete by key, a read), so a transient failure may be retried even though the first attempt may
	// have committed.
	Idempotent bool
}

// S is a statement that is never retried.
func S(sql string, args ...any) Stmt { return Stmt{SQL: sql, Args: args} }

// Idem is a statement that is safe to retry.
func Idem(sql string, args ...any) Stmt { return Stmt{SQL: sql, Args: args, Idempotent: true} }

// Client talks to Neon's HTTPS SQL endpoint. It is safe for concurrent use.
type Client struct {
	cfg   Config
	http  *http.Client
	calls *atomic.Int64
	bytes *atomic.Int64
	memo  *sync.Map
}

// Memo returns the value this Client keeps under key, making it with mk the first time. A cache that is only valid for
// one database (and one schema) lives here, so it is dropped with the Client and cannot leak between them.
func (c *Client) Memo(key string, mk func() any) any {
	if v, ok := c.memo.Load(key); ok {
		return v
	}
	v, _ := c.memo.LoadOrStore(key, mk())
	return v
}

// Calls is how many HTTPS requests this Client has started (a retry is not counted again). Tests use it to hold a page
// to a bounded number of round trips.
func (c *Client) Calls() int64 { return c.calls.Load() }

// Bytes is how many response body bytes this Client has read from the database, every attempt of every call, errors
// included: Neon meters what it sends, and a retried read sends again. Like Calls it is shared with every WithSchema
// Client.
func (c *Client) Bytes() int64 { return c.bytes.Load() }

// New builds a Client from cfg. It does not contact the database.
func New(cfg Config) (*Client, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 64
	tr.MaxIdleConnsPerHost = 32
	if sock, ok := strings.CutPrefix(cfg.Endpoint, "unix://"); ok {
		// A broker on the host (broker.go) answers on a unix socket.
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}
		cfg.Endpoint = "http://" + brokerHost + "/sql"
	}
	return &Client{cfg: cfg, http: &http.Client{Transport: tr}, calls: new(atomic.Int64), bytes: new(atomic.Int64), memo: new(sync.Map)}, nil
}

// WithSchema returns a Client that shares this one's transport and scopes every request to schema.
func (c *Client) WithSchema(schema string) (*Client, error) {
	cfg := c.cfg
	cfg.Schema = schema
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, http: c.http, calls: c.calls, bytes: c.bytes, memo: new(sync.Map)}, nil
}

// Schema is the schema this Client is scoped to, or "" for the connection's default.
func (c *Client) Schema() string { return c.cfg.Schema }

// Query runs a read and returns its rows. It retries transient failures, so it must not carry a write
// that is not idempotent: use Exec for that.
func (c *Client) Query(ctx context.Context, sql string, args ...any) (*Result, error) {
	return c.Do(ctx, Idem(sql, args...))
}

// QueryRow runs a read and returns its first row, or ErrNotFound.
func (c *Client) QueryRow(ctx context.Context, sql string, args ...any) (Row, error) {
	res, err := c.Query(ctx, sql, args...)
	if err != nil {
		return Row{}, err
	}
	if res.Len() == 0 {
		return Row{}, ErrNotFound
	}
	return res.Row(0), nil
}

// Exec runs a write once; a transient failure is returned, never retried.
func (c *Client) Exec(ctx context.Context, sql string, args ...any) (*Result, error) {
	return c.Do(ctx, S(sql, args...))
}

// ExecIdem runs a write that is safe to repeat (an upsert, a delete by key), retrying transient failures.
func (c *Client) ExecIdem(ctx context.Context, sql string, args ...any) (*Result, error) {
	return c.Do(ctx, Idem(sql, args...))
}

// Do runs one statement, retrying only if it is Idempotent.
func (c *Client) Do(ctx context.Context, st Stmt) (*Result, error) {
	res, err := c.run(ctx, []Stmt{st}, BatchOptions{}, false)
	if err != nil {
		return nil, err
	}
	return res[0], nil
}

// BatchOptions tunes a transaction.
type BatchOptions struct {
	// Isolation is "ReadUncommitted", "ReadCommitted", "RepeatableRead" or "Serializable"; empty is the server default.
	Isolation string
	ReadOnly  bool
}

// Batch runs stmts as one transaction: all take effect or none do. It is retried, as a whole, only when every
// statement is Idempotent. Results are in statement order.
func (c *Client) Batch(ctx context.Context, stmts ...Stmt) ([]*Result, error) {
	return c.BatchWith(ctx, BatchOptions{}, stmts...)
}

// BatchWith is Batch with transaction options.
func (c *Client) BatchWith(ctx context.Context, opts BatchOptions, stmts ...Stmt) ([]*Result, error) {
	if len(stmts) == 0 {
		return nil, nil
	}
	return c.run(ctx, stmts, opts, true)
}

type wireQuery struct {
	Query  string    `json:"query"`
	Params []*string `json:"params"`
}

type wireField struct {
	Name       string `json:"name"`
	DataTypeID uint32 `json:"dataTypeID"`
}

type wireResult struct {
	Command  string      `json:"command"`
	RowCount *int64      `json:"rowCount"`
	Fields   []wireField `json:"fields"`
	Rows     [][]*string `json:"rows"`
}

func (w wireResult) result() *Result {
	r := &Result{Command: w.Command, rows: w.Rows}
	for _, f := range w.Fields {
		r.Columns = append(r.Columns, f.Name)
		r.types = append(r.types, f.DataTypeID)
	}
	if w.RowCount != nil {
		r.Affected = *w.RowCount
	} else {
		r.Affected = int64(len(w.Rows))
	}
	return r
}

type wireError struct {
	Message    string `json:"message"`
	Code       string `json:"code"`
	Detail     string `json:"detail"`
	Hint       string `json:"hint"`
	Constraint string `json:"constraint"`
	Table      string `json:"table"`
	Column     string `json:"column"`
	Retryable  bool   `json:"neon:retryable"`
}

func (c *Client) run(ctx context.Context, stmts []Stmt, opts BatchOptions, batch bool) ([]*Result, error) {
	c.calls.Add(1)
	scoped := c.cfg.Schema != ""
	queries := make([]wireQuery, 0, len(stmts)+1)
	idempotent := true
	if scoped {
		queries = append(queries, wireQuery{Query: `SET LOCAL search_path TO "` + c.cfg.Schema + `"`, Params: []*string{}})
	}
	for _, st := range stmts {
		q := wireQuery{Query: st.SQL, Params: make([]*string, len(st.Args))}
		for i, a := range st.Args {
			p, err := Arg(a)
			if err != nil {
				return nil, fmt.Errorf("db: parameter $%d: %w", i+1, err)
			}
			q.Params[i] = p
		}
		queries = append(queries, q)
		idempotent = idempotent && st.Idempotent
	}
	asBatch := batch || scoped
	var body []byte
	var err error
	if asBatch {
		body, err = json.Marshal(struct {
			Queries []wireQuery `json:"queries"`
		}{queries})
	} else {
		body, err = json.Marshal(queries[0])
	}
	if err != nil {
		return nil, err
	}
	var label string
	if trace() != nil {
		label = brief(stmts)
	}
	started := time.Now()
	var results []*Result
	attempts := 0
	for {
		attempts++
		results, err = c.attempt(ctx, body, label, asBatch, scoped, len(stmts), opts)
		if err == nil || !idempotent || attempts > c.cfg.Retries || ctx.Err() != nil || !errors.Is(err, ErrTransient) {
			break
		}
		delay := c.cfg.Backoff << (attempts - 1)
		delay += time.Duration(rand.Int64N(int64(delay)/2 + 1))
		c.cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "db retry", slog.String("sql", brief(stmts)), slog.Int("attempt", attempts),
			slog.Duration("wait", delay), slog.String("err", err.Error()))
		select {
		case <-time.After(delay):
		case <-ctx.Done():
		}
	}
	attrs := []slog.Attr{slog.String("sql", brief(stmts)), slog.Int("stmts", len(stmts)), slog.Duration("took", time.Since(started)), slog.Int("attempts", attempts)}
	if err != nil {
		var de *Error
		if errors.As(err, &de) {
			attrs = append(attrs, slog.String("code", de.Code))
		}
		attrs = append(attrs, slog.String("err", err.Error()))
		c.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "db error", attrs...)
		return nil, err
	}
	if len(results) > 0 {
		attrs = append(attrs, slog.Int64("rows", results[len(results)-1].Affected))
	}
	c.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "db", attrs...)
	return results, nil
}

func (c *Client) attempt(ctx context.Context, body []byte, label string, asBatch, scoped bool, want int, opts BatchOptions) ([]*Result, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Neon-Connection-String", c.cfg.URL)
	req.Header.Set("Neon-Raw-Text-Output", "true")
	req.Header.Set("Neon-Array-Mode", "true")
	if opts.Isolation != "" {
		req.Header.Set("Neon-Batch-Isolation-Level", opts.Isolation)
	}
	if opts.ReadOnly {
		req.Header.Set("Neon-Batch-Read-Only", "true")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &transportError{scrub(err)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	c.bytes.Add(int64(len(data)))
	if f := trace(); f != nil {
		_, _ = fmt.Fprintf(f, "%d\t%s\t%s\n", len(data), traceProc(), label)
	}
	if err != nil {
		return nil, &transportError{scrub(err)}
	}
	if resp.StatusCode != http.StatusOK {
		e := &Error{Status: resp.StatusCode}
		var we wireError
		if json.Unmarshal(data, &we) == nil && we.Message != "" {
			e.Message, e.Code, e.Detail, e.Hint = we.Message, we.Code, we.Detail, we.Hint
			e.Constraint, e.Table, e.Column, e.Retryable = we.Constraint, we.Table, we.Column, we.Retryable
		} else {
			e.Message = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 200)])))
		}
		return nil, e
	}
	var wrs []wireResult
	if asBatch {
		var out struct {
			Results []wireResult `json:"results"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("db: bad response: %w", err)
		}
		wrs = out.Results
	} else {
		var one wireResult
		if err := json.Unmarshal(data, &one); err != nil {
			return nil, fmt.Errorf("db: bad response: %w", err)
		}
		wrs = []wireResult{one}
	}
	if scoped && len(wrs) > 0 {
		wrs = wrs[1:]
	}
	if len(wrs) != want {
		return nil, fmt.Errorf("db: sent %d statements, got %d results", want, len(wrs))
	}
	out := make([]*Result, len(wrs))
	for i, w := range wrs {
		out[i] = w.result()
	}
	return out, nil
}

// scrub drops the URL net/http puts in its errors, keeping the cause.
func scrub(err error) error {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) {
		if inner := ue.Unwrap(); inner != nil && strings.Contains(err.Error(), "Post ") {
			return inner
		}
	}
	return err
}

func brief(stmts []Stmt) string {
	s := strings.Join(strings.Fields(stmts[0].SQL), " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	if len(stmts) > 1 {
		s += fmt.Sprintf(" (+%d more)", len(stmts)-1)
	}
	return s
}

func randInt64n(n int64) int64 { return rand.Int64N(n) }
