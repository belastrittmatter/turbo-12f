package rolecontext_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestAdoptedExistingRepoGroundsContextCreatorAndConfirmsOnStagingBranch(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "web-shop")
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"package.json": `{"name":"web-shop","description":"Matcha store","scripts":{"build":"vite build","test":"vitest run"},"dependencies":{"react":"^19.0.0"},"devDependencies":{"typescript":"^5.8.0"}}`,
		"README.md":    "# Web Shop\n\nSells ceremonial matcha online.\n",
		"src/app.tsx":  "export function App() { return null }\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "staging"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial commit"},
	} {
		if _, err := gitio.Run(repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	defaultBefore, err := gitio.Exec.RevParse(repo, "refs/heads/staging")
	if err != nil {
		t.Fatal(err)
	}

	adopted, err := devops.Adopt(repo, devops.AdoptOptions{
		Slug:          "web-shop",
		Repository:    "acme/web-shop",
		DefaultBranch: "staging",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !adopted.Adopted || adopted.StagingBranch != "t12-staging" {
		t.Fatalf("unexpected adopt result: %+v", adopted)
	}

	turnPayload := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal":         map[string]any{"text": "Add dark mode toggle", "quote": "Add a dark mode toggle"},
			"users":        map[string]any{"text": "Shoppers on desktop and mobile", "quote": "shoppers"},
			"pages":        map[string]any{"text": "Keep existing storefront pages", "quote": "storefront"},
			"core_journey": map[string]any{"text": "Toggle theme in header", "quote": "toggle theme"},
			"look":         map[string]any{"text": "Existing clean layout with dark palette", "quote": "dark palette"},
			"out_of_scope": map[string]any{"text": "No checkout redesign", "quote": "no checkout redesign"},
		}
		m["questions"] = []any{}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "dark-mode"
		ch["title"] = "Dark mode toggle"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
		req := reqs[0].(map[string]any)
		req["keeps"] = true
	})

	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{turnPayload}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo

	promptInput := "Add a dark mode toggle for shoppers on the storefront to toggle theme with a dark palette and no checkout redesign."
	res, err := rolecontext.Start(h, "r-existing-1", promptInput, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ready {
		t.Fatalf("expected ready conversation, waiting=%q", res.Waiting)
	}

	prompt := f.specs[0].Prompt
	for _, want := range []string{
		"Repository: acme/web-shop",
		"React / TypeScript",
		"src/",
		"Sells ceremonial matcha online.",
		"maintains or improves an existing repository",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}

	draft := loadDraft(t, h, res)
	if !draft.ExistingProject || draft.Repository != "acme/web-shop" || draft.Project != "web-shop" {
		t.Fatalf("draft missing existing repo metadata: %+v", draft)
	}

	view, err := rolecontext.View(h, "r-existing-1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Repository != "acme/web-shop" || view.DefaultBranch != "staging" || view.StagingBranch != "t12-staging" {
		t.Fatalf("unexpected view repo metadata: %+v", view)
	}

	conf, err := rolecontext.Confirm(h, "r-existing-1", "op@example.com", repo)
	if err != nil {
		t.Fatal(err)
	}
	if conf.ChangeID != "dark-mode" {
		t.Fatalf("unexpected change id: %+v", conf)
	}
	defaultAfter, err := gitio.Exec.RevParse(repo, "refs/heads/staging")
	if err != nil {
		t.Fatal(err)
	}
	if defaultAfter != defaultBefore {
		t.Fatalf("default branch changed after confirm: %s -> %s", defaultBefore, defaultAfter)
	}
	if _, err := spec.LoadAt(repo, "t12-staging", "dark-mode"); err != nil {
		t.Fatalf("change not committed to t12-staging: %v", err)
	}
	if probs := h.Verify("r-existing-1"); len(probs) != 0 {
		t.Fatalf("home.Verify failed: %v", probs)
	}

	evs, err := h.Events("r-existing-1")
	if err != nil {
		t.Fatal(err)
	}
	repoMeta, _ := evs[0].Detail["repository"].(map[string]any)
	if repoMeta["slug"] != "acme/web-shop" || repoMeta["default_branch"] != "staging" {
		t.Fatalf("unexpected EvRequestOpened repository metadata: %#v", evs[0].Detail)
	}
	sum, err := rolecontext.HomeSummary(h, "r-existing-1")
	if err != nil || sum.Project != "web-shop" || sum.Repository != "acme/web-shop" {
		t.Fatalf("HomeSummary mismatch: %+v err=%v", sum, err)
	}
}

func TestExistingRepoOverviewBlocksSymlinkLeaksAndTruncatesValidUTF8(t *testing.T) {
	t.Parallel()
	secretPath := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secretPath, []byte(`{"name":"SUPERSECRET_PKG"} SUPERSECRET_README`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "sym-shop")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(repo, "package.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(repo, "README.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/sym\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "symlinks"},
	} {
		if _, err := gitio.Run(repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if _, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "sym-shop", Repository: "acme/sym-shop", ProjectType: "web-blog"}); err != nil {
		t.Fatal(err)
	}

	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, set("must_haves", map[string]any{}))}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Start(h, "r-sym-1", "Check overview safety", opts); err != nil {
		t.Fatal(err)
	}
	prompt := f.specs[0].Prompt
	if strings.Contains(prompt, "SUPERSECRET") {
		t.Fatalf("symlink contents leaked into context prompt:\n%s", prompt)
	}

	utfRepo := filepath.Join(t.TempDir(), "utf-shop")
	if err := os.MkdirAll(utfRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	bigReadme := strings.Repeat("こんにちは", 600)
	if err := os.WriteFile(filepath.Join(utfRepo, "README.md"), []byte(bigReadme), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(utfRepo, "go.mod"), []byte("module example.com/utf\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "utf8 readme"},
	} {
		if _, err := gitio.Run(utfRepo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if _, err := devops.Adopt(utfRepo, devops.AdoptOptions{Slug: "utf-shop", Repository: "acme/utf-shop", ProjectType: "web-blog"}); err != nil {
		t.Fatal(err)
	}
	f2 := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, set("must_haves", map[string]any{}))}}}
	opts2 := f2.opts("omp")
	opts2.ProjectDir = utfRepo
	if _, err := rolecontext.Start(h, "r-utf-1", "Check UTF-8 truncation", opts2); err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(f2.specs[0].Prompt) {
		t.Fatal("truncated prompt contains invalid UTF-8 bytes")
	}
}
