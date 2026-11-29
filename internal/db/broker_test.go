package db

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The broker answers a client that has only a unix socket, forwards its SQL to the upstream with the host's
// connection string, and never lets the client choose it.
func TestBrokerForwardsSQLWithTheHostsConnectionString(t *testing.T) {
	var mu sync.Mutex
	var gotConn, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotConn, gotBody = r.Header.Get("Neon-Connection-String"), string(b)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"fields":[{"name":"n"}],"rows":[["1"]],"rowCount":1,"command":"SELECT"}`)
	}))
	defer upstream.Close()
	const secret = "postgres://user:secret@host.example/db"
	b, err := NewBroker(Config{URL: secret, Endpoint: upstream.URL + "/sql"})
	if err != nil {
		t.Fatal(err)
	}
	dir, stop, err := b.Serve()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	t.Setenv(EnvBroker, BrokerSocket(dir))
	t.Setenv(EnvURL, "")
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	row, err := c.QueryRow(context.Background(), `SELECT 1 AS n`)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := row.Scan(&n); err != nil || n != 1 {
		t.Fatalf("n = %d, %v", n, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotConn != secret || !strings.Contains(gotBody, "SELECT 1") {
		t.Errorf("upstream saw connection %q, body %q: want the host's connection string and the client's query", gotConn, gotBody)
	}
	if strings.Contains(c.cfg.URL, "secret") {
		t.Errorf("the client behind the broker holds %q", c.cfg.URL)
	}
}

func TestBrokerForwardsSQLOnly(t *testing.T) {
	b, err := NewBroker(Config{URL: "postgres://u:p@host.example/db", Endpoint: "http://127.0.0.1:1/sql"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, path string }{{"GET", "/sql"}, {"POST", "/"}, {"POST", "/v2/other"}} {
		w := httptest.NewRecorder()
		b.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}")))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s: status %d, want 404", tc.method, tc.path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	b.ServeHTTP(w, httptest.NewRequest("POST", "/sql", strings.NewReader("{}")))
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "127.0.0.1") || strings.Contains(w.Body.String(), "host.example") {
		t.Errorf("unreachable upstream: status %d body %q, want 502 without the upstream address", w.Code, w.Body.String())
	}
}
