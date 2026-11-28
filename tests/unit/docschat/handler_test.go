package docschat_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/docschat"
)

type stubRunner struct {
	provider string
	fn       func(ctx context.Context, model, thinking, prompt string) (string, error)
}

func (s *stubRunner) Provider() string {
	if s.provider == "" {
		return "gemini"
	}
	return s.provider
}

func (s *stubRunner) Run(ctx context.Context, model, thinking, prompt string) (string, error) {
	return s.fn(ctx, model, thinking, prompt)
}

func TestHandlerStatusJSONSSEAndGuards(t *testing.T) {
	t.Parallel()
	c := sampleCorpus(t)

	nowVal := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return nowVal
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		defer nowMu.Unlock()
		nowVal = nowVal.Add(d)
	}

	h := docschat.NewHandler(docschat.Config{
		Corpus: c,
		Runner: &stubRunner{
			provider: "gemini",
			fn: func(ctx context.Context, model, thinking, prompt string) (string, error) {
				advance(42 * time.Millisecond)
				return `{"status":"out_of_scope","answer":"Only turbo-12f docs.","citations":[]}`, nil
			},
		},
		RateLimit:           2,
		RateWindow:          time.Minute,
		MaxConcurrent:       2,
		AllowedOrigins:      []string{"https://docs.example.com"},
		AllowLocalDevOrigin: true,
		TrustedProxies:      docschat.ParseTrustedProxies("127.0.0.1/32,10.0.0.0/8"),
		Now:                 nowFn,
	})

	statusReq := httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil)
	statusReq.Header.Set("Origin", "http://localhost:3000")
	statusRec := httptest.NewRecorder()
	h.ServeHTTP(statusRec, statusReq)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", statusRec.Code, statusRec.Body.String())
	}
	if statusRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if statusRec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("CORS allow origin = %q", statusRec.Header().Get("Access-Control-Allow-Origin"))
	}
	var st docschat.StatusInfo
	if err := json.Unmarshal(statusRec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Model != docschat.DefaultModel || st.Thinking != docschat.DefaultThinking || st.Pages != 3 || st.Provider != "gemini" {
		t.Fatalf("unexpected status info: %+v", st)
	}

	optAllowed := httptest.NewRequest(http.MethodOptions, "/api/docs-chat", nil)
	optAllowed.Header.Set("Origin", "HTTPS://Docs.Example.Com/")
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, optAllowed)
	if optRec.Code != http.StatusNoContent || optRec.Header().Get("Access-Control-Allow-Origin") != "https://docs.example.com" {
		t.Fatalf("OPTIONS allowed = %d headers=%v", optRec.Code, optRec.Header())
	}

	for _, badOriginHeader := range []string{"http://evil.test", "https://user@docs.example.com"} {
		badReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
		badReq.Header.Set("Origin", badOriginHeader)
		badRec := httptest.NewRecorder()
		h.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusForbidden {
			t.Fatalf("POST origin %q = %d, want 403", badOriginHeader, badRec.Code)
		}
	}

	downgradeTLS := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	downgradeTLS.Host = "docs.internal:8443"
	downgradeTLS.TLS = &tls.ConnectionState{}
	downgradeTLS.Header.Set("Origin", "http://docs.internal:8443")
	downgradeTLSRec := httptest.NewRecorder()
	h.ServeHTTP(downgradeTLSRec, downgradeTLS)
	if downgradeTLSRec.Code != http.StatusForbidden {
		t.Fatalf("TLS http scheme origin = %d, want 403", downgradeTLSRec.Code)
	}

	downgradeProxy := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	downgradeProxy.RemoteAddr = "127.0.0.1:4567"
	downgradeProxy.Host = "docs.internal:8443"
	downgradeProxy.Header.Set("X-Forwarded-Proto", "https")
	downgradeProxy.Header.Set("Origin", "http://docs.internal:8443")
	downgradeProxyRec := httptest.NewRecorder()
	h.ServeHTTP(downgradeProxyRec, downgradeProxy)
	if downgradeProxyRec.Code != http.StatusForbidden {
		t.Fatalf("proxied HTTPS http scheme origin = %d, want 403", downgradeProxyRec.Code)
	}

	sameHost := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"weather?"}`))
	sameHost.RemoteAddr = "198.51.100.9:1234"
	sameHost.Host = "docs.internal:8443"
	sameHost.Header.Set("Origin", "HTTPS://Docs.Internal:8443")
	sameHostRec := httptest.NewRecorder()
	h.ServeHTTP(sameHostRec, sameHost)
	if sameHostRec.Code != http.StatusOK {
		t.Fatalf("same-host POST = %d %s", sameHostRec.Code, sameHostRec.Body.String())
	}
	if sameHostRec.Header().Get("Access-Control-Allow-Origin") != "https://docs.internal:8443" {
		t.Fatalf("expected normalized origin header, got %q", sameHostRec.Header().Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(sameHostRec.Body.String(), `"citations":[]`) {
		t.Fatalf("citations must marshal as [], got %s", sameHostRec.Body.String())
	}
	var reply docschat.Reply
	if err := json.Unmarshal(sameHostRec.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.DurationMs != 42 || reply.Model != docschat.DefaultModel || reply.Thinking != docschat.DefaultThinking {
		t.Fatalf("unexpected reply metadata: %+v", reply)
	}

	oversize := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"`+strings.Repeat("a", docschat.MaxBodyBytes)+`"}`))
	oversize.RemoteAddr = "198.51.100.10:1234"
	oversizeRec := httptest.NewRecorder()
	h.ServeHTTP(oversizeRec, oversize)
	if oversizeRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d, want 413", oversizeRec.Code)
	}

	badJSON := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"ok"} trailing`))
	badJSON.RemoteAddr = "198.51.100.10:1234"
	badJSONRec := httptest.NewRecorder()
	h.ServeHTTP(badJSONRec, badJSON)
	if badJSONRec.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON = %d, want 400", badJSONRec.Code)
	}

	limited := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"rate limit test"}`))
	limited.RemoteAddr = "198.51.100.10:1234"
	limitedRec := httptest.NewRecorder()
	h.ServeHTTP(limitedRec, limited)
	if limitedRec.Code != http.StatusTooManyRequests || limitedRec.Header().Get("Retry-After") == "" {
		t.Fatalf("3rd request in window = %d Retry-After=%q, want 429 with Retry-After", limitedRec.Code, limitedRec.Header().Get("Retry-After"))
	}

	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"spoof xff"}`))
		req.RemoteAddr = "127.0.0.1:4567"
		req.Header.Set("X-Real-IP", fmt.Sprintf("203.0.113.%d", i+1))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d, 203.0.113.50, 10.1.2.3", i+10))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusOK {
			t.Fatalf("trusted proxy request %d = %d, want 200", i, rec.Code)
		}
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("3rd request for same rightmost untrusted hop = %d, want 429", rec.Code)
		}
	}

	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"untrusted"}`))
		req.RemoteAddr = "198.51.100.20:9999"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+100))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusOK {
			t.Fatalf("untrusted peer request %d = %d, want 200", i, rec.Code)
		}
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("untrusted peer rotating X-Forwarded-For = %d, want 429", rec.Code)
		}
	}

	advance(61 * time.Second)
	afterReset := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"after window"}`))
	afterReset.RemoteAddr = "198.51.100.10:1234"
	afterResetRec := httptest.NewRecorder()
	h.ServeHTTP(afterResetRec, afterReset)
	if afterResetRec.Code != http.StatusOK {
		t.Fatalf("post after window = %d %s", afterResetRec.Code, afterResetRec.Body.String())
	}

	sseReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"sse test"}`))
	sseReq.RemoteAddr = "198.51.100.11:1234"
	sseReq.Header.Set("Accept", "text/event-stream")
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK || !sseRec.Flushed {
		t.Fatalf("SSE code=%d flushed=%v", sseRec.Code, sseRec.Flushed)
	}
	if !strings.HasPrefix(sseRec.Header().Get("Content-Type"), "text/event-stream") ||
		sseRec.Header().Get("Cache-Control") != "no-cache" ||
		sseRec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("unexpected SSE headers: %v", sseRec.Header())
	}
	sseBody := sseRec.Body.String()
	wantEvents := []string{
		"event: status\ndata: {\"stage\":\"searching\"}\n\n",
		"event: status\ndata: {\"stage\":\"thinking\",\"model\":\"gemini-4-hydrogen\",\"thinking\":\"medium\"}\n\n",
		"event: status\ndata: {\"stage\":\"verifying\"}\n\n",
		"event: result\ndata: ",
	}
	pos := 0
	for _, want := range wantEvents {
		idx := strings.Index(sseBody[pos:], want)
		if idx < 0 {
			t.Fatalf("SSE stream missing %q in:\n%s", want, sseBody)
		}
		pos += idx + len(want)
	}

	disabledH := docschat.NewHandler(docschat.Config{Corpus: c, Runner: nil})
	disStatus := httptest.NewRecorder()
	disabledH.ServeHTTP(disStatus, httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil))
	var disInfo docschat.StatusInfo
	_ = json.Unmarshal(disStatus.Body.Bytes(), &disInfo)
	if disInfo.Enabled {
		t.Fatalf("expected disabled status, got %+v", disInfo)
	}
	disPost := httptest.NewRecorder()
	disabledH.ServeHTTP(disPost, httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`)))
	if disPost.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled POST = %d, want 503", disPost.Code)
	}

	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	wrapped := docschat.Wrap(disabledH, fallback)
	wrapStatusRec := httptest.NewRecorder()
	wrapped.ServeHTTP(wrapStatusRec, httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil))
	if wrapStatusRec.Code != http.StatusOK {
		t.Fatalf("Wrap /api/docs-chat/status = %d, want 200", wrapStatusRec.Code)
	}
	wrapOtherRec := httptest.NewRecorder()
	wrapped.ServeHTTP(wrapOtherRec, httptest.NewRequest(http.MethodGet, "/other", nil))
	if wrapOtherRec.Code != http.StatusAccepted {
		t.Fatalf("Wrap /other = %d, want 202", wrapOtherRec.Code)
	}
	if docschat.Wrap(nil, fallback) == nil {
		t.Fatal("Wrap(nil, fallback) returned nil")
	}
}

func TestHandlerConcurrencyKeepaliveKeyCapAndErrors(t *testing.T) {
	t.Parallel()
	c := sampleCorpus(t)

	entered := make(chan struct{})
	release := make(chan struct{})
	busyH := docschat.NewHandler(docschat.Config{
		Corpus:            c,
		MaxConcurrent:     1,
		KeepaliveInterval: 10 * time.Millisecond,
		Runner: &stubRunner{
			fn: func(ctx context.Context, model, thinking, prompt string) (string, error) {
				close(entered)
				<-release
				return `{"status":"out_of_scope","answer":"no","citations":[]}`, nil
			},
		},
	})

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"first"}`))
		req.RemoteAddr = "198.51.100.1:1111"
		req.Header.Set("Accept", "text/event-stream")
		busyH.ServeHTTP(rec, req)
		done <- rec
	}()
	<-entered

	secondRec := httptest.NewRecorder()
	secondReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"second"}`))
	secondReq.RemoteAddr = "198.51.100.2:2222"
	busyH.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusServiceUnavailable {
		close(release)
		t.Fatalf("concurrent request over cap = %d, want 503", secondRec.Code)
	}
	time.Sleep(35 * time.Millisecond)
	close(release)
	first := <-done
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), ": keepalive\n\n") {
		t.Fatalf("first SSE keepalive = code %d body=%q", first.Code, first.Body.String())
	}

	noProxyH := docschat.NewHandler(docschat.Config{
		Corpus: c,
		RateLimit: 2,
		Runner: &stubRunner{
			fn: func(ctx context.Context, model, thinking, prompt string) (string, error) {
				return `{"status":"out_of_scope","answer":"no","citations":[]}`, nil
			},
		},
	})
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"x"}`))
		req.RemoteAddr = "127.0.0.1:4000"
		req.Header.Set("X-Real-IP", fmt.Sprintf("203.0.113.%d", i+1))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+10))
		rec := httptest.NewRecorder()
		noProxyH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("no-trusted-proxy request %d = %d, want 200", i, rec.Code)
		}
	}
	thirdNoProxy := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"x"}`))
	thirdNoProxy.RemoteAddr = "127.0.0.1:4000"
	thirdNoProxy.Header.Set("X-Real-IP", "203.0.113.99")
	thirdNoProxy.Header.Set("X-Forwarded-For", "203.0.113.99")
	thirdNoProxyRec := httptest.NewRecorder()
	noProxyH.ServeHTTP(thirdNoProxyRec, thirdNoProxy)
	if thirdNoProxyRec.Code != http.StatusTooManyRequests {
		t.Fatalf("without TrustedProxies, X-Real-IP/XFF bypassed bucket: code=%d", thirdNoProxyRec.Code)
	}

	capH := docschat.NewHandler(docschat.Config{
		Corpus: c,
		Runner: &stubRunner{fn: func(context.Context, string, string, string) (string, error) {
			return `{"status":"out_of_scope","answer":"no","citations":[]}`, nil
		}},
	})
	for i := range 4096 {
		req := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"x"}`))
		req.RemoteAddr = fmt.Sprintf("198.18.%d.%d:1234", i/256, i%256)
		rec := httptest.NewRecorder()
		capH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("cap warm request %d = %d", i, rec.Code)
		}
	}
	overflowReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"x"}`))
	overflowReq.RemoteAddr = "198.19.0.1:1234"
	overflowRec := httptest.NewRecorder()
	capH.ServeHTTP(overflowRec, overflowReq)
	if overflowRec.Code != http.StatusTooManyRequests {
		t.Fatalf("overflow key above 4096 cap = %d, want 429", overflowRec.Code)
	}

	errH := docschat.NewHandler(docschat.Config{
		Corpus: c,
		Runner: &stubRunner{
			fn: func(ctx context.Context, model, thinking, prompt string) (string, error) {
				return "", errors.New("exec /tmp/t12-docschat-secret/agy failed at /var/lib/t12/key")
			},
		},
	})
	jsonErrRec := httptest.NewRecorder()
	errH.ServeHTTP(jsonErrRec, httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"fail"}`)))
	if jsonErrRec.Code != http.StatusBadGateway {
		t.Fatalf("JSON runner error = %d, want 502", jsonErrRec.Code)
	}
	if strings.Contains(jsonErrRec.Body.String(), "/tmp/") || strings.Contains(jsonErrRec.Body.String(), "/var/lib/t12") {
		t.Fatalf("leaked internal path in JSON error: %s", jsonErrRec.Body.String())
	}

	sseErrReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"fail"}`))
	sseErrReq.Header.Set("Accept", "text/event-stream")
	sseErrRec := httptest.NewRecorder()
	errH.ServeHTTP(sseErrRec, sseErrReq)
	if !strings.Contains(sseErrRec.Body.String(), "event: error\ndata: {\"error\":") {
		t.Fatalf("missing SSE error event: %s", sseErrRec.Body.String())
	}
	if strings.Contains(sseErrRec.Body.String(), "/tmp/") || strings.Contains(sseErrRec.Body.String(), "/var/lib/t12") {
		t.Fatalf("leaked internal path in SSE error: %s", sseErrRec.Body.String())
	}
}

func TestHandlerAuthorizeBlocksUnauthenticatedRequests(t *testing.T) {
	t.Parallel()
	c := sampleCorpus(t)
	runs := 0
	h := docschat.NewHandler(docschat.Config{
		Corpus:         c,
		RateLimit:      1,
		AllowedOrigins: []string{"https://docs.example.com"},
		Authorize: func(r *http.Request) (int, string) {
			if r.Header.Get("X-Test-Auth") != "ok" {
				return http.StatusUnauthorized, "sign in"
			}
			return 0, ""
		},
		Runner: &stubRunner{
			fn: func(ctx context.Context, model, thinking, prompt string) (string, error) {
				runs++
				return `{"status":"out_of_scope","answer":"no","citations":[]}`, nil
			},
		},
	})

	optReq := httptest.NewRequest(http.MethodOptions, "/api/docs-chat", nil)
	optReq.Header.Set("Origin", "https://docs.example.com")
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent || optRec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("OPTIONS = %d headers=%v", optRec.Code, optRec.Header())
	}

	stRec := httptest.NewRecorder()
	h.ServeHTTP(stRec, httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil))
	if stRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", stRec.Code)
	}

	postRec := httptest.NewRecorder()
	postReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	postReq.RemoteAddr = "198.51.100.5:1234"
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusUnauthorized || runs != 0 {
		t.Fatalf("unauthenticated no-Origin POST = %d runs=%d, want 401 and 0 runs", postRec.Code, runs)
	}

	authStReq := httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil)
	authStReq.Header.Set("X-Test-Auth", "ok")
	authStRec := httptest.NewRecorder()
	h.ServeHTTP(authStRec, authStReq)
	if authStRec.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d, want 200", authStRec.Code)
	}

	authPostReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	authPostReq.RemoteAddr = "198.51.100.5:1234"
	authPostReq.Header.Set("X-Test-Auth", "ok")
	authPostRec := httptest.NewRecorder()
	h.ServeHTTP(authPostRec, authPostReq)
	if authPostRec.Code != http.StatusOK || runs != 1 {
		t.Fatalf("authenticated POST = %d runs=%d, want 200 and 1 run", authPostRec.Code, runs)
	}
}
