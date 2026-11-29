package db_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

func TestRoundTripTypes(t *testing.T) {
	c := dbtest.Scratch(t)
	row, err := c.QueryRow(ctx(t), `SELECT $1::int, $2::bigint, $3::float8, $4::bool, $5::text, $6::bytea, $7::timestamptz, $8::jsonb, $9::text, $10::text[]`,
		-5, int64(1)<<53+1, 2.5, true, "héllo", []byte{0, 1, 255}, time.Date(2026, 5, 6, 7, 8, 9, 123456000, time.UTC),
		map[string]any{"k": []int{1, 2}}, nil, db.TextArray{"a b", `q"t`})
	if err != nil {
		t.Fatal(err)
	}
	var (
		i   int
		b   int64
		f   float64
		ok  bool
		s   string
		by  []byte
		ts  time.Time
		j   struct{ K []int }
		nul *string
		arr string
	)
	if err := row.Scan(&i, &b, &f, &ok, &s, &by, &ts, &j, &nul, &arr); err != nil {
		t.Fatal(err)
	}
	if i != -5 || b != 1<<53+1 || f != 2.5 || !ok || s != "héllo" || string(by) != "\x00\x01\xff" || !ts.Equal(time.Date(2026, 5, 6, 7, 8, 9, 123456000, time.UTC)) ||
		len(j.K) != 2 || nul != nil || arr != `{"a b","q\"t"}` {
		t.Fatalf("round trip: %v %v %v %v %q %v %v %v %v %q", i, b, f, ok, s, by, ts, j, nul, arr)
	}
}

func TestTypedErrors(t *testing.T) {
	c := dbtest.Scratch(t)
	if _, err := c.Exec(ctx(t), `CREATE TABLE u (id int PRIMARY KEY, name text UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx(t), `INSERT INTO u VALUES (1, 'a')`); err != nil {
		t.Fatal(err)
	}
	_, err := c.Exec(ctx(t), `INSERT INTO u VALUES (2, 'a')`)
	var de *db.Error
	if !errors.Is(err, db.ErrUnique) || !db.IsUnique(err, "u_name_key") || !errors.As(err, &de) || de.Code != "23505" || de.Constraint != "u_name_key" {
		t.Fatalf("unique violation = %v", err)
	}
	if _, err := c.QueryRow(ctx(t), `SELECT id FROM u WHERE id = $1`, 99); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing row = %v, want ErrNotFound", err)
	}
	if _, err := c.Query(ctx(t), `SELECT nope`); err == nil || errors.Is(err, db.ErrTransient) {
		t.Fatalf("a SQL error is final: %v", err)
	}
	if _, err := c.Exec(ctx(t), `INSERT INTO u VALUES ($1, $2)`, "x", "y"); err == nil {
		t.Fatal("a bad parameter must fail")
	}
}

func TestBatchIsOneTransaction(t *testing.T) {
	c := dbtest.Scratch(t)
	if _, err := c.Exec(ctx(t), `CREATE TABLE n (id int PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	_, err := c.Batch(ctx(t),
		db.S(`INSERT INTO n VALUES (1)`),
		db.S(`INSERT INTO n VALUES (2)`),
		db.S(`INSERT INTO n VALUES (1)`))
	if !errors.Is(err, db.ErrUnique) {
		t.Fatalf("batch error = %v", err)
	}
	res, err := c.Query(ctx(t), `SELECT count(*) FROM n`)
	var n int
	if err != nil || res.Row(0).Scan(&n) != nil || n != 0 {
		t.Fatalf("a failed batch must leave nothing behind: n=%d err=%v", n, err)
	}
	out, err := c.Batch(ctx(t), db.S(`INSERT INTO n VALUES (1) RETURNING id`), db.S(`INSERT INTO n VALUES (2)`), db.Idem(`SELECT count(*) FROM n`))
	if err != nil || len(out) != 3 || out[0].Len() != 1 || out[1].Affected != 1 {
		t.Fatalf("batch results: %v %v", out, err)
	}
	if err := out[2].Row(0).Scan(&n); err != nil || n != 2 {
		t.Fatalf("a later statement sees the earlier ones: n=%d err=%v", n, err)
	}
}

func TestDocsCompareAndSwap(t *testing.T) {
	c := dbtest.New(t)
	type cfg struct{ N int }
	d, err := c.PutDoc(ctx(t), "k", "a", cfg{1}, db.Absent)
	if err != nil || d.Rev != 1 {
		t.Fatalf("create: %v %v", d, err)
	}
	if _, err := c.PutDoc(ctx(t), "k", "a", cfg{2}, db.Absent); !errors.Is(err, db.ErrRevMismatch) {
		t.Fatalf("second create = %v", err)
	}
	if _, err := c.PutDoc(ctx(t), "k", "a", cfg{2}, 7); !errors.Is(err, db.ErrRevMismatch) {
		t.Fatalf("stale rev = %v", err)
	}
	d, err = c.PutDoc(ctx(t), "k", "a", cfg{3}, 1)
	if err != nil || d.Rev != 2 {
		t.Fatalf("update: %v %v", d, err)
	}
	if _, err := c.GetDoc(ctx(t), "k", "zz"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("get missing = %v", err)
	}

	// 8 concurrent increments through UpdateDoc: none is lost.
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			_, err := c.UpdateDoc(ctx(t), "k", "counter", func(cur json.RawMessage, exists bool) (any, error) {
				v := cfg{}
				if exists {
					_ = json.Unmarshal(cur, &v)
				}
				v.N++
				return v, nil
			})
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.GetDoc(ctx(t), "k", "counter")
	var v cfg
	if err != nil || got.Decode(&v) != nil || v.N != 8 || got.Rev != 8 {
		t.Fatalf("counter = %+v rev %d err %v, want 8", v, got.Rev, err)
	}
	list, err := c.ListDocs(ctx(t), "k", "")
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %v %v", list, err)
	}
	if err := c.DeleteDoc(ctx(t), "k", "a"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDoc(ctx(t), "k", "a"); err != nil {
		t.Fatal(err)
	}
}

func TestLogAppendRead(t *testing.T) {
	c := dbtest.New(t)
	var last int64
	for i := range 3 {
		id, err := c.AppendLog(ctx(t), "s", map[string]int{"i": i})
		if err != nil || id <= last {
			t.Fatalf("append %d: id %d err %v", i, id, err)
		}
		last = id
	}
	all, err := c.ReadLog(ctx(t), "s", 0, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("read = %v %v", all, err)
	}
	rest, err := c.ReadLog(ctx(t), "s", all[0].ID, 1)
	if err != nil || len(rest) != 1 || rest[0].ID != all[1].ID {
		t.Fatalf("paged read = %v %v", rest, err)
	}
	if other, _ := c.ReadLog(ctx(t), "other", 0, 0); len(other) != 0 {
		t.Fatal("streams are separate")
	}
}
