package record_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestConnectedProductsRegistryRoundTripsAndUpserts(t *testing.T) {
	t.Parallel()
	h, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	list, err := h.ConnectedProducts()
	if err != nil || len(list) != 0 {
		t.Fatalf("empty connected products: list=%v err=%v", list, err)
	}
	if err := h.RegisterProduct(record.ConnectedProduct{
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
	if err := h.RegisterProduct(record.ConnectedProduct{
		Name:          "shop",
		RepoDir:       "/tmp/shop",
		Repository:    "ACME/shop",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	list, err = h.ConnectedProducts()
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 upserted product, got %+v err=%v", list, err)
	}
	if list[0].ConnectedBy != "op@example.com" || list[0].ConnectedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("expected preserved ConnectedBy and ConnectedAt, got %+v", list[0])
	}
	if err := h.RegisterProduct(record.ConnectedProduct{
		Name:       "shop",
		RepoDir:    "/tmp/evil",
		Repository: "evil/shop",
	}); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("expected slug hijack rejection, got: %v", err)
	}
	if err := h.RegisterProduct(record.ConnectedProduct{
		Name:       "renamed-shop",
		RepoDir:    "/tmp/shop",
		Repository: "acme/shop",
	}); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("expected repository rename rejection, got: %v", err)
	}
	found, ok, err := h.FindProductByRepo("acme/shop")
	if err != nil || !ok || found.Name != "shop" {
		t.Fatalf("FindProductByRepo: ok=%v found=%+v err=%v", ok, found, err)
	}
	foundName, ok, err := h.FindProductByName("shop")
	if err != nil || !ok || foundName.Repository != "ACME/shop" {
		t.Fatalf("FindProductByName: ok=%v found=%+v err=%v", ok, foundName, err)
	}
}
