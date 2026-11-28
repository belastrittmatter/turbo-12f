package docschat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultRateLimit     = 12
	defaultRateWindow    = time.Minute
	defaultMaxConcurrent = 3
	maxRateLimitKeys     = 4096
)

type Config struct {
	Corpus              *Corpus
	Runner              Runner
	Model               string
	Thinking            string
	MaxContextBytes     int
	Timeout             time.Duration
	KeepaliveInterval   time.Duration
	RateLimit           int
	RateWindow          time.Duration
	MaxConcurrent       int
	AllowedOrigins      []string
	AllowLocalDevOrigin bool
	TrustedProxies      []netip.Prefix
	RequireHTTPSOrigin  bool
	Authorize           func(*http.Request) (int, string)
	Now                 func() time.Time
}

func ParseTrustedProxies(raw string) []netip.Prefix {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []netip.Prefix
	for part := range strings.SplitSeq(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
		}
	}
	return out
}

func parseAllowedOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if norm, _, _, ok := normalizeOrigin(part); ok {
			out = append(out, norm)
		}
	}
	return out
}

func Wrap(chat, next http.Handler) http.Handler {
	if chat == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/docs-chat" || r.URL.Path == "/api/docs-chat/status" {
			chat.ServeHTTP(w, r)
			return
		}
		if next != nil {
			next.ServeHTTP(w, r)
		}
	})
}

func LoadHandler(dir string, allowLocalDev, mountDisabled, requireHTTPS bool, authorize func(*http.Request) (int, string), warn io.Writer) http.Handler {
	cfg := Config{
		Model:               strings.TrimSpace(os.Getenv("T12_DOCS_CHAT_MODEL")),
		Thinking:            strings.TrimSpace(os.Getenv("T12_DOCS_CHAT_THINKING")),
		AllowedOrigins:      parseAllowedOrigins(os.Getenv("T12_DOCS_CHAT_ORIGINS")),
		AllowLocalDevOrigin: allowLocalDev,
		TrustedProxies:      ParseTrustedProxies(os.Getenv("T12_DOCS_CHAT_TRUSTED_PROXIES")),
		RequireHTTPSOrigin:  requireHTTPS,
		Authorize:           authorize,
	}
	if dir == "" {
		if mountDisabled {
			return NewHandler(cfg)
		}
		return nil
	}
	corpus, err := LoadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && warn != nil {
			fmt.Fprintf(warn, "t12 ui: docs chat disabled: %v\n", err)
		}
		if mountDisabled {
			return NewHandler(cfg)
		}
		return nil
	}
	cfg.Corpus = corpus
	cfg.Runner = NewDefaultRunner()
	return NewHandler(cfg)
}

