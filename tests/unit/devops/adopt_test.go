package devops_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func initExistingRepo(t *testing.T, branch string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "existing")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", branch},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial commit"},
	} {
		if _, err := gitio.Run(dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

func TestAdoptExistingRepoIsNonDestructiveAndIdempotent(t *testing.T) {
	t.Parallel()
	t.Run("main branch untouched and staging created with detected config", func(t *testing.T) {
		t.Parallel()
		repo := initExistingRepo(t, "main", map[string]string{
			"go.mod":       "module example.com/demo\n\ngo 1.24\n",
			"main_test.go": "package main\n",
		})
		mainBefore, err := gitio.Exec.RevParse(repo, "refs/heads/main")
		if err != nil {
			t.Fatal(err)
		}
		res, err := devops.Adopt(repo, devops.AdoptOptions{
			Slug:       "demo-app",
			Repository: "acme/demo-app",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Adopted || res.MainBranch != "main" || res.StagingBranch != "staging" || res.Product.Repository != "acme/demo-app" {
			t.Fatalf("unexpected adopt result: %+v", res)
		}
		mainAfter, err := gitio.Exec.RevParse(repo, "refs/heads/main")
		if err != nil {
			t.Fatal(err)
		}
		if mainAfter != mainBefore {
			t.Fatalf("main moved from %s to %s", mainBefore, mainAfter)
		}
		if got, err := gitio.Exec.FileAt(repo, "main", product.ProductPath); err != nil || got != nil {
			t.Fatalf("main must remain untouched, got %s err=%v", got, err)
		}
		if got, err := gitio.Exec.FileAt(repo, "staging", product.ProductPath); err != nil || got == nil {
			t.Fatalf("staging must hold .t12/product.json, err=%v", err)
		}

		again, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "other", Repository: "acme/demo-app"})
		if err != nil {
			t.Fatal(err)
		}
		if again.Adopted || again.StagingCommit != res.StagingCommit || again.Slug != "demo-app" {
			t.Fatalf("second adopt was not idempotent: %+v vs %+v", again, res)
		}
		if _, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "other", Repository: "other/repo"}); err == nil {
			t.Fatal("expected error when existing staging config belongs to another repository")
		}
	})

	t.Run("handles master and staging default branches", func(t *testing.T) {
		t.Parallel()
		masterRepo := initExistingRepo(t, "master", map[string]string{
			"README.md": "hello\n",
			"go.mod":    "module example.com/legacy\n\ngo 1.24\n",
		})
		res, err := devops.Adopt(masterRepo, devops.AdoptOptions{
			Slug:          "legacy-app",
			Repository:    "acme/legacy-app",
			DefaultBranch: "master",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.MainBranch != "master" || res.StagingBranch != "staging" {
			t.Fatalf("unexpected branches for master repo: %+v", res)
		}

		stagingDefaultRepo := initExistingRepo(t, "staging", map[string]string{
			"README.md": "hello\n",
			"go.mod":    "module example.com/stg\n\ngo 1.24\n",
		})
		res2, err := devops.Adopt(stagingDefaultRepo, devops.AdoptOptions{
			Slug:          "stg-app",
			Repository:    "acme/stg-app",
			DefaultBranch: "staging",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res2.MainBranch != "staging" || res2.StagingBranch != "t12-staging" {
			t.Fatalf("expected t12-staging when main is staging, got %+v", res2)
		}
	})

	t.Run("preserves unrelated staging branch and honors gitignore .t12", func(t *testing.T) {
		t.Parallel()
		repo := initExistingRepo(t, "main", map[string]string{
			"README.md":  "hi\n",
			"go.mod":     "module example.com/ignored\n\ngo 1.24\n",
			".gitignore": ".t12/\n",
		})
		if _, err := gitio.Run(repo, "branch", "staging", "main"); err != nil {
			t.Fatal(err)
		}
		unrelatedBefore, _ := gitio.Exec.RevParse(repo, "refs/heads/staging")

		res, err := devops.Adopt(repo, devops.AdoptOptions{
			Slug:       "ignored-t12",
			Repository: "acme/ignored-t12",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.StagingBranch != product.FallbackStagingBranch {
			t.Fatalf("expected %s to preserve unrelated staging, got %q", product.FallbackStagingBranch, res.StagingBranch)
		}
		unrelatedAfter, _ := gitio.Exec.RevParse(repo, "refs/heads/staging")
		if unrelatedAfter != unrelatedBefore {
			t.Fatalf("unrelated staging moved: %s -> %s", unrelatedBefore, unrelatedAfter)
		}
		if got, err := gitio.Exec.FileAt(repo, "t12-staging", product.ProductPath); err != nil || got == nil {
			t.Fatalf("expected %s on t12-staging despite .gitignore, got=%v err=%v", product.ProductPath, len(got), err)
		}
	})

	t.Run("rejects unknown stack without leaving staging branch and accepts configured .t12/product.json", func(t *testing.T) {
		t.Parallel()
		plainRepo := initExistingRepo(t, "main", map[string]string{
			"index.html": "<h1>Hello</h1>\n",
			"README.md":  "Static page\n",
		})
		_, err := devops.Adopt(plainRepo, devops.AdoptOptions{
			Slug:       "plain-site",
			Repository: "acme/plain-site",
		})
		if err == nil || !strings.Contains(err.Error(), product.ProductPath) {
			t.Fatalf("expected error mentioning %s, got: %v", product.ProductPath, err)
		}
		if gitio.Exec.BranchExists(plainRepo, product.DefaultStagingBranch) || gitio.Exec.BranchExists(plainRepo, product.FallbackStagingBranch) {
			t.Fatal("failed Adopt left an orphan staging branch behind")
		}

		configuredJSON := `{
  "schema": 1,
  "name": "ruby-site",
  "type": "web-app",
  "stack": "Ruby / Jekyll",
  "branches": {"main": "main", "staging": "staging"},
  "delivery": {"target": "cloudflare-workers"},
  "commands": {
    "install": ["bundle", "install"],
    "build": ["bundle", "exec", "jekyll", "build"],
    "lint": ["true"],
    "typecheck": ["true"],
    "unit": ["bundle", "exec", "rspec"],
    "unit_files": ["bundle", "exec", "rspec", "{files}"],
    "deploy_dry_run": ["bundle", "exec", "jekyll", "build"]
  },
  "globs": {"test": ["spec/**/*_spec.rb"], "source": ["_layouts/**", "*.html"]}
}
`
		configuredRepo := initExistingRepo(t, "main", map[string]string{
			"Gemfile":           "source 'https://rubygems.org'\n",
			product.ProductPath: configuredJSON,
		})
		res, err := devops.Adopt(configuredRepo, devops.AdoptOptions{
			Slug:       "ruby-site",
			Repository: "acme/ruby-site",
		})
		if err != nil {
			t.Fatalf("expected Adopt to succeed with user-configured %s: %v", product.ProductPath, err)
		}
		if !res.Adopted || res.Product.Stack != "Ruby / Jekyll" || res.Product.Repository != "acme/ruby-site" || res.StagingBranch != "staging" {
			t.Fatalf("unexpected adopt result for configured repo: %+v", res)
		}
		again, err := devops.Adopt(configuredRepo, devops.AdoptOptions{
			Slug:       "ruby-site",
			Repository: "acme/ruby-site",
		})
		if err != nil || again.Adopted || again.StagingCommit != res.StagingCommit {
			t.Fatalf("expected second Adopt to be idempotent, got %+v err=%v", again, err)
		}
	})

	t.Run("rejects unsafe branch and unknown product type", func(t *testing.T) {
		t.Parallel()
		repo := initExistingRepo(t, "main", map[string]string{"README.md": "hi\n"})
		if _, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "app", DefaultBranch: "--upload-pack=evil"}); err == nil || !strings.Contains(err.Error(), "branch") {
			t.Fatalf("expected invalid branch error, got: %v", err)
		}
		if _, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "app", ProductType: "mobile-os"}); err == nil || !strings.Contains(err.Error(), "product type") {
			t.Fatalf("expected unknown product type error, got: %v", err)
		}
	})
}
