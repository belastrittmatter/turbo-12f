package access

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestSessionsAndLinksAreStoredHashed(t *testing.T) {
	s, op := newAccountStore(t)
	link, ok, err := s.SignInLink(op.Email)
	if err != nil || !ok {
		t.Fatalf("SignInLink: ok=%v err=%v", ok, err)
	}
	session, _, err := s.SignInPassword(op.Email, "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, col, plain string }{{"auth_tokens", "token", link}, {"sessions", "id", session}} {
		res, err := s.DB.Query(bg(), fmt.Sprintf(`SELECT %s FROM %s`, c.col, c.table))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for i := range res.Len() {
			var v string
			if err := res.Row(i).Scan(&v); err != nil {
				t.Fatal(err)
			}
			if v == c.plain {
				t.Fatalf("%s holds the secret in the clear", c.table)
			}
			found = found || v == hash(c.plain)
		}
		if !found {
			t.Fatalf("%s has no row for hash(secret)", c.table)
		}
	}
}

func TestConcurrentUpdatesLoseNothing(t *testing.T) {
	s, op := newAccountStore(t)
	const n = 8
	var wg sync.WaitGroup
	slugs := make(chan string, n)
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wt, err := s.CreateTeam(op, "", "Studio", "")
			if err != nil {
				errs <- err
				return
			}
			slugs <- wt.Slug
		}()
	}
	wg.Wait()
	close(slugs)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for slug := range slugs {
		if seen[slug] {
			t.Fatalf("two concurrent CreateTeam calls both got %q", slug)
		}
		seen[slug] = true
	}
	st := mustRead(t, s)
	if len(st.Workspaces) != n || len(seen) != n {
		t.Fatalf("teams stored = %d, created = %d, want %d", len(st.Workspaces), len(seen), n)
	}
}

func TestALinkRedeemsOnceUnderRace(t *testing.T) {
	s, op := newAccountStore(t)
	link, ok, err := s.SignInLink(op.Email)
	if err != nil || !ok {
		t.Fatalf("SignInLink: ok=%v err=%v", ok, err)
	}
	const n = 5
	results := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.Redeem(link, "", "")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	won, lost := 0, 0
	for err := range results {
		switch {
		case err == nil:
			won++
		case errors.Is(err, ErrLink):
			lost++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if won != 1 || lost != n-1 {
		t.Fatalf("redeemed %d times, refused %d times; want 1 and %d", won, lost, n-1)
	}
}

func TestAStaleWriterIsRefusedByTheRevisionCheck(t *testing.T) {
	c := dbtest.New(t)
	s := Open(c)
	if _, _, err := s.AskAccess("op@example.com", AskOptions{FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	_, rev, err := s.load(bg(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.update(func(st *State) ([]map[string]any, error) { return []map[string]any{{"by": "test"}}, nil }); err != nil {
		t.Fatal(err)
	}
	stmts, err := s.writeStmts(State{}, State{}, []map[string]any{{"by": "stale"}}, rev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Batch(bg(), stmts...); !isStale(err) {
		t.Fatalf("a write built on revision %d was not refused: %v", rev, err)
	}
	entries, err := s.ReadLog()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e["by"] == "stale" {
			t.Fatal("the refused transaction left its log entry behind")
		}
	}
}