func NewHandler(cfg Config) http.Handler {
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = DefaultModel
	}
	if strings.TrimSpace(cfg.Thinking) == "" {
		cfg.Thinking = DefaultThinking
	}
	if cfg.MaxContextBytes == 0 {
		cfg.MaxContextBytes = DefaultMaxContextBytes
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.KeepaliveInterval <= 0 {
		cfg.KeepaliveInterval = DefaultKeepaliveInterval
	}
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = defaultRateLimit
	}
	if cfg.RateWindow <= 0 {
		cfg.RateWindow = defaultRateWindow
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = defaultMaxConcurrent
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	allowed := make(map[string]bool, len(cfg.AllowedOrigins)+2)
	for _, raw := range cfg.AllowedOrigins {
		if norm, _, _, ok := normalizeOrigin(raw); ok {
			allowed[norm] = true
		}
	}
	if cfg.AllowLocalDevOrigin {
		allowed["http://localhost:3000"] = true
		allowed["http://127.0.0.1:3000"] = true
	}

	h := &handler{
		cfg:            cfg,
		allowedOrigins: allowed,
		limiter: &rateLimiter{
			limit:     cfg.RateLimit,
			window:    cfg.RateWindow,
			maxKeys:   maxRateLimitKeys,
			now:       cfg.Now,
			hits:      map[string][]time.Time{},
			lastSweep: cfg.Now(),
		},
		sem: make(chan struct{}, cfg.MaxConcurrent),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/docs-chat/status", h.handleStatus)
	mux.HandleFunc("OPTIONS /api/docs-chat/status", h.handleOptions)
	mux.HandleFunc("POST /api/docs-chat", h.handleChat)
	mux.HandleFunc("OPTIONS /api/docs-chat", h.handleOptions)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

type handler struct {
	cfg            Config
	allowedOrigins map[string]bool
	limiter        *rateLimiter
	sem            chan struct{}
}

func (h *handler) originAllowed(r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Origin"))
	if raw == "" {
		return "", true
	}
	norm, scheme, host, ok := normalizeOrigin(raw)
	if !ok {
		return "", false
	}
	if h.allowedOrigins[norm] {
		return norm, true
	}
	if r.Host != "" && strings.EqualFold(host, r.Host) {
		if h.requestIsHTTPS(r) && scheme != "https" {
			return "", false
		}
		return norm, true
	}
	return "", false
}

func (h *handler) requestIsHTTPS(r *http.Request) bool {
	if h.cfg.RequireHTTPSOrigin || r.TLS != nil {
		return true
	}
	addr, ok := parseRemoteIP(r.RemoteAddr)
	if !ok || !isTrustedIP(addr, h.cfg.TrustedProxies) {
		return false
	}
	proto := firstCommaValue(r.Header.Get("X-Forwarded-Proto"))
	return strings.EqualFold(proto, "https")
}

func (h *handler) applyCORS(w http.ResponseWriter, origin string) {
	if origin == "" {
		return
	}
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")
	if h.cfg.Authorize != nil {
		w.Header().Set("Access-Control-Allow-Credentials", "true")
	}
}

func (h *handler) authorize(w http.ResponseWriter, r *http.Request) bool {
	if h.cfg.Authorize == nil {
		return true
	}
	if status, msg := h.cfg.Authorize(r); status != 0 {
		writeErrorJSON(w, status, msg)
		return false
	}
	return true
}

func (h *handler) handleOptions(w http.ResponseWriter, r *http.Request) {
	origin, ok := h.originAllowed(r)
	if !ok {
		writeErrorJSON(w, http.StatusForbidden, "origin not allowed")
		return
	}
	h.applyCORS(w, origin)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	if origin, ok := h.originAllowed(r); ok && origin != "" {
		h.applyCORS(w, origin)
	}
	if !h.authorize(w, r) {
		return
	}
	pages := 0
	if h.cfg.Corpus != nil {
		pages = len(h.cfg.Corpus.Pages)
	}
	provider := ""
	if h.cfg.Runner != nil {
		provider = h.cfg.Runner.Provider()
	}
	info := StatusInfo{
		Enabled:  h.cfg.Corpus != nil && h.cfg.Runner != nil,
		Model:    h.cfg.Model,
		Thinking: h.cfg.Thinking,
		Pages:    pages,
		Provider: provider,
	}
	writeJSON(w, http.StatusOK, info)
}

type runOutcome struct {
	raw string
	err error
}

func (h *handler) handleChat(w http.ResponseWriter, r *http.Request) {
	origin, ok := h.originAllowed(r)
	if !ok {
		writeErrorJSON(w, http.StatusForbidden, "origin not allowed")
		return
	}
	h.applyCORS(w, origin)
	if !h.authorize(w, r) {
		return
	}

	if h.cfg.Corpus == nil || h.cfg.Runner == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "documentation chat is not enabled")
		return
	}
	if !h.limiter.allow(requestClientIP(r, h.cfg.TrustedProxies)) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(h.cfg.RateWindow.Seconds()))))
		writeErrorJSON(w, http.StatusTooManyRequests, "rate limit exceeded; try again shortly")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	var rawReq Request
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&rawReq); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErrorJSON(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeErrorJSON(w, http.StatusBadRequest, "invalid request JSON")
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErrorJSON(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeErrorJSON(w, http.StatusBadRequest, "invalid request JSON")
		return
	}
	req, err := ValidateRequest(rawReq)
	if err != nil {
		writeErrorJSON(w, http.StatusBadRequest, err.Error())
		return
	}

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	default:
		writeErrorJSON(w, http.StatusServiceUnavailable, "documentation chat is busy; try again shortly")
		return
	}

	start := h.cfg.Now()
	resp := newChatResponder(w, r)
	resp.Stage(StageSearching, "", "")

	pages := h.cfg.Corpus.SelectContext(req.Question, req.CurrentPage, req.History, h.cfg.MaxContextBytes)
	prompt, err := BuildPrompt(h.cfg.Corpus, req, pages)
	if err != nil {
		resp.Fail(http.StatusInternalServerError, "unable to prepare documentation context")
		return
	}

	resp.Stage(StageThinking, h.cfg.Model, h.cfg.Thinking)

	runCtx, cancel := context.WithTimeout(r.Context(), h.cfg.Timeout)
	defer cancel()
	outCh := make(chan runOutcome, 1)
	go func() {
		rawOut, runErr := h.cfg.Runner.Run(runCtx, h.cfg.Model, h.cfg.Thinking, prompt)
		outCh <- runOutcome{raw: rawOut, err: runErr}
	}()

	var out runOutcome
	if resp.sse {
		ticker := time.NewTicker(h.cfg.KeepaliveInterval)
		defer ticker.Stop()
	waitLoop:
		for {
			select {
			case out = <-outCh:
				break waitLoop
			case <-ticker.C:
				resp.Keepalive()
			}
		}
	} else {
		out = <-outCh
	}

	if out.err != nil {
		status := http.StatusBadGateway
		if errors.Is(out.err, ErrRateLimited) {
			status = http.StatusTooManyRequests
		}
		resp.Fail(status, sanitizeRunnerError(out.err))
		return
	}

	resp.Stage(StageVerifying, "", "")

	reply, err := VerifyReply(out.raw, h.cfg.Corpus)
	if err != nil {
		resp.Fail(http.StatusBadGateway, "model returned an invalid response")
		return
	}
	reply.Model = h.cfg.Model
	reply.Thinking = h.cfg.Thinking
	if d := h.cfg.Now().Sub(start).Milliseconds(); d >= 0 {
		reply.DurationMs = d
	}
	if reply.Citations == nil {
		reply.Citations = []Citation{}
	}
	resp.Result(reply)
}

