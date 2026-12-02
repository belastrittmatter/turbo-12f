package recordtest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func New(t testing.TB) record.Home {
	t.Helper()
	h, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func Env(h record.Home) []string {
	return []string{db.EnvURL + "=" + dbtest.URL(), db.EnvTestSchema + "=" + h.DB.Schema()}
}

func Kept(t testing.TB, k *dbtest.Keep, dir string) record.Home {
	t.Helper()
	h, err := record.Open(k.New(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func Restamp(t testing.TB, h record.Home, req string, at map[int]time.Time) {
	t.Helper()
	ctx, stream := context.Background(), record.RequestStream(req)
	h.ForgetEvents(req)
	defer h.ForgetEvents(req)
	rows, err := h.DB.ReadEvents(ctx, stream, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.DB.PurgeEvents(ctx, stream); err != nil {
		t.Fatal(err)
	}
	prev := record.Genesis(req)
	for i, r := range rows {
		var m map[string]any
		if err := store.Decode(r.Line, &m); err != nil {
			t.Fatal(err)
		}
		if when, ok := at[i]; ok {
			m["ts"] = float64(when.UnixMicro()) / 1e6
		}
		m["prev"] = prev
		m["hash"] = ""
		line, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := db.ChainHash(line)
		if err != nil {
			t.Fatal(err)
		}
		m["hash"] = sum
		if line, err = json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if err := h.DB.AppendEvent(ctx, stream, record.Genesis(req), db.EventRow{Seq: r.Seq, Prev: prev, Hash: sum, Line: line}); err != nil {
			t.Fatal(err)
		}
		prev = sum
	}
}

func Corrupt(t testing.TB, h record.Home, req string) {
	t.Helper()
	ctx, stream := context.Background(), record.RequestStream(req)
	h.ForgetEvents(req)
	defer h.ForgetEvents(req)
	if err := h.DB.PurgeEvents(ctx, stream); err != nil {
		t.Fatal(err)
	}
	if err := h.DB.AppendEvent(ctx, stream, record.Genesis(req), db.EventRow{Seq: 1, Prev: record.Genesis(req), Hash: "x", Line: []byte(`["not an event"]`)}); err != nil {
		t.Fatal(err)
	}
}
