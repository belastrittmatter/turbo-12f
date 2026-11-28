package docschat_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/docschat"
)

func writeCorpusDir(t *testing.T, full string, toc string, withTOC bool) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "llms-full.txt"), []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	if withTOC {
		if err := os.WriteFile(filepath.Join(dir, "llms.txt"), []byte(toc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sampleCorpus(t *testing.T) *docschat.Corpus {
	t.Helper()
	full := strings.Join([]string{
		"# turbo-12f documentation (/docs/)",
		"",
		"Overview of the software factory and core invariants.",
		"",
		"# CLI reference (/docs/reference/cli)",
		"",
		"```markdown",
		"# Example fenced heading (/docs/should-not-split)",
		"t12 ui --serve-dir ./out",
		"```",
		"",
		"Use `t12 ask` and `t12 run` for v2 requests.",
		"",
		"# Configuration reference (/docs/reference/configuration/)",
		"",
		"Set `T12_THINKING` and `GEMINI_API_KEY` in `~/.config/t12/env`.",
	}, "\n")
	dir := writeCorpusDir(t, full, "# Custom TOC\n- [CLI](/docs/reference/cli)", true)
	c, err := docschat.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLoadDirAndNormalizeDocURL(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"/docs", "/docs"},
		{"/docs/", "/docs"},
		{"/docs/reference/cli/", "/docs/reference/cli"},
		{"/docs/reference/cli#flags", "/docs/reference/cli"},
		{"/docs/reference/cli?q=1#top", "/docs/reference/cli"},
		{"/docs/./reference/../architecture/overview", "/docs/architecture/overview"},
		{"/docs/../secret", ""},
		{"/docs-extra/page", ""},
		{"//evil.test/docs/cli", ""},
		{"https://evil.test/docs/cli", ""},
		{"http://localhost/docs/cli", ""},
		{"javascript:alert(1)", ""},
		{"/other/page", ""},
		{"/docs\\evil", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := docschat.NormalizeDocURL(tc.in); got != tc.want {
			t.Errorf("NormalizeDocURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := docschat.LoadDir(t.TempDir()); err == nil {
		t.Fatal("expected error when llms-full.txt is missing")
	}

	emptyDir := writeCorpusDir(t, "plain markdown without docs headers\n", "", false)
	if _, err := docschat.LoadDir(emptyDir); err == nil {
		t.Fatal("expected error when llms-full.txt has zero pages")
	}

	c := sampleCorpus(t)
	if len(c.Pages) != 3 {
		t.Fatalf("len(Pages) = %d, want 3 (fenced heading split?)", len(c.Pages))
	}
	for _, wantURL := range []string{"/docs", "/docs/reference/cli", "/docs/reference/configuration"} {
		if _, ok := c.ByURL[wantURL]; !ok {
			t.Fatalf("missing page %q in ByURL", wantURL)
		}
	}
	if _, _, ok := c.ResolveCitation("/docs/should-not-split"); ok {
		t.Fatal("fenced heading leaked into corpus ByURL")
	}
	if !strings.Contains(c.ByURL["/docs/reference/cli"].Content, "# Example fenced heading (/docs/should-not-split)") {
		t.Fatalf("fenced heading stripped from content: %q", c.ByURL["/docs/reference/cli"].Content)
	}
	if u, title, ok := c.ResolveCitation("/docs/reference/cli/#v2"); !ok || u != "/docs/reference/cli#v2" || title != "CLI reference" {
		t.Fatalf("ResolveCitation = (%q, %q, %v)", u, title, ok)
	}
	if !strings.Contains(c.TOC, "# Custom TOC") {
		t.Fatalf("expected llms.txt to populate TOC, got %q", c.TOC)
	}

	noTOCDir := writeCorpusDir(t, "# Docs Home (/docs)\n\nHello\n\n# Guide (/docs/guide)\n\nSteps\n", "", false)
	noTOCCorpus, err := docschat.LoadDir(noTOCDir)
	if err != nil {
		t.Fatal(err)
	}
	if noTOCCorpus.TOC != "- [Docs Home](/docs)\n- [Guide](/docs/guide)" {
		t.Fatalf("generated TOC = %q", noTOCCorpus.TOC)
	}
}

func TestSelectContextRankingPinningAndBudgets(t *testing.T) {
	t.Parallel()

	var pages strings.Builder
	fmt.Fprintf(&pages, "# Overview (/docs)\n\nFactory overview and quick links.\n\n")
	for i := 1; i <= 10; i++ {
		pad := strings.Repeat("filler ", 40)
		switch i {
		case 4:
			fmt.Fprintf(&pages, "# Sandbox Cages (/docs/architecture/sandbox-%d)\n\nLandlock and docker isolation details. %s\n\n", i, pad)
		case 7:
			fmt.Fprintf(&pages, "# Observer Loop (/docs/architecture/observer-%d)\n\nSandbox note once in body. %s\n\n", i, pad)
		default:
			fmt.Fprintf(&pages, "# Topic %d (/docs/topic-%d)\n\nUnrelated module guide %d. %s\n\n", i, i, i, pad)
		}
	}
	dir := writeCorpusDir(t, pages.String(), "", false)
	c, err := docschat.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	full := c.SelectContext("anything", "/docs/topic-3/", nil, 0)
	if len(full) != len(c.Pages) || full[0].URL != "/docs/topic-3" {
		t.Fatalf("full corpus with maxBytes=0: len=%d first=%q", len(full), full[0].URL)
	}

	smallBudget := c.RawBytes / 2
	ranked := c.SelectContext("sandbox cages", "/docs/topic-2", nil, smallBudget)
	if len(ranked) < 2 {
		t.Fatalf("expected pinned currentPage + top match, got %d pages", len(ranked))
	}
	if ranked[0].URL != "/docs/topic-2" {
		t.Fatalf("expected currentPage pinned first, got %q", ranked[0].URL)
	}
	if ranked[1].URL != "/docs/architecture/sandbox-4" {
		t.Fatalf("expected exact title/URL match ranked after currentPage, got %q", ranked[1].URL)
	}
	totalBytes := 0
	for _, p := range ranked {
		totalBytes += p.Bytes
	}
	if totalBytes > smallBudget {
		t.Fatalf("selected bytes %d exceeded budget %d", totalBytes, smallBudget)
	}

	offTopic := c.SelectContext("chocolate croissant recipe", "/docs/nonexistent", nil, smallBudget)
	if len(offTopic) != 1 || offTopic[0].URL != "/docs" {
		t.Fatalf("off-topic query with invalid currentPage selected %+v, want only /docs", offTopic)
	}

	var manyMatching strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&manyMatching, "# Pipeline Stage %d (/docs/stage-%d)\n\nPipeline execution details for stage %d.\n\n", i, i, i)
	}
	cMany, err := docschat.LoadDir(writeCorpusDir(t, manyMatching.String(), "", false))
	if err != nil {
		t.Fatal(err)
	}
	capped := cMany.SelectContext("pipeline stage", "", nil, cMany.RawBytes-1)
	if len(capped) != 8 {
		t.Fatalf("expected hard cap of 8 pages, got %d", len(capped))
	}
}
