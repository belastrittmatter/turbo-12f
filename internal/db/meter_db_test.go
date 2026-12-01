package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestMeterUpsertsIntoDBUsage(t *testing.T) {
	c := dbtest.Scratch(t)
	ctx := context.Background()
	ddl, err := os.ReadFile("schema/migrations/0016_db_usage.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, string(ddl)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.ReadUsage(ctx, c, time.Now()); err != nil || ok {
		t.Fatalf("an empty table is unknown, not zero: ok=%v err=%v", ok, err)
	}

	m := db.NewMeter(c, db.SourceUI)
	readSome := func() {
		for range 4 {
			if _, err := c.Query(ctx, "SELECT repeat('x', 1000)"); err != nil {
				t.Fatal(err)
			}
		}
	}
	readSome()
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	readSome()
	if err := m.Flush(ctx); err != nil { // the same row of the day, added to
		t.Fatal(err)
	}
	read, calls := c.Bytes(), c.Calls() // everything this client has read: the meter saves all of it, and none of its own writes
	// Another process (a worker) adds its own row; the page sums every source.
	if _, err := c.Exec(ctx, `INSERT INTO db_usage (day, source, bytes, calls) VALUES (now() AT TIME ZONE 'UTC', 'worker', 5, 2)`); err != nil {
		t.Fatal(err)
	}
	u, ok, err := db.ReadUsage(ctx, c, time.Now())
	if err != nil || !ok {
		t.Fatalf("ReadUsage: ok=%v err=%v", ok, err)
	}
	if u.TodayBytes != read+5 || u.MonthBytes != read+5 || u.TodayCalls != calls+2 {
		t.Errorf("usage = %+v, want %d bytes today and in the month and %d calls", u, read+5, calls+2)
	}
	res, err := c.Query(ctx, `SELECT count(*) FROM db_usage WHERE source = 'ui'`)
	if err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := res.Row(0).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("two flushes of a day are one row: rows=%d err=%v", rows, err)
	}
}