type statusEvent struct {
	Stage    Stage  `json:"stage"`
	Model    string `json:"model,omitempty"`
	Thinking string `json:"thinking,omitempty"`
}

type chatResponder struct {
	w   http.ResponseWriter
	rc  *http.ResponseController
	sse bool
}

func newChatResponder(w http.ResponseWriter, r *http.Request) *chatResponder {
	sse := wantsSSE(r)
	var rc *http.ResponseController
	if sse {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		rc = http.NewResponseController(w)
		_ = rc.Flush()
	}
	return &chatResponder{w: w, rc: rc, sse: sse}
}

func (c *chatResponder) Stage(st Stage, model, thinking string) {
	if !c.sse {
		return
	}
	c.sendSSE("status", statusEvent{Stage: st, Model: model, Thinking: thinking})
}

func (c *chatResponder) Keepalive() {
	if !c.sse {
		return
	}
	_, _ = io.WriteString(c.w, ": keepalive\n\n")
	if c.rc != nil {
		_ = c.rc.Flush()
	}
}

func (c *chatResponder) Result(reply Reply) {
	if c.sse {
		c.sendSSE("result", reply)
		return
	}
	writeJSON(c.w, http.StatusOK, reply)
}

func (c *chatResponder) Fail(status int, msg string) {
	if c.sse {
		c.sendSSE("error", map[string]string{"error": msg})
		return
	}
	writeErrorJSON(c.w, status, msg)
}

func (c *chatResponder) sendSSE(event string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(c.w, "event: %s\ndata: %s\n\n", event, b)
	if c.rc != nil {
		_ = c.rc.Flush()
	}
}

func sanitizeRunnerError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "documentation query timed out"
	case errors.Is(err, context.Canceled):
		return "request canceled"
	case errors.Is(err, ErrRateLimited):
		return "upstream rate limit reached; try again shortly"
	default:
		return "documentation assistant failed to answer"
	}
}

func wantsSSE(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream")
}

func writeErrorJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"encode failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func normalizeOrigin(raw string) (norm, scheme, host string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return "", "", "", false
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", "", "", false
	}
	host = strings.ToLower(u.Host)
	return scheme + "://" + host, scheme, host, true
}

func parseRemoteIP(remoteAddr string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrustedIP(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func firstCommaValue(raw string) string {
	first, _, _ := strings.Cut(raw, ",")
	return strings.TrimSpace(first)
}

func requestClientIP(r *http.Request, trusted []netip.Prefix) string {
	remoteIP, ok := parseRemoteIP(r.RemoteAddr)
	if !ok {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		return strings.TrimSpace(host)
	}
	if !isTrustedIP(remoteIP, trusted) {
		return remoteIP.String()
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			addr, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
			if err != nil {
				continue
			}
			addr = addr.Unmap()
			if !isTrustedIP(addr, trusted) {
				return addr.String()
			}
		}
	}
	return remoteIP.String()
}

type rateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	maxKeys   int
	now       func() time.Time
	hits      map[string][]time.Time
	lastSweep time.Time
}

func (l *rateLimiter) sweepLocked(cutoff time.Time, now time.Time) {
	for k, times := range l.hits {
		kept := pruneTimes(times, cutoff)
		if len(kept) == 0 {
			delete(l.hits, k)
		} else {
			l.hits[k] = kept
		}
	}
	l.lastSweep = now
}

func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.window)

	if now.Sub(l.lastSweep) >= l.window {
		l.sweepLocked(cutoff, now)
	}

	existing, exists := l.hits[key]
	if !exists && len(l.hits) >= l.maxKeys {
		if now.Sub(l.lastSweep) >= time.Second {
			l.sweepLocked(cutoff, now)
		}
		if len(l.hits) >= l.maxKeys {
			return false
		}
	}

	kept := pruneTimes(existing, cutoff)
	if len(kept) >= l.limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func pruneTimes(times []time.Time, cutoff time.Time) []time.Time {
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	return kept
}
