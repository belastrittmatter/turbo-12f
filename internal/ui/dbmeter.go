package ui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// heavyRequestBytes is how much of the database one API request may read before the server logs it. Neon's free plan
// meters transfer, so a request that reads this much shows up in the logs (Vercel's, on the cloud factory) while the
// ordinary ones, tens of KB each, do not fill them.
const heavyRequestBytes = 256 << 10

type dbMetering struct {
	meter    *db.Meter
	stop     context.CancelFunc
	done     sync.WaitGroup
	inflight atomic.Int64
	started  atomic.Int64
}

func (s *Server) startDBMeter() {
	if s.Home.DB == nil || s.dbm.meter != nil {
		return
	}
	s.dbm.meter = db.NewMeter(s.Home.DB, db.SourceUI)
	ctx, stop := context.WithCancel(context.Background())
	s.dbm.stop = stop
	s.dbm.done.Go(func() { s.dbm.meter.Run(ctx) })
}

func (s *Server) stopDBMeter() {
	if s.dbm.stop != nil {
		s.dbm.stop()
		s.dbm.done.Wait()
	}
}

// metered logs an API request that read a lot from the database and, at most once a minute, saves the process's
// transfer. A cloud function can be frozen between requests, so the minute loop alone would not run there: the request
// that finds the minute over does the write, after its handler is done.
//
// The counts are the Client's, shared by every request and background loop of the process: a request that overlapped
// another is logged as shared, its figure an upper bound.
func (s *Server) metered(next http.Handler) http.Handler {
	m := &s.dbm
	if m.meter == nil {
		return next
	}
	c := s.Home.DB
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		bytes0, calls0 := c.Bytes(), c.Calls()
		seq, running := m.started.Add(1), m.inflight.Add(1)
		next.ServeHTTP(w, r)
		m.inflight.Add(-1)
		if read := c.Bytes() - bytes0; read > heavyRequestBytes && s.Log != nil {
			shared := ""
			if running > 1 || m.started.Load() != seq {
				shared = " (shared with other requests)"
			}
			route := r.Pattern
			if route == "" {
				route = r.Method + " " + r.URL.Path
			}
			fmt.Fprintf(s.Log, "t12 ui: db heavy request %s: %d calls, %d KB%s\n", route, c.Calls()-calls0, read>>10, shared)
		}
		m.meter.FlushDue(context.WithoutCancel(r.Context()))
	})
}
