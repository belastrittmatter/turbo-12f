package db

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFromEnvRequiresDatabaseURL(t *testing.T) {
	t.Setenv(EnvEndpoint, "")
	t.Setenv(EnvBroker, "")
	t.Setenv(EnvURL, "")
	if _, err := FromEnv(); !errors.Is(err, ErrNoDatabaseURL) {
		t.Fatalf("FromEnv without %s = %v, want ErrNoDatabaseURL", EnvURL, err)
	}
	if !strings.Contains(ErrNoDatabaseURL.Error(), "DATABASE_URL") {
		t.Fatal("the startup error must name the variable")
	}
	t.Setenv(EnvURL, "mysql://x@y/z")
	if _, err := FromEnv(); err == nil {
		t.Fatal("a non-postgres URL must be refused")
	}
	t.Setenv(EnvURL, "postgresql://u:p@ep-x-pooler.example.neon.tech/neondb?sslmode=require")
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.Endpoint != "https://ep-x-pooler.example.neon.tech/sql" {
		t.Fatalf("endpoint = %q", c.cfg.Endpoint)
	}
}

func TestEndpointOverrideFromEnv(t *testing.T) {
	t.Setenv(EnvBroker, "")
	t.Setenv(EnvURL, "postgres://t12:pw@127.0.0.1:54328/t12_test")
	cases := []struct {
		set, want string // want "" means refused
	}{
		{"", "https://127.0.0.1:54328/sql"}, // unset: the default endpoint of the URL's host
		{"http://127.0.0.1:54329/sql", "http://127.0.0.1:54329/sql"},
		{"http://127.0.0.1:54329", "http://127.0.0.1:54329/sql"},
		{"http://localhost:54329/sql", "http://localhost:54329/sql"},
		{"http://[::1]:54329/sql", "http://[::1]:54329/sql"},
		{"https://db.example.com/sql", "https://db.example.com/sql"},
		{"http://db.example.com/sql", ""},
		{"http://10.0.0.5:54329/sql", ""},
		{"http://127.0.0.1.example.com/sql", ""},
		{"ftp://127.0.0.1/sql", ""},
		{"127.0.0.1:54329", ""},
		{"unix://", ""},
	}
	for _, c := range cases {
		t.Setenv(EnvEndpoint, c.set)
		cl, err := FromEnv()
		if c.want == "" {
			if err == nil {
				t.Errorf("%s=%q was accepted", EnvEndpoint, c.set)
			} else if !strings.Contains(err.Error(), EnvEndpoint) {
				t.Errorf("%s=%q: error %q does not name the variable", EnvEndpoint, c.set, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s=%q: %v", EnvEndpoint, c.set, err)
		} else if cl.cfg.Endpoint != c.want {
			t.Errorf("%s=%q: endpoint %q, want %q", EnvEndpoint, c.set, cl.cfg.Endpoint, c.want)
		}
	}
	// The broker forwards to the override when it is set, and refuses an unsafe one.
	t.Setenv(EnvEndpoint, "http://127.0.0.1:54329/sql")
	b, err := BrokerFromEnv()
	if err != nil || b.cfg.Endpoint != "http://127.0.0.1:54329/sql" {
		t.Fatalf("BrokerFromEnv = %v, %v", b, err)
	}
	t.Setenv(EnvEndpoint, "http://db.example.com/sql")
	if _, err := BrokerFromEnv(); err == nil {
		t.Fatal("the broker accepted a plain-http remote endpoint")
	}
}

func TestExplicitRemotePlainHTTPEndpointIsRefused(t *testing.T) {
	if _, err := New(Config{URL: "postgres://u:p@h.example/db", Endpoint: "http://h.example/sql"}); err == nil {
		t.Fatal("plain http to a remote host would send the password in the clear")
	}
	if _, err := New(Config{URL: "postgres://u:p@h.example/db", Endpoint: "http://127.0.0.1:1/sql"}); err != nil {
		t.Fatal(err)
	}
}

func TestArgEncoding(t *testing.T) {
	str := func(s string) *string { return &s }
	var nilPtr *int
	cases := []struct {
		in   any
		want *string
	}{
		{nil, nil},
		{nilPtr, nil},
		{[]byte(nil), nil},
		{"x", str("x")},
		{[]byte{0x68, 0x69}, str(`\x6869`)},
		{[]byte{}, str(`\x`)},
		{true, str("true")},
		{42, str("42")},
		{int64(-7), str("-7")},
		{1.5, str("1.5")},
		{time.Date(2026, 1, 2, 3, 4, 5, 6000, time.FixedZone("x", 3600)), str("2026-01-02T02:04:05.000006Z")},
		{json.RawMessage(`{"a":1}`), str(`{"a":1}`)},
		{map[string]int{"a": 1}, str(`{"a":1}`)},
		{[]string{"a", "b"}, str(`["a","b"]`)},
		{JSONValue{"hi"}, str(`"hi"`)},
		{TextArray{`a"b`, `c\d`}, str(`{"a\"b","c\\d"}`)},
		{time.Duration(5), str("5")},
	}
	for _, c := range cases {
		got, err := Arg(c.in)
		if err != nil {
			t.Fatalf("Arg(%#v): %v", c.in, err)
		}
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("Arg(%#v) = %v, want %v", c.in, deref(got), deref(c.want))
		}
	}
	if _, err := Arg(make(chan int)); err == nil {
		t.Error("a channel is not a parameter")
	}
}

func deref(s *string) string {
	if s == nil {
		return "<NULL>"
	}
	return *s
}

func TestScanValue(t *testing.T) {
	str := func(s string) *string { return &s }
	var (
		i   int
		i64 int64
		f   float64
		b   bool
		s   string
		bs  []byte
		ts  time.Time
		raw json.RawMessage
		m   map[string]any
		ps  *string
		pi  *int64
	)
	check := func(text *string, oid uint32, dest any) {
		t.Helper()
		if err := scanValue(text, oid, dest); err != nil {
			t.Fatalf("scan %v into %T: %v", deref(text), dest, err)
		}
	}
	check(str("-12"), 23, &i)
	check(str("9007199254740993"), 20, &i64)
	check(str("1.25"), 701, &f)
	check(str("t"), 16, &b)
	check(str("hello"), 25, &s)
	check(str(`\x6869`), oidBytea, &bs)
	check(str(`\x6869`), 25, &raw)
	check(str("2026-11-29 07:52:53.767193+00"), 1184, &ts)
	check(str(`{"a": 1}`), 3802, &m)
	check(nil, 25, &ps)
	check(str("5"), 20, &pi)
	switch {
	case i != -12, i64 != 9007199254740993, f != 1.25, !b, s != "hello", string(bs) != "hi", string(raw) != `\x6869`,
		!ts.Equal(time.Date(2026, 11, 29, 7, 52, 53, 767193000, time.UTC)), m["a"] != float64(1), ps != nil, pi == nil || *pi != 5:
		t.Fatalf("scanned wrong: %v %v %v %v %q %q %q %v %v %v %v", i, i64, f, b, s, bs, raw, ts, m, ps, pi)
	}
	check(nil, 17, &bs)
	check(nil, 3802, &raw)
	if bs != nil || raw != nil {
		t.Fatal("NULL into []byte / RawMessage must be nil")
	}
	if err := scanValue(nil, 23, &i); err == nil {
		t.Fatal("NULL into int must fail")
	}
	if err := scanValue(str("x"), 16, &b); err == nil {
		t.Fatal("bad boolean must fail")
	}
	for _, in := range []string{"2026-11-29 07:52:53+05:30", "2026-11-29 07:52:53.5+00", "2026-11-29", "2026-11-29 07:52:53.5"} {
		if _, err := parseTime(in); err != nil {
			t.Errorf("parseTime(%q): %v", in, err)
		}
	}
}

// fake is a Neon HTTP endpoint that answers from a script.
type fake struct {
	calls   atomic.Int32
	handler func(n int, body []byte, w http.ResponseWriter)
	srv     *httptest.Server
}

func newFake(t *testing.T, h func(n int, body []byte, w http.ResponseWriter)) (*fake, *Client, *bytes.Buffer) {
	t.Helper()
	f := &fake{handler: h}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Neon-Connection-String") == "" {
			t.Error("missing Neon-Connection-String")
		}
		f.handler(int(f.calls.Add(1)), body, w)
	}))
	t.Cleanup(f.srv.Close)
	var logs bytes.Buffer
	c, err := New(Config{URL: "postgresql://user:secretpw@host.example/db", Endpoint: f.srv.URL, Backoff: time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	return f, c, &logs
}

const okOne = `{"command":"SELECT","rowCount":1,"fields":[{"name":"n","dataTypeID":23}],"rows":[["1"]]}`

func TestRetriesOnlyIdempotentStatements(t *testing.T) {
	boom := func(n int, _ []byte, w http.ResponseWriter) {
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, "bad gateway")
			return
		}
		io.WriteString(w, okOne)
	}
	f, c, _ := newFake(t, boom)
	res, err := c.Query(context.Background(), "SELECT 1")
	if err != nil || res.Len() != 1 || f.calls.Load() != 3 {
		t.Fatalf("Query retried: res=%v err=%v calls=%d, want success after 3 calls", res, err, f.calls.Load())
	}

	f, c, _ = newFake(t, boom)
	_, err = c.Exec(context.Background(), "INSERT INTO t VALUES (1)")
	if !errors.Is(err, ErrTransient) || f.calls.Load() != 1 {
		t.Fatalf("Exec must not retry: err=%v calls=%d", err, f.calls.Load())
	}

	f, c, _ = newFake(t, boom)
	if _, err = c.Batch(context.Background(), Idem("SELECT 1"), S("INSERT INTO t VALUES (1)")); err == nil || f.calls.Load() != 1 {
		t.Fatalf("a batch with a non-idempotent statement must not retry: err=%v calls=%d", err, f.calls.Load())
	}

	f, c, _ = newFake(t, func(n int, _ []byte, w http.ResponseWriter) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"message":"duplicate key","code":"23505","constraint":"t_pkey","neon:retryable":false}`)
	})
	_, err = c.Query(context.Background(), "SELECT 1")
	if f.calls.Load() != 1 || !errors.Is(err, ErrUnique) || !IsUnique(err, "t_pkey") || IsUnique(err, "other") || errors.Is(err, ErrTransient) {
		t.Fatalf("a constraint error is final and typed: err=%v calls=%d", err, f.calls.Load())
	}
}

func TestErrorKinds(t *testing.T) {
	for code, want := range map[string]error{"23505": ErrUnique, "23503": ErrForeignKey, "40001": ErrSerialization, "40P01": ErrSerialization} {
		if err := error(&Error{Code: code, Message: "x"}); !errors.Is(err, want) {
			t.Errorf("SQLSTATE %s is not %v", code, want)
		}
	}
	if errors.Is(&Error{Code: "23505"}, ErrSerialization) {
		t.Error("unique is not a serialization failure")
	}
}

func TestNetworkFailureIsTransientAndRetried(t *testing.T) {
	f, c, _ := newFake(t, func(n int, _ []byte, w http.ResponseWriter) {
		if n == 1 {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		io.WriteString(w, okOne)
	})
	if _, err := c.Query(context.Background(), "SELECT 1"); err != nil || f.calls.Load() != 2 {
		t.Fatalf("dropped connection: err=%v calls=%d", err, f.calls.Load())
	}
}

func TestContextCancelStopsRetries(t *testing.T) {
	f, c, _ := newFake(t, func(int, []byte, http.ResponseWriter) {})
	f.handler = func(n int, _ []byte, w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Query(ctx, "SELECT 1"); err == nil || f.calls.Load() > 1 {
		t.Fatalf("cancelled context: err=%v calls=%d", err, f.calls.Load())
	}
}

func TestLoggingNeverIncludesParametersOrSecrets(t *testing.T) {
	_, c, logs := newFake(t, func(_ int, body []byte, w http.ResponseWriter) {
		var q struct{ Params []string }
		if err := json.Unmarshal(body, &q); err != nil || len(q.Params) != 1 || q.Params[0] != "hunter2-parameter" {
			t.Errorf("params not sent as text: %s", body)
		}
		io.WriteString(w, okOne)
	})
	if _, err := c.Query(context.Background(), "SELECT   $1::text", "hunter2-parameter"); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if !strings.Contains(out, "SELECT $1::text") {
		t.Fatalf("query text should be logged: %s", out)
	}
	for _, secret := range []string{"hunter2-parameter", "secretpw"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log leaks %q: %s", secret, out)
		}
	}
}

func TestSchemaScopeWrapsStatementsInOneTransaction(t *testing.T) {
	var got struct{ Queries []struct{ Query string } }
	_, c, _ := newFake(t, func(_ int, body []byte, w http.ResponseWriter) {
		_ = json.Unmarshal(body, &got)
		io.WriteString(w, `{"results":[{"command":"SET","rowCount":null,"fields":[],"rows":[]},`+okOne+`]}`)
	})
	sc, err := c.WithSchema("t_abc")
	if err != nil {
		t.Fatal(err)
	}
	res, err := sc.Query(context.Background(), "SELECT 1")
	if err != nil || res.Len() != 1 || len(got.Queries) != 2 || !strings.Contains(got.Queries[0].Query, `search_path TO "t_abc"`) {
		t.Fatalf("scoped query: res=%v err=%v sent=%+v", res, err, got)
	}
	if _, err := c.WithSchema(`x"; drop`); err == nil {
		t.Fatal("a schema name is validated")
	}
}
