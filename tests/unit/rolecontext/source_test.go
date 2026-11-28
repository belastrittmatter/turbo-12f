package rolecontext_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func TestTheSourceIssueIsKeptInTheRequestOpenedEvent(t *testing.T) {
	for source, want := range map[string]any{"acme/shop#42": map[string]any{"ref": "acme/shop#42"}, "": nil} {
		h := newHome(t)
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
		opts := f.opts("omp")
		opts.Source = source
		if _, err := rolecontext.Start(h, "r-1", request, opts); err != nil {
			t.Fatal(err)
		}
		evs, err := h.Events("r-1")
		if err != nil {
			t.Fatal(err)
		}
		got, ok := evs[0].Detail["source"]
		if want == nil && ok || want != nil && fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("source %q: request-opened detail %v", source, evs[0].Detail)
		}
	}
}

func TestStartWithGitHubIssueSnapshotsImmutableEvidenceAndAllowsQuotingIssueWords(t *testing.T) {
	t.Parallel()
	issue := ghissue.Issue{
		Ref:    "acme/bakery#17",
		URL:    "https://github.com/acme/bakery/issues/17",
		Repo:   "acme/bakery",
		Number: 17,
		Title:  "Add sourdough pre-order page",
		Body:   "I want a blog for my bakery where customers see weekend sourdough batches.",
		State:  "closed",
		Author: "baker",
		Labels: []string{"feature"},
		Comments: []ghissue.Comment{
			{ID: 1, Author: "alice", Body: "Show pickup hours on Saturday mornings."},
		},
		TotalComments: 1,
	}
	snap, err := issue.SnapshotJSON()
	if err != nil {
		t.Fatal(err)
	}

	h := newHome(t)
	turnWithIssueQuote := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal": map[string]any{
				"text":  "A bakery blog with weekend sourdough batches",
				"quote": "customers see weekend sourdough batches",
			},
			"core_journey": map[string]any{
				"text":  "Show Saturday morning pickup hours",
				"quote": "Show pickup hours on Saturday mornings.",
			},
		}
	})
	f := &fakeHarness{t: t, turns: [][]map[string]any{{turnWithIssueQuote}}}
	opts := f.opts("omp")
	opts.Issue = &rolecontext.IssueInput{
		Ref:       issue.Ref,
		URL:       issue.URL,
		Title:     issue.Title,
		State:     issue.State,
		Author:    issue.Author,
		InputText: issue.FormatInput("Include gluten-free notice"),
		Snapshot:  snap,
	}

	res, err := rolecontext.Start(h, "r-issue-1", "", opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Turn != 1 {
		t.Fatalf("turn = %d, want 1", res.Turn)
	}
	if probs := h.Verify("r-issue-1"); len(probs) != 0 {
		t.Fatalf("home.Verify failed: %v", probs)
	}

	evs, err := h.Events("r-issue-1")
	if err != nil {
		t.Fatal(err)
	}
	src, _ := evs[0].Detail["source"].(map[string]any)
	if src["ref"] != "acme/bakery#17" || src["url"] != "https://github.com/acme/bakery/issues/17" ||
		src["title"] != "Add sourdough pre-order page" || src["state"] != "closed" || src["author"] != "baker" {
		t.Fatalf("unexpected source metadata: %#v", src)
	}

	var evidenceRef record.Ref
	foundEvidence := false
	for _, ev := range evs {
		if ev.Type == record.EvEvidence && ev.Detail["name"] == "github-issue.json" {
			foundEvidence = true
			refMap, _ := ev.Detail["ref"].(map[string]any)
			evidenceRef = record.Ref{Path: refMap["path"].(string), SHA256: refMap["sha256"].(string)}
		}
	}
	if !foundEvidence {
		t.Fatal("missing github-issue.json evidence event")
	}
	gotSnap, err := h.ReadBlob("r-issue-1", evidenceRef)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ghissue.Issue
	if err := json.Unmarshal(gotSnap, &decoded); err != nil || decoded.Title != issue.Title || len(decoded.Comments) != 1 {
		t.Fatalf("decoded evidence snapshot mismatch: err=%v issue=%+v", err, decoded)
	}

	prompt := f.specs[0].Prompt
	for _, want := range []string{"already closed", "weekend sourdough batches", "Show pickup hours on Saturday mornings.", "Include gluten-free notice"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("context creator prompt missing %q", want)
		}
	}
}

func initSourceTestRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	cat, err := product.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devops.InitProduct(dir, cat, "shop", ""); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAskCLIIssueImportsWithoutPositionalTextAndLeavesNoPartialStateOnError(t *testing.T) {
	t.Parallel()
	t.Run("issue URL only and issue + extra text", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			args []string
			want string
		}{
			{"issue only", []string{"--issue", "https://github.com/acme/shop/issues/9"}, "Add a gift message box"},
			{"issue and note", []string{"--issue", "acme/shop#9", "Keep checkout single-page"}, "Keep checkout single-page"},
		} {
			home := t.TempDir()
			f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
			var out, errb bytes.Buffer
			deps := cli.Deps{
				ReadIssue: func(ref string) (ghissue.Issue, error) {
					if ref != "acme/shop#9" {
						return ghissue.Issue{}, fmt.Errorf("unexpected ref %q", ref)
					}
					return ghissue.Issue{
						Ref:    "acme/shop#9",
						URL:    "https://github.com/acme/shop/issues/9",
						Repo:   "acme/shop",
						Number: 9,
						Title:  "Add a gift message box",
						Body:   "I want a blog for my bakery",
						State:  "open",
						Author: "dana",
					}, nil
				},
				AskSession: func(s omprpc.Spec) omprpc.Outcome {
					return f.session(s)
				},
			}
			cmdArgs := append([]string{"ask", "--home", home, "--id", "r-cli-1", "--product-dir", initSourceTestRepo(t)}, tc.args...)
			if code := cli.Main(cmdArgs, &out, &errb, deps); code != 0 {
				t.Fatalf("%s: exit %d, stdout=%s stderr=%s", tc.name, code, out.String(), errb.String())
			}
			if !strings.Contains(f.specs[0].Prompt, tc.want) {
				t.Errorf("%s: prompt missing %q", tc.name, tc.want)
			}
			h, err := record.Open(home)
			if err != nil {
				t.Fatal(err)
			}
			if probs := h.Verify("r-cli-1"); len(probs) != 0 {
				t.Errorf("%s: verify failed: %v", tc.name, probs)
			}
		}
	})

	t.Run("fetch failure leaves no request directory", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		var out, errb bytes.Buffer
		deps := cli.Deps{
			ReadIssue: func(ref string) (ghissue.Issue, error) {
				return ghissue.Issue{}, errors.New("GitHub authentication is missing or expired; run `gh auth login`")
			},
		}
		code := cli.Main([]string{"ask", "--home", home, "--product-dir", initSourceTestRepo(t), "--issue", "acme/shop#9"}, &out, &errb, deps)
		if code != 1 || !strings.Contains(errb.String(), "gh auth login") {
			t.Fatalf("got exit=%d stderr=%q", code, errb.String())
		}
		if entries, _ := os.ReadDir(filepath.Join(home, "requests")); len(entries) != 0 {
			t.Fatalf("expected no request directory on failure, got %d", len(entries))
		}
	})

	t.Run("issue-file stages pre-fetched snapshot cleanly", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		snapDir := t.TempDir()
		snapPath := filepath.Join(snapDir, "issue.json")
		raw, _ := json.Marshal(ghissue.Issue{
			Ref:    "acme/shop#9",
			URL:    "https://github.com/acme/shop/issues/9",
			Title:  "Pre-fetched issue",
			Body:   "I want a blog for my bakery",
			State:  "open",
			Author: "eve",
		})
		if err := os.WriteFile(snapPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
		var out, errb bytes.Buffer
		deps := cli.Deps{
			ReadIssue: func(string) (ghissue.Issue, error) {
				return ghissue.Issue{}, errors.New("ReadIssue must not be called when --issue-file is provided")
			},
			AskSession: func(s omprpc.Spec) omprpc.Outcome {
				return f.session(s)
			},
		}
		code := cli.Main([]string{"ask", "--home", home, "--id", "r-cli-file", "--product-dir", initSourceTestRepo(t), "--issue", "acme/shop#9", "--issue-file", snapPath}, &out, &errb, deps)
		if code != 0 {
			t.Fatalf("exit %d, stderr=%s", code, errb.String())
		}
		if !strings.Contains(f.specs[0].Prompt, "Pre-fetched issue") {
			t.Fatalf("prompt missing pre-fetched issue title")
		}
	})

	t.Run("invalid issue ref and existing request fail cleanly without calling ReadIssue", func(t *testing.T) {
		t.Parallel()
		for _, bad := range []string{"acme/shop", "acme#1", "acme/shop#0", "acme/shop#x", "https://github.com/acme/shop/pull/1"} {
			home := t.TempDir()
			called := false
			var out, errb bytes.Buffer
			deps := cli.Deps{
				ReadIssue: func(string) (ghissue.Issue, error) {
					called = true
					return ghissue.Issue{}, errors.New("unexpected ReadIssue call")
				},
			}
			if code := cli.Main([]string{"ask", "--home", home, "--product-dir", initSourceTestRepo(t), "--issue", bad, "a blog"}, &out, &errb, deps); code != 2 ||
				!strings.Contains(errb.String(), "--issue must be owner/repo#N or https://github.com/owner/repo/issues/N") {
				t.Fatalf("%s: exit %d, stderr=%s", bad, code, errb.String())
			}
			if called {
				t.Fatalf("%s: ReadIssue called on invalid ref", bad)
			}
			if entries, _ := os.ReadDir(filepath.Join(home, "requests")); len(entries) != 0 {
				t.Fatalf("%s: expected no requests dir", bad)
			}
		}

		home := t.TempDir()
		h, err := record.Open(home)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(h.RequestDir("r-existing"), 0o700); err != nil {
			t.Fatal(err)
		}
		called := false
		var out, errb bytes.Buffer
		deps := cli.Deps{
			ReadIssue: func(string) (ghissue.Issue, error) {
				called = true
				return ghissue.Issue{}, errors.New("unexpected ReadIssue call")
			},
		}
		if code := cli.Main([]string{"ask", "--home", home, "--id", "r-existing", "--product-dir", initSourceTestRepo(t), "--issue", "acme/shop#1", "a blog"}, &out, &errb, deps); code != 2 ||
			!strings.Contains(errb.String(), "exists") {
			t.Fatalf("existing request: exit %d, stderr=%s", code, errb.String())
		}
		if called {
			t.Fatal("ReadIssue called when request directory already existed")
		}
	})
}

