package release_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func writeFakeGH(t *testing.T, logPath, prURL string, viewFail bool) {
	t.Helper()
	binDir := t.TempDir()
	viewExit := "0"
	if viewFail {
		viewExit = "1"
	}
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + "'" + logPath + "'\n" +
		"if [ \"$1\" = \"repo\" ] && [ \"$2\" = \"view\" ]; then exit " + viewExit + "; fi\n" +
		"if [ \"$1\" = \"repo\" ] && [ \"$2\" = \"create\" ]; then exit 0; fi\n" +
		"if [ \"$1\" = \"pr\" ] && [ \"$2\" = \"list\" ]; then exit 0; fi\n" +
		"if [ \"$1\" = \"pr\" ] && [ \"$2\" = \"create\" ]; then echo '" + prURL + "'; exit 0; fi\n" +
		"exit 0\n"
	if err := exefile.Write(filepath.Join(binDir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestOpenPushesOnlyStagingForAdoptedRepos(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "bare.git")
	work := filepath.Join(root, "work")
	teammate := filepath.Join(root, "teammate")

	git(t, root, "init", "-q", "--bare", bare)
	git(t, root, "clone", "-q", bare, work)
	git(t, work, "checkout", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "initial")
	git(t, work, "push", "-q", "origin", "main")

	git(t, work, "checkout", "-q", "-b", "staging")
	if err := os.WriteFile(filepath.Join(work, "feature.txt"), []byte("new feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "staging change")
	stagingHead := git(t, work, "rev-parse", "refs/heads/staging")
	git(t, work, "checkout", "-q", "main")

	git(t, root, "clone", "-q", bare, teammate)
	git(t, teammate, "checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(teammate, "teammate.txt"), []byte("concurrent main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, teammate, "add", "-A")
	git(t, teammate, "commit", "-q", "-m", "teammate main commit")
	git(t, teammate, "push", "-q", "origin", "main")
	teammateMain := git(t, bare, "rev-parse", "refs/heads/main")

	git(t, work, "remote", "set-url", "origin", "https://github.com/acme/shop.git")
	git(t, work, "remote", "set-url", "--push", "origin", bare)

	h, err := record.Open(filepath.Join(root, "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-20261126-110000-push"
	if _, err := h.Create(reqID, map[string]any{"title": "Adopted release"}); err != nil {
		t.Fatal(err)
	}

	ghLog := filepath.Join(root, "gh.log")
	wantURL := "https://github.com/acme/shop/pull/7"
	writeFakeGH(t, ghLog, wantURL, false)

	res, err := release.Open(release.Input{
		Home:    h,
		Request: reqID,
		Lane:    "release",
		Repo:    work,
		Slug:    "acme/shop",
		Main:    "main",
		Staging: "staging",
		Body:    "Release body",
		Adopted: true,
	})
	if err != nil {
		t.Fatalf("release.Open on adopted repo failed when origin/main moved: %v", err)
	}
	if res.URL != wantURL {
		t.Fatalf("URL = %q, want %q", res.URL, wantURL)
	}
	if got := git(t, bare, "rev-parse", "refs/heads/main"); got != teammateMain {
		t.Fatalf("origin main moved from %s to %s", teammateMain, got)
	}
	if got := git(t, bare, "rev-parse", "refs/heads/staging"); got != stagingHead {
		t.Fatalf("origin staging = %s, want %s", got, stagingHead)
	}

	rawLog, _ := os.ReadFile(ghLog)
	if strings.Contains(string(rawLog), "repo create") {
		t.Fatalf("adopted release unexpectedly ran gh repo create:\n%s", string(rawLog))
	}
}

func TestOpenPushesMainAndStagingForGreenfieldAndBlocksMissingAdoptedRemote(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "bare.git")
	work := filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", bare)
	git(t, root, "init", "-q", "-b", "main", work)
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("greenfield\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "main")
	git(t, work, "branch", "staging", "main")
	git(t, work, "remote", "add", "origin", "https://github.com/acme/newapp.git")
	git(t, work, "remote", "set-url", "--push", "origin", bare)

	h, err := record.Open(filepath.Join(root, "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqMissing = "r-20261126-110100-miss"
	if _, err := h.Create(reqMissing, map[string]any{"title": "Missing adopted"}); err != nil {
		t.Fatal(err)
	}
	ghLog := filepath.Join(root, "gh.log")
	writeFakeGH(t, ghLog, "https://github.com/acme/newapp/pull/1", true)

	if _, err := release.Open(release.Input{
		Home:    h,
		Request: reqMissing,
		Lane:    "release",
		Repo:    work,
		Slug:    "acme/newapp",
		Main:    "main",
		Staging: "staging",
		Body:    "Body",
		Adopted: true,
	}); err == nil || !strings.Contains(err.Error(), "gh repo view") {
		t.Fatalf("expected missing adopted repo error without create, got: %v", err)
	}
	rawLog, _ := os.ReadFile(ghLog)
	if strings.Contains(string(rawLog), "repo create") {
		t.Fatalf("adopted release called repo create on missing remote:\n%s", string(rawLog))
	}

	const reqGreen = "r-20261126-110200-new"
	if _, err := h.Create(reqGreen, map[string]any{"title": "Greenfield"}); err != nil {
		t.Fatal(err)
	}
	res, err := release.Open(release.Input{
		Home:    h,
		Request: reqGreen,
		Lane:    "release",
		Repo:    work,
		Slug:    "acme/newapp",
		Main:    "main",
		Staging: "staging",
		Body:    "Body",
		Adopted: false,
	})
	if err != nil {
		t.Fatalf("greenfield release.Open failed: %v", err)
	}
	if res.URL != "https://github.com/acme/newapp/pull/1" {
		t.Fatalf("unexpected URL: %q", res.URL)
	}
	mainHead, _ := gitio.Exec.RevParse(work, "refs/heads/main")
	if got := git(t, bare, "rev-parse", "refs/heads/main"); got != mainHead {
		t.Fatalf("greenfield release did not push main: got %s want %s", got, mainHead)
	}
	if got := git(t, bare, "rev-parse", "refs/heads/staging"); got != mainHead {
		t.Fatalf("greenfield release did not push staging: got %s want %s", got, mainHead)
	}
}
