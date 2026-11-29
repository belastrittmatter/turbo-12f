package record_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestConnectedProjectsRegistryRoundTripsAndUpserts(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	list, err := h.ConnectedProjects()
	if err != nil || len(list) != 0 {
		t.Fatalf("empty connected projects: list=%v err=%v", list, err)
	}
	if err := h.RegisterProject(record.ConnectedProject{
		Name:          "shop",
		RepoDir:       "/tmp/shop",
		Repository:    "acme/shop",
		DefaultBranch: "main",
		StagingBranch: "staging",
		ConnectedAt:   "2026-01-01T00:00:00Z",
		ConnectedBy:   "op@example.com",
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterProject(record.ConnectedProject{
		Name:          "shop",
		RepoDir:       "/tmp/shop",
		Repository:    "ACME/shop",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	list, err = h.ConnectedProjects()
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 upserted project, got %+v err=%v", list, err)
	}
	if list[0].ConnectedBy != "op@example.com" || list[0].ConnectedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("expected preserved ConnectedBy and ConnectedAt, got %+v", list[0])
	}
	if err := h.RegisterProject(record.ConnectedProject{
		Name:       "shop",
		RepoDir:    "/tmp/evil",
		Repository: "evil/shop",
	}); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("expected slug hijack rejection, got: %v", err)
	}
	if err := h.RegisterProject(record.ConnectedProject{
		Name:       "renamed-shop",
		RepoDir:    "/tmp/shop",
		Repository: "acme/shop",
	}); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("expected repository rename rejection, got: %v", err)
	}
	found, ok, err := h.FindProjectByRepo("acme/shop")
	if err != nil || !ok || found.Name != "shop" {
		t.Fatalf("FindProjectByRepo: ok=%v found=%+v err=%v", ok, found, err)
	}
	foundName, ok, err := h.FindProjectByName("shop")
	if err != nil || !ok || foundName.Repository != "ACME/shop" {
		t.Fatalf("FindProjectByName: ok=%v found=%+v err=%v", ok, foundName, err)
	}
}
