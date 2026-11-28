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
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestAccessPageIncludesPartialProductsAlongsideError(t *testing.T) {
	prev := discoverProducts
	t.Cleanup(func() { discoverProducts = prev })

	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 25, 18, 0, 0, 0, time.UTC)
	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: func() time.Time { return now }}
	boot, err := acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	_, op, err := acc.Redeem(boot, "op@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acc.Invite(op, "team-product", "member@example.com", access.Viewer, access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}

	var log strings.Builder
	srv := &Server{Home: h, Access: acc, BaseURL: "http://t12.test", Log: &log}

	discoverProducts = func(*Server) (map[string]string, error) {
		return map[string]string{
			"partial-product": "/tmp/partial-product",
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
		Products []string `json:"products"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []string{"partial-product", "team-product"}
	if !slices.Equal(body.Products, want) {
		t.Fatalf("products = %v, want %v", body.Products, want)
	}
	if !strings.Contains(log.String(), "partial discovery failure") {
		t.Fatalf("log = %q, want discovery error logged", log.String())
	}
}
