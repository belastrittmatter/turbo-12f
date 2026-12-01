package ui

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestHeavyAPIRequestsAreLogged(t *testing.T) {
	c := dbtest.Scratch(t)
	var log bytes.Buffer
	s := &Server{Home: record.Home{DB: c}, Log: &log}
	s.startDBMeter()
	t.Cleanup(s.stopDBMeter)
	readsOf := func(chars int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := c.Query(context.Background(), "SELECT repeat('x', "+strconv.Itoa(chars)+")"); err != nil {
				t.Error(err)
			}
		})
	}
	serve := func(path string, h http.Handler) string {
		log.Reset()
		h2 := s.metered(h)
		h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		return log.String()
	}

	got := serve("/api/r/abc/overview", readsOf(300<<10))
	if !strings.Contains(got, "db heavy request GET /api/r/abc/overview: 1 calls, 300 KB") {
		t.Errorf("a request that read 300 KB must be logged with its calls and KB, got %q", got)
	}
	if got := serve("/api/approvals", readsOf(1000)); got != "" {
		t.Errorf("a light request must not be logged: %q", got)
	}
	if got := serve("/assets/app.js", readsOf(300<<10)); got != "" {
		t.Errorf("only API requests are logged: %q", got)
	}
}
