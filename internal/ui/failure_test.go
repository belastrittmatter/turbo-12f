package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestFactoryFailureCorrelatesWithLogsWithoutRevealingInternals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		status int
		detail string
	}{
		{"unknown", errors.New("unknown error"), http.StatusInternalServerError, ""},
		{"missing evidence", record.ErrNoFile, http.StatusInternalServerError, "A stored file referenced by this page is missing."},
		{"quota", db.ErrQuota, http.StatusServiceUnavailable, "Database quota exceeded."},
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout, "The server did not finish the request before its deadline."},
		{"transient", db.ErrTransient, http.StatusServiceUnavailable, "The database is temporarily unavailable."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const private = "private DSN and storage path"
			var log bytes.Buffer
			s := &Server{Log: &log}
			w := httptest.NewRecorder()
			s.fail(w, fmt.Errorf("%s: %w", private, tc.cause))
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || body["detail"] != tc.detail || body["error"] == "" || strings.Contains(w.Body.String(), private) {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
			if ref := body["ref"]; ref == "" || !strings.Contains(log.String(), "ref "+ref+": "+private) {
				t.Fatalf("reference %q does not identify the server log: %q", ref, log.String())
			}
		})
	}
}