func TestAskCLISourceRecordsMetadataOfflineWithoutGitHub(t *testing.T) {
	t.Parallel()
	t.Run("records source ref offline without calling ReadIssue", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
		readCalled := false
		var out, errb bytes.Buffer
		deps := cli.Deps{
			ReadIssue: func(string) (ghissue.Issue, error) {
				readCalled = true
				return ghissue.Issue{}, errors.New("ReadIssue must not be called for --source")
			},
			AskSession: func(s omprpc.Spec) omprpc.Outcome {
				return f.session(s)
			},
		}
		code := cli.Main([]string{"ask", "--home", home, "--id", "r-src-1", "--product-dir", initSourceTestRepo(t), "--source", "t12-bench/bench#1", "I want a blog for my bakery"}, &out, &errb, deps)
		if code != 0 {
			t.Fatalf("exit %d, stdout=%s stderr=%s", code, out.String(), errb.String())
		}
		if readCalled {
			t.Fatal("ReadIssue was called when using --source")
		}
		h, err := record.Open(home)
		if err != nil {
			t.Fatal(err)
		}
		evs, err := h.Events("r-src-1")
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(evs[0].Detail["source"]) != "map[ref:t12-bench/bench#1]" {
			t.Fatalf("unexpected source detail: %#v", evs[0].Detail["source"])
		}
		for _, ev := range evs {
			if ev.Type == record.EvEvidence && ev.Detail["name"] == "github-issue.json" {
				t.Fatal("unexpected github-issue.json evidence for metadata-only --source")
			}
		}
		if probs := h.Verify("r-src-1"); len(probs) != 0 {
			t.Fatalf("verify failed: %v", probs)
		}
	})

	t.Run("rejects --source without text, with --issue, or with --request", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name     string
			args     []string
			wantErr  string
		}{
			{"missing text", []string{"--source", "t12-bench/bench#1"}, "say what you want"},
			{"combined with --issue", []string{"--source", "t12-bench/bench#1", "--issue", "acme/shop#1", "a blog"}, "cannot be used together"},
			{"combined with --request", []string{"--request", "r-1", "--source", "t12-bench/bench#1", "--answer", "yes"}, "does not go with --conversation"},
			{"combined with --conversation", []string{"--conversation", "r-1", "--source", "t12-bench/bench#1", "--answer", "yes"}, "does not go with --conversation"},
		} {
			home := t.TempDir()
			var out, errb bytes.Buffer
			cmdArgs := append([]string{"ask", "--home", home}, tc.args...)
			if code := cli.Main(cmdArgs, &out, &errb, cli.Deps{}); code != 2 || !strings.Contains(errb.String(), tc.wantErr) {
				t.Errorf("%s: exit %d, want 2 containing %q (stderr=%q)", tc.name, code, tc.wantErr, errb.String())
			}
		}
	})
}
