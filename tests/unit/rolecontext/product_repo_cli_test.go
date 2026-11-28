package rolecontext_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestRepoInitCLICreatesRepoAndDuplicateFails(t *testing.T) {
	t.Parallel()
	homeDir := filepath.Join(t.TempDir(), "home")
	if _, err := record.Open(homeDir); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI(cli.Deps{}, "repo", "init", "--home", homeDir, "--name", "local-shop", "--type", "web-app", "--json")
	if code != 0 {
		t.Fatalf("t12 repo init = %d stderr=%s", code, stderr)
	}
	var got struct {
		Product       string `json:"product"`
		ProductDir    string `json:"product_dir"`
		DefaultBranch string `json:"default_branch"`
		StagingBranch string `json:"staging_branch"`
		Created       bool   `json:"created"`
		ProductType   string `json:"product_type"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("decode repo init json: %v\n%s", err, stdout)
	}
	if got.Product != "local-shop" || !got.Created || got.DefaultBranch != "main" || got.StagingBranch != "staging" || got.ProductType != "web-app" {
		t.Fatalf("unexpected repo init result: %+v", got)
	}
	for _, branch := range []string{"refs/heads/main", "refs/heads/staging"} {
		if _, err := gitio.Exec.RevParse(got.ProductDir, branch); err != nil {
			t.Fatalf("missing initialized branch %s: %v", branch, err)
		}
	}
	if _, _, err := product.LoadRepo(got.ProductDir); err != nil {
		t.Fatalf("product.LoadRepo: %v", err)
	}
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	connected, err := h.ConnectedProducts()
	if err != nil {
		t.Fatal(err)
	}
	if len(connected) != 1 || connected[0].Name != "local-shop" {
		t.Fatalf("products.json = %+v, want local-shop", connected)
	}

	dupCode, _, _ := runCLI(cli.Deps{}, "repo", "init", "--home", homeDir, "--name", "local-shop", "--type", "web-app")
	if dupCode == 0 {
		t.Fatal("duplicate t12 repo init succeeded, want non-zero")
	}
}

func TestAskCLIRepoEnforcementAndLegacyConversationContinuation(t *testing.T) {
	t.Parallel()
	homeDir := t.TempDir()
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}

	code, _, _ := runCLI(cli.Deps{}, "ask", "--home", homeDir, "Build a site")
	if code != 2 {
		t.Fatalf("ask without --product-dir or --repo = %d, want 2", code)
	}
	entries, err := os.ReadDir(h.RequestDir(""))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected ask created entries in requests dir: %v", entries)
	}

	nonGit := t.TempDir()
	code, _, _ = runCLI(cli.Deps{}, "ask", "--home", homeDir, "--product-dir", nonGit, "Build a site")
	if code != 1 {
		t.Fatalf("ask with non-git --product-dir = %d, want 1", code)
	}

	code, stdout, stderr := runCLI(cli.Deps{}, "repo", "init", "--home", homeDir, "--name", "bakery-site", "--type", "web-blog", "--json")
	if code != 0 {
		t.Fatalf("repo init failed: %d %s", code, stderr)
	}
	var initOut struct {
		ProductDir string `json:"product_dir"`
	}
	if err := json.Unmarshal([]byte(stdout), &initOut); err != nil {
		t.Fatal(err)
	}

	fStart := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	deps := cli.Deps{
		AskSession: func(s omprpc.Spec) omprpc.Outcome { return fStart.session(s) },
	}
	code, _, stderr = runCLI(deps, "ask", "--home", homeDir, "--id", "r-repo-1", "--product-dir", initOut.ProductDir, "I want a blog for my bakery")
	if code != 0 {
		t.Fatalf("ask with initialized --product-dir failed: %d %s", code, stderr)
	}
	if probs := h.Verify("r-repo-1"); len(probs) != 0 {
		t.Fatalf("verify r-repo-1: %v", probs)
	}

	fLegacy := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1)},
		{args(t, turn1, func(m map[string]any) {
			m["questions"] = []any{}
		})},
	}}
	if _, err := rolecontext.Start(h, "r-legacy-1", request, fLegacy.opts("omp")); err != nil {
		t.Fatal(err)
	}
	legacyDeps := cli.Deps{
		AskSession: func(s omprpc.Spec) omprpc.Outcome { return fLegacy.session(s) },
	}
	code, _, stderr = runCLI(legacyDeps, "ask", "--home", homeDir, "--conversation", "r-legacy-1", "--answer", "Keep it warm")
	if code != 0 {
		t.Fatalf("continuing legacy repo-less conversation failed: %d %s", code, stderr)
	}
}
