package main

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRollingTailAndResolveFromBound(t *testing.T) {
	var tail rollingTail
	_, _ = tail.Write([]byte("line 1\n\nline 2\r\n"))
	got := tail.snapshot()
	if len(got) != 2 || got[0] != "line 1" || got[1] != "line 2" {
		t.Fatalf("tail = %+v", got)
	}

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reqID := "r-20261128-090000-1234"
	if _, err := home.Create(reqID, map[string]any{"title": "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Type:   record.EvProductBound,
		Detail: map[string]any{"repo": "/tmp/t12/bakery-blog", "github": "acme/bakery-blog"},
	}); err != nil {
		t.Fatal(err)
	}
	dir, prod, gh := resolveFromBound(home, reqID, "", "")
	if prod != "bakery-blog" || gh != "acme/bakery-blog" || dir == "" {
		t.Fatalf("resolveFromBound = %q, %q, %q", dir, prod, gh)
	}
}
