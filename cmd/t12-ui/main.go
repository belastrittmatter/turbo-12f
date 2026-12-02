package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/docschat"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

var (
	buildCommit = ""
	buildTime   = ""
)

func resolvedCommit() string {
	if buildCommit != "" {
		return buildCommit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				return s.Value
			}
		}
	}
	return ""
}

func main() {
	if err := envfile.Load(envfile.Path()); err != nil {
		fmt.Fprintln(os.Stderr, "t12 ui:", err)
		os.Exit(1)
	}
	stop := metrics.StartFromEnv()
	code := run(os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

const inboxFirstLook = 20 * time.Second

func run(args []string, stdout, stderr io.Writer) int {
	return runWithContext(context.Background(), args, stdout, stderr)
}

type uiMode uint8

const (
	modeServe uiMode = iota
	modeServeDir
	modeCheckActivity
	modeBootstrap
	modeStatus
	modeDrain
	modeShutdown
)

func runWithContext(baseCtx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("t12-ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	home := fs.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	addr := fs.String("addr", "127.0.0.1:8790", "address to listen on (keep it on localhost; a tunnel brings people in)")
	base := fs.String("url", "", "the address people open; empty is http://ADDR")
	trustTailscaleFlag := fs.Bool("trust-tailscale", false, "trust Tailscale-User-Login from loopback (default: auto when --url is https://*.ts.net)")
	bootstrap := fs.Bool("bootstrap", false, "print a one-time Operator link and exit")
	adminSocket := fs.String("admin-socket", "", "unix socket path for status/drain/shutdown (default $T12_ADMIN_SOCKET or <home>/admin.sock)")
	statusFlag := fs.Bool("status", false, "print local server idle/build status as JSON and exit")
	drainFlag := fs.Bool("drain", false, "drain an idle local server (exit 0 drained, 3 busy, 1 error)")
	waitPreview := fs.Bool("wait-preview", false, "treat a running preview as busy for --status or --drain")
	hold := fs.Duration("hold", 0, "how long an unconfirmed --drain holds the lock before cancelling and resuming (0 shuts down immediately)")
	shutdownFlag := fs.Bool("shutdown", false, "shut down a drained local server and wait for it to exit")
	checkActivity := fs.Bool("check-activity", false, "check whether active.lock is held by a CLI command (exit 0 idle, 3 busy, 1 error)")
	serveDir := fs.String("serve-dir", "", "serve a static directory (such as docs-out) on --addr and exit on signal")
	docsDir := fs.String("docs-dir", os.Getenv("T12_DOCS_DIR"), "documentation directory for /api/docs-chat (default $T12_DOCS_DIR)")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(stderr, "usage: t12-ui [--home DIR] [--addr HOST:PORT] [--url URL] [--trust-tailscale] [--docs-dir DIR] [--bootstrap] [--status | --drain [--hold DUR] [--wait-preview] | --shutdown | --check-activity | --serve-dir DIR]")
		return 2
	}
	mode := modeServe
	modes := 0
	for _, entry := range []struct {
		on bool
		m  uiMode
	}{
		{*serveDir != "", modeServeDir},
		{*checkActivity, modeCheckActivity},
		{*bootstrap, modeBootstrap},
		{*statusFlag, modeStatus},
		{*drainFlag, modeDrain},
		{*shutdownFlag, modeShutdown},
	} {
		if entry.on {
			modes++
			mode = entry.m
		}
	}
	if modes > 1 {
		fmt.Fprintln(stderr, "t12 ui: choose at most one of --bootstrap, --status, --drain, --shutdown, --check-activity, or --serve-dir")
		return 2
	}
	if mode == modeServeDir {
		return runStaticDir(baseCtx, *serveDir, *docsDir, *addr, stdout, stderr)
	}
	resolvedHome, err := record.ResolveHome(*home)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	*home = resolvedHome
	if mode == modeCheckActivity {
		return runCheckActivity(baseCtx, *home, stderr)
	}
	sockPath := *adminSocket
	if sockPath == "" {
		sockPath = ui.AdminSocketPath(*home)
	}
	if mode == modeStatus || mode == modeDrain || mode == modeShutdown {
		return runAdminClient(mode, sockPath, *waitPreview, *hold, stdout, stderr)
	}
	if *base == "" {
		*base = "http://" + *addr
	}
	trustSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "trust-tailscale" {
			trustSet = true
		}
	})
	trustTailscale := *trustTailscaleFlag
	if !trustSet {
		if v := strings.TrimSpace(os.Getenv("T12_TRUST_TAILSCALE")); v != "" {
			trustTailscale = v == "1" || strings.EqualFold(v, "true")
		} else {
			trustTailscale = isTailscaleURL(*base)
		}
	}
	client, err := schema.Open(baseCtx)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	h, err := record.Open(client, *home)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	acc := access.Open(h.DB)
	if mode == modeBootstrap {
		return printBootstrap(acc, *base, stdout, stderr)
	}
	st, err := acc.Read()
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	if !st.HasOperator() {
		if ui.Local(*base) {
			fmt.Fprintf(stdout, "No Operator yet. Open %s on this machine: the first person to sign up becomes the Operator. Or open this link:\n", *base)
		} else {
			fmt.Fprintln(stdout, "No Operator yet. Open this link to become the first one:")
		}
		if code := printBootstrap(acc, *base, stdout, stderr); code != 0 {
			return code
		}
	}
	t12, err := sibling("t12")
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(baseCtx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	chat, err := chatdb.Open(os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	feedback, err := feedbackdb.Open(os.Getenv, h.DB)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	srv := &ui.Server{
		Chat: chat, Feedback: feedback, Home: h, Access: acc, BaseURL: *base, TrustTailscale: trustTailscale, Mail: mailer(os.Getenv), GitHub: ui.GitHubOAuthFromEnv(os.Getenv), Log: stderr, T12: t12,
		BuildCommit: resolvedCommit(), BuildTime: buildTime, NoSummaryStore: os.Getenv("T12_UI_SUMMARY_STORE") == "off", StartedAt: time.Now().UTC(), OnShutdown: stop,
	}
	closeAdmin, err := srv.StartAdmin(sockPath)
	if err != nil {
		srv.Close()
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		closeAdmin()
		srv.Close()
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	sweepStaleCheckouts(h, stderr)
	handler := uiHTTPHandler(srv, *docsDir, stderr)
	if trustTailscale {
		fmt.Fprintf(stdout, "t12 ui on %s (people open %s, tailscale auto-login on)\n", l.Addr(), *base)
	} else {
		fmt.Fprintf(stdout, "t12 ui on %s (people open %s)\n", l.Addr(), *base)
	}
	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	inboxDone := make(chan struct{})
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shut)
		srv.Close()
		<-inboxDone
		closeAdmin()
	}()
	go func() {
		defer close(inboxDone)
		tick := time.NewTicker(ui.InboxEvery)
		defer tick.Stop()
		select {
		case <-ctx.Done():
			return
		case <-time.After(inboxFirstLook):
		}
		for {
			if ctx.Err() != nil {
				return
			}
			if err := srv.MailInbox(); err != nil {
				fmt.Fprintf(stderr, "t12 ui: inbox mail: %v\n", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	code := 0
	if err := httpSrv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		code = 1
	}
	stop()
	<-closed
	return code
}

func uiHTTPHandler(srv *ui.Server, docsDir string, warn io.Writer) http.Handler {
	docsChat := docschat.LoadHandler(docsDir, ui.Local(srv.BaseURL), false, strings.HasPrefix(strings.ToLower(srv.BaseURL), "https://"), sessionAuthorizer(srv.Access), warn)
	return docschat.Wrap(docsChat, srv.Handler())
}

func sessionAuthorizer(acc access.Store) func(*http.Request) (int, string) {
	return func(r *http.Request) (int, string) {
		c, err := r.Cookie(ui.CookieName)
		if err != nil {
			return http.StatusUnauthorized, "sign in"
		}
		_, ok, err := acc.User(c.Value)
		if err != nil {
			return http.StatusInternalServerError, "something went wrong"
		}
		if !ok {
			return http.StatusUnauthorized, "sign in"
		}
		return 0, ""
	}
}

func isTailscaleURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".ts.net")
}

func sweepStaleCheckouts(h record.Home, stderr io.Writer) {
	rel, busy, err := h.TryExclusiveActivity()
	if err == nil && !busy {
		defer rel()
		if _, serr := sandbox.SweepIdleCheckouts(h.Dir); serr != nil {
			fmt.Fprintf(stderr, "t12 ui: sweep checkouts: %v\n", serr)
		}
		return
	}
	if _, serr := sandbox.SweepCheckouts(h.Dir, sandbox.StaleCheckoutAge); serr != nil {
		fmt.Fprintf(stderr, "t12 ui: sweep checkouts: %v\n", serr)
	}
}

func printBootstrap(acc access.Store, base string, stdout, stderr io.Writer) int {
	t, err := acc.Bootstrap()
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s/link?b=1&t=%s\n(it works once, for 15 minutes)\n", strings.TrimRight(base, "/"), t)
	return 0
}

func mailer(getenv func(string) string) func(to, subject, body string) error {
	addr, from := getenv("T12_SMTP_ADDR"), getenv("T12_SMTP_FROM")
	if addr == "" || from == "" {
		return nil
	}
	host, _, _ := net.SplitHostPort(addr)
	var auth smtp.Auth
	if user := getenv("T12_SMTP_USER"); user != "" {
		auth = smtp.PlainAuth("", user, getenv("T12_SMTP_PASSWORD"), host)
	}
	return func(to, subject, body string) error {
		if strings.ContainsAny(to+subject, "\r\n") {
			return errors.New("a header holds a line break")
		}
		msg := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
			strings.ReplaceAll(body, "\n", "\r\n")
		// smtp.SendMail has no timeout: a stuck send is abandoned, and its goroutine ends with the connection.
		done := make(chan error, 1)
		go func() { done <- smtp.SendMail(addr, auth, from, []string{to}, []byte(msg)) }()
		select {
		case err := <-done:
			return err
		case <-time.After(30 * time.Second):
			return errors.New("the mail server did not answer in 30 s")
		}
	}
}

func sibling(name string) (string, error) {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s is neither next to t12-ui nor on PATH", name)
	}
	return p, nil
}

func runAdminClient(mode uiMode, sockPath string, waitPreview bool, hold time.Duration, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch mode {
	case modeStatus:
		st, err := ui.FetchAdminStatus(ctx, sockPath, waitPreview)
		if err != nil {
			fmt.Fprintf(stderr, "t12 ui: %v\n", err)
			return 1
		}
		out, err := json.Marshal(st)
		if err != nil {
			fmt.Fprintf(stderr, "t12 ui: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(out))
		return 0
	case modeDrain:
		st, drained, err := ui.RequestAdminDrain(ctx, sockPath, waitPreview, hold)
		if err != nil {
			fmt.Fprintf(stderr, "t12 ui: %v\n", err)
			return 1
		}
		out, err := json.Marshal(st)
		if err != nil {
			fmt.Fprintf(stderr, "t12 ui: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(out))
		if !drained {
			return 3
		}
		return 0
	case modeShutdown:
		if err := ui.WaitAdminShutdown(ctx, sockPath, 15*time.Second); err != nil {
			fmt.Fprintf(stderr, "t12 ui: %v\n", err)
			return 1
		}
		return 0
	}
	return 1
}

func runCheckActivity(ctx context.Context, homeDir string, stderr io.Writer) int {
	client, err := schema.Open(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	h, err := record.Open(client, homeDir)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	if busy {
		return 3
	}
	if rel != nil {
		rel()
	}
	return 0
}

func runStaticDir(baseCtx context.Context, dir, docsDir, addr string, stdout, stderr io.Writer) int {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "t12 ui: static directory %s unavailable\n", dir)
		return 1
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		return 1
	}
	corpusDir := strings.TrimSpace(docsDir)
	if corpusDir == "" {
		corpusDir = dir
	}
	docsChat := docschat.LoadHandler(corpusDir, true, true, false, nil, stderr)
	fileServer := http.FileServer(http.Dir(dir))
	serveNotFound := func(w http.ResponseWriter, r *http.Request) {
		if data, err := os.ReadFile(filepath.Join(dir, "404.html")); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
			return
		}
		http.NotFound(w, r)
	}
	staticHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		clean := filepath.Clean("/" + r.URL.Path)
		target := filepath.Join(dir, clean)
		info, err := os.Stat(target)
		if err == nil && info.IsDir() {
			if idx, idxErr := os.Stat(filepath.Join(target, "index.html")); idxErr == nil && idx.Mode().IsRegular() {
				fileServer.ServeHTTP(w, r)
				return
			}
		} else if err == nil && info.Mode().IsRegular() {
			fileServer.ServeHTTP(w, r)
			return
		}
		if clean != "/" && !strings.HasSuffix(r.URL.Path, "/") {
			if htmlInfo, htmlErr := os.Stat(target + ".html"); htmlErr == nil && htmlInfo.Mode().IsRegular() {
				r2 := r.Clone(r.Context())
				u := *r.URL
				u.Path = clean + ".html"
				r2.URL = &u
				fileServer.ServeHTTP(w, r2)
				return
			}
		}
		serveNotFound(w, r)
	})
	fmt.Fprintf(stdout, "t12 docs on %s serving %s\n", l.Addr(), dir)
	ctx, stop := signal.NotifyContext(baseCtx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	httpSrv := &http.Server{
		Handler:           docschat.Wrap(docsChat, staticHandler),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shut)
	}()
	code := 0
	if err := httpSrv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "t12 ui: %v\n", err)
		code = 1
	}
	stop()
	<-closed
	return code
}
