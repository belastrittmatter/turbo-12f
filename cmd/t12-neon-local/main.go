// Command t12-neon-local serves Neon's SQL-over-HTTP endpoint on top of a local PostgreSQL, for the factory's
// database tests (scripts/test-db.sh starts it). Production never uses it: it is reached only through the
// T12_DB_ENDPOINT override of internal/db, which refuses a non-loopback http endpoint.
//
//	t12-neon-local -listen 127.0.0.1:54329 -pg-socket ~/.local/share/t12/pg/sock -pg-port 54328
//	t12-neon-local -listen 127.0.0.1:54329 -pg-addr 127.0.0.1:54328
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/neonlocal"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "t12-neon-local: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:54329", "address to serve POST /sql on (loopback only)")
	sockDir := flag.String("pg-socket", "", "Postgres unix-socket folder; use with -pg-port")
	port := flag.Int("pg-port", 5432, "Postgres port (names the socket file under -pg-socket)")
	addr := flag.String("pg-addr", "", "Postgres host:port (loopback only), instead of -pg-socket")
	maxConns := flag.Int("max-conns", 32, "most connections held open to Postgres")
	verbose := flag.Bool("v", false, "log every request")
	flag.Parse()

	cfg := neonlocal.Config{MaxConns: *maxConns}
	switch {
	case *sockDir != "" && *addr != "":
		return errors.New("give -pg-socket or -pg-addr, not both")
	case *sockDir != "":
		cfg.Network, cfg.Addr = "unix", filepath.Join(*sockDir, ".s.PGSQL."+strconv.Itoa(*port))
	case *addr != "":
		cfg.Network, cfg.Addr = "tcp", *addr
	default:
		return errors.New("give -pg-socket or -pg-addr")
	}
	level := slog.LevelWarn
	if *verbose {
		level = slog.LevelDebug
	}
	cfg.Logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if !neonlocal.LocalAddr(*listen) {
		return fmt.Errorf("-listen %q is not a loopback address: the shim has no authentication", *listen)
	}
	srv, err := neonlocal.New(cfg)
	if err != nil {
		return err
	}
	defer srv.Close()
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "t12-neon-local: serving POST /sql on http://%s, upstream %s %s\n", l.Addr(), cfg.Network, cfg.Addr)
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	if err := hs.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
