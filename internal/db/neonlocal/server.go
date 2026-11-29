package neonlocal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/pgwire"
)

// Neon's limits on one request and one response body.
const maxBody = 64 << 20

// Config says which local Postgres the shim serves.
type Config struct {
	// Network and Addr locate the upstream server: "unix" and a socket path (the folder's .s.PGSQL.<port> file),
	// or "tcp" and a loopback host:port.
	Network, Addr string
	// MaxConns bounds the connections the shim holds open to Postgres (default 32).
	MaxConns int
	// QueryTimeout bounds one request end to end (default 2 minutes).
	QueryTimeout time.Duration
	Logger       *slog.Logger
}

// Server is an http.Handler for POST /sql.
type Server struct {
	cfg  Config
	pool *pool
}

// New builds a Server. It does not contact Postgres.
func New(cfg Config) (*Server, error) {
	switch cfg.Network {
	case "unix":
	case "tcp":
		if !LocalAddr(cfg.Addr) {
			return nil, fmt.Errorf("neonlocal: upstream %q is not on this machine; the shim speaks no TLS and serves local databases only", cfg.Addr)
		}
	default:
		return nil, fmt.Errorf("neonlocal: network %q: want unix or tcp", cfg.Network)
	}
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = 32
	}
	if cfg.QueryTimeout <= 0 {
		cfg.QueryTimeout = 2 * time.Minute
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{cfg: cfg, pool: newPool(cfg.Network, cfg.Addr, cfg.MaxConns)}, nil
}

// Close closes the idle upstream connections.
func (s *Server) Close() { s.pool.close() }

// Ping dials the upstream with the given spec string's login to prove Postgres is reachable (used by the
// command's start-up check and the readiness probe).
func (s *Server) Ping(ctx context.Context, connString string) error {
	spec, err := parseConnString(connString)
	if err != nil {
		return err
	}
	c, err := s.pool.get(ctx, spec)
	if err != nil {
		return err
	}
	s.pool.put(spec, c)
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "ok\n")
	case r.URL.Path == "/sql" && r.Method == http.MethodPost:
		s.sql(w, r)
	default:
		write(w, http.StatusNotFound, encodeMessage("t12-neon-local serves POST /sql", false))
	}
}

func write(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) sql(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	spec, err := parseConnString(r.Header.Get("Neon-Connection-String"))
	if r.Header.Get("Neon-Connection-String") == "" {
		err = errors.New("missing the Neon-Connection-String header")
	}
	if err != nil {
		write(w, http.StatusBadRequest, encodeMessage(err.Error(), false))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			write(w, http.StatusBadRequest, encodeMessage(fmt.Sprintf("request is too large (max is %d bytes)", maxBody), false))
		} else {
			write(w, http.StatusBadRequest, encodeMessage("could not read the request body: "+err.Error(), false))
		}
		return
	}
	req, err := decodeRequest(body)
	if err != nil {
		write(w, http.StatusBadRequest, encodeMessage(err.Error(), false))
		return
	}
	opts, err := parseBatchOptions(r.Header.Get("Neon-Batch-Isolation-Level"), r.Header.Get("Neon-Batch-Read-Only"), r.Header.Get("Neon-Batch-Deferrable"))
	if err != nil {
		write(w, http.StatusBadRequest, encodeMessage(err.Error(), false))
		return
	}
	rawText := r.Header.Get("Neon-Raw-Text-Output") == "true"
	arrayMode := r.Header.Get("Neon-Array-Mode") == "true"

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
	defer cancel()
	results, err := s.run(ctx, spec, req, opts)
	if err != nil {
		status, out := s.failure(err)
		s.cfg.Logger.Debug("sql failed", "stmts", len(req.queries), "status", status, "err", err, "took", time.Since(started))
		write(w, status, out)
		return
	}
	var out []byte
	if req.batch {
		out = []byte(`{"results":[`)
	}
	for i, res := range results {
		enc, err := encodeResult(res, rawText, arrayMode)
		if err != nil {
			write(w, http.StatusInternalServerError, encodeMessage(err.Error(), false))
			return
		}
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, enc...)
		if len(out) > maxBody {
			write(w, http.StatusBadRequest, encodeMessage(fmt.Sprintf("response is too large (max is %d bytes)", maxBody), false))
			return
		}
	}
	if req.batch {
		out = append(out, "]}"...)
	}
	s.cfg.Logger.Debug("sql", "stmts", len(req.queries), "batch", req.batch, "took", time.Since(started))
	write(w, http.StatusOK, out)
}

// run executes the request on one upstream connection: a single query as it is, a batch inside BEGIN … COMMIT.
func (s *Server) run(ctx context.Context, spec connSpec, req *request, opts batchOptions) (_ []*pgwire.Result, err error) {
	c, err := s.pool.get(ctx, spec)
	if err != nil {
		return nil, err
	}
	defer s.pool.put(spec, c)
	results := make([]*pgwire.Result, 0, len(req.queries))
	if !req.batch {
		res, err := c.Query(ctx, req.queries[0].sql, req.queries[0].params)
		if err != nil {
			return nil, err
		}
		return append(results, res), nil
	}
	if err := c.Simple(ctx, opts.begin()); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil && !c.Broken() && c.InTx() {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = c.Simple(rctx, "ROLLBACK")
		}
	}()
	for _, q := range req.queries {
		res, err := c.Query(ctx, q.sql, q.params)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	if err := c.Simple(ctx, "COMMIT"); err != nil {
		return nil, err
	}
	return results, nil
}

// failure maps an error onto Neon's status and body: a Postgres error is a 400 with its fields; anything else
// (Postgres unreachable, a broken connection) is a retryable 503.
func (s *Server) failure(err error) (int, []byte) {
	var pe *pgwire.Error
	if errors.As(err, &pe) {
		return http.StatusBadRequest, encodeError(pe)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout, encodeMessage("the query did not finish before the shim's timeout", false)
	}
	return http.StatusServiceUnavailable, encodeMessage("the local Postgres could not be reached: "+err.Error(), true)
}
