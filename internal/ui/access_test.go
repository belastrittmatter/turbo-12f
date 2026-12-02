package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestAccessPageIncludesPartialProjectsAlongsideError(t *testing.T) {
	prev := discoverProjects
	t.Cleanup(func() { discoverProjects = prev })

	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 25, 18, 0, 0, 0, time.UTC)
	acc := access.Store{DB: h.DB, Now: func() time.Time { return now }}
	boot, err := acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	_, op, err := acc.Redeem(boot, "op@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acc.Invite(op, "team-project", "member@example.com", access.TeamPM, access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}

	var log strings.Builder
	srv := &Server{Home: h, Access: acc, BaseURL: "http://t12.test", Log: &log}

	discoverProjects = func(*Server) (map[string]string, error) {
		return map[string]string{
			"partial-project": "/tmp/partial-project",
			"":                "/tmp/empty-key",
		}, errors.New("partial discovery failure")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://t12.test/api/access", nil)
	srv.accessPage(rec, req, viewer{User: op})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/access: %d %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Projects []string `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []string{"partial-project", "team-project"}
	if !slices.Equal(body.Projects, want) {
		t.Fatalf("projects = %v, want %v", body.Projects, want)
	}
	if !strings.Contains(log.String(), "partial discovery failure") {
		t.Fatalf("log = %q, want discovery error logged", log.String())
	}
}
