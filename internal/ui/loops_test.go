package ui

import (
	"context"
	"fmt"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// A cloud function has no long-lived process: every loop that polls the database on a timer would burn the
// database's transfer for as long as an instance stays warm. GitHub is followed through webhooks and the observer
// and the long jobs run in the worker, so the function starts neither loop.
func TestACloudServerStartsNoBackgroundLoops(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: home, Access: access.Open(home.DB), Cloud: stubCloudBackend{}}
	srv.Handler()
	t.Cleanup(srv.Close)
	if srv.observerLoop() != nil {
		t.Fatal("the cloud function started the observer loop")
	}
	if srv.boardLoop.stop != nil {
		t.Fatal("the cloud function started the board sync loop")
	}
}

func TestASelfHostedServerStartsItsLoops(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: home, Access: access.Open(home.DB)}
	srv.Handler()
	t.Cleanup(srv.Close)
	if srv.observerLoop() == nil {
		t.Fatal("a self-hosted server did not start the observer loop")
	}
	if srv.boardLoop.stop == nil {
		t.Fatal("a self-hosted server did not start the board sync loop")
	}
}

func TestTheObserverLogIsReadOnceThenOnlyWhatWasAppended(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: home, Access: access.Open(home.DB)}
	ctx := context.Background()
	for i := range 3 {
		if _, err := home.DB.AppendLog(ctx, observer.LogStream, observer.Entry{Request: fmt.Sprintf("r-%d", i), Kind: observer.Kinds[0]}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := srv.observerEntries()
	if err != nil || len(got) != 3 {
		t.Fatalf("first read: %d entries, %v; want 3", len(got), err)
	}
	if _, err := home.DB.AppendLog(ctx, observer.LogStream, observer.Entry{Request: "r-3", Kind: observer.Kinds[0]}); err != nil {
		t.Fatal(err)
	}
	before := home.DB.Bytes()
	got, err = srv.observerEntries()
	if err != nil || len(got) != 4 || got[3].Request != "r-3" {
		t.Fatalf("second read: %v, %v; want the 4 entries ending in r-3", got, err)
	}
	if n := home.DB.Bytes() - before; n > 2000 {
		t.Fatalf("the second read moved %d bytes; it should fetch only the new line", n)
	}
}
