package db_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestTransferGoesAmberAt60PercentAndRedAt85(t *testing.T) {
	const limit = db.NeonFreeTransferBytes
	for _, tc := range []struct {
		frac float64
		want string
	}{{0, db.TransferOK}, {0.5999, db.TransferOK}, {0.60, db.TransferWarn}, {0.8499, db.TransferWarn}, {0.85, db.TransferCritical}, {1.4, db.TransferCritical}} {
		got := db.Transfer{MonthBytes: int64(tc.frac * float64(limit)), LimitBytes: limit}.Level()
		if got != tc.want {
			t.Errorf("%.2f of the plan is %q, want %q", tc.frac, got, tc.want)
		}
	}
	if (db.Transfer{MonthBytes: 1}).Level() != db.TransferOK {
		t.Error("a missing limit must not read as over it")
	}
}

func neonServer(t *testing.T, status int, body string) (api db.NeonAPI, hits *int) {
	t.Helper()
	hits = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		if r.URL.Path != "/projects/proj-1" || r.Header.Get("Authorization") != "Bearer secret-key" {
			t.Errorf("request %s with Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return db.NeonAPI{Key: "secret-key", ProjectID: "proj-1", BaseURL: srv.URL}, hits
}

func TestNeonReportsTheProjectsTransferAndTheFactoryCountsWhenItCannot(t *testing.T) {
	c := dbtest.New(t)
	ctx := context.Background()
	api, hits := neonServer(t, 200, `{"project":{"data_transfer_bytes":3100000000,"consumption_period_start":"2026-12-01T00:00:00Z"}}`)
	got, ok, err := db.MonthlyTransfer(ctx, c, time.Now(), &api)
	if err != nil || !ok || got.Source != db.TransferFromNeon || got.MonthBytes != 3_100_000_000 || got.Level() != db.TransferWarn {
		t.Fatalf("MonthlyTransfer = %+v, %v, %v", got, ok, err)
	}
	if got.PeriodStart.UTC().Format(time.DateOnly) != "2026-12-01" {
		t.Errorf("period start %v", got.PeriodStart)
	}
	if _, _, err := db.MonthlyTransfer(ctx, c, time.Now(), &api); err != nil || *hits != 1 {
		t.Fatalf("a second page view asked Neon again: %d requests, %v", *hits, err)
	}

	broken, _ := neonServer(t, 500, `oops secret-key`)
	c2 := dbtest.New(t)
	got, ok, err = db.MonthlyTransfer(ctx, c2, time.Now(), &broken)
	if err != nil || ok || !strings.Contains(got.APIError, "HTTP 500") || strings.Contains(got.APIError, "secret-key") {
		t.Fatalf("got %+v, ok=%v, err=%v: with Neon down and nothing measured the month is unknown, and the error names the status without the key or the body", got, ok, err)
	}
	if _, err := c2.Exec(ctx, `INSERT INTO db_usage (day, source, bytes, calls) VALUES (now() AT TIME ZONE 'UTC', 'ui', 4400000000, 9)`); err != nil {
		t.Fatal(err)
	}
	got, ok, err = db.MonthlyTransfer(ctx, c2, time.Now(), nil)
	if err != nil || !ok || got.Source != db.TransferFromMeasured || got.Level() != db.TransferCritical {
		t.Fatalf("measured fallback = %+v, %v, %v", got, ok, err)
	}
}
