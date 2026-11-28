package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type accessPayload struct {
	Users []struct {
		Email    string
		Operator bool
	}
	Teams []struct {
		Product string
		Members []struct{ Email, Level string }
	}
	Products []string
}

func TestAccessPageListsEmptyProductsArrayWhenFactoryHasNone(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)}
	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: clk.now}
	log := &syncLog{}
	a := &app{
		t:      t,
		srv:    (&ui.Server{Home: h, Access: acc, BaseURL: base, Log: log}).Handler(),
		acc:    acc,
		home:   h,
		log:    log,
		clk:    clk,
		origin: base,
	}
	op := a.operator()

	rec := a.get("/api/access", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/access: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"products":[]`) {
		t.Fatalf("empty products JSON: %s", rec.Body.String())
	}
	page := decode[accessPayload](t, rec)
	if page.Products == nil || len(page.Products) != 0 {
		t.Fatalf("decoded empty products: %#v", page.Products)
	}
}

func TestAccessPageListsSortedDeduplicatedProductsAndSkipsUnreadableRecords(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.openedOnBakery(t, "r-20261122-100000-abab", "lan@example.com")

	if rec := a.post("/api/access/invite", url.Values{"email": {"zoe@example.com"}, "product": {"zest-app"}, "level": {"editor"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("pre-provision invite: %d %s", rec.Code, rec.Body.String())
	}
	a.member(op, "baker@example.com", "bakery-blog", "viewer")

	const badEvents = "r-20261122-100000-bad1"
	if _, err := a.home.Create(badEvents, map[string]any{"title": "Corrupt"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.home.RequestDir(badEvents), "events.jsonl"), []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const missingRepo = "r-20261122-100000-bad2"
	if _, err := a.home.Create(missingRepo, map[string]any{"title": "Gone"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(missingRepo, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": filepath.Join(t.TempDir(), "missing")}}); err != nil {
		t.Fatal(err)
	}

	rec := a.get("/api/access", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/access: %d %s", rec.Code, rec.Body.String())
	}
	page := decode[accessPayload](t, rec)
	want := []string{"bakery-blog", "florist", "zest-app"}
	if !slices.Equal(page.Products, want) {
		t.Fatalf("products = %v, want %v", page.Products, want)
	}
	if !strings.Contains(a.log.String(), badEvents) {
		t.Errorf("log %q does not record skipped request %s", a.log.String(), badEvents)
	}

	if os.Geteuid() != 0 {
		requests := filepath.Join(a.home.Dir, "requests")
		if err := os.Chmod(requests, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(requests, 0o755) })
		rec = a.get("/api/access", op)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/access with unreadable requests dir: %d %s", rec.Code, rec.Body.String())
		}
		page = decode[accessPayload](t, rec)
		wantTeamsOnly := []string{"bakery-blog", "zest-app"}
		if !slices.Equal(page.Products, wantTeamsOnly) {
			t.Fatalf("products with unreadable requests dir = %v, want %v", page.Products, wantTeamsOnly)
		}
	}
}
