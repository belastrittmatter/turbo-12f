package release_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func setupPushableRepo(t *testing.T) (work string, h record.Home) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "bare.git")
	work = filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", bare)
	git(t, root, "init", "-q", "-b", "main", work)
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "main")
	git(t, work, "branch", "staging", "main")
	git(t, work, "remote", "add", "origin", "https://github.com/acme/shop.git")
	git(t, work, "remote", "set-url", "--push", "origin", bare)
	h = recordtest.New(t)
	return work, h
}

func TestOpenBlocksAndSkipsEditWhenGHPRListFails(t *testing.T) {
	work, h := setupPushableRepo(t)
	const reqID = "r-20261126-120000-prlist"
	if _, err := h.Create(reqID, map[string]any{"title": "Release"}); err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	ghLog := filepath.Join(t.TempDir(), "gh.log")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + ghLog + "'\n" +
		"if [ \"$1\" = \"repo\" ] && [ \"$2\" = \"view\" ]; then exit 0; fi\n" +
		"if [ \"$1\" = \"pr\" ] && [ \"$2\" = \"list\" ]; then echo 'HTTP 401: Bad credentials' >&2; exit 1; fi\n" +
		"exit 0\n"
	if err := exefile.Write(filepath.Join(binDir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, err := release.Open(release.Input{
		Home: h, Request: reqID, Lane: "release", Repo: work,
		Slug: "acme/shop", Main: "main", Staging: "staging", Body: "Release body",
	})
	if err == nil {
		t.Fatal("expected error when gh pr list fails, got nil")
	}
	if !strings.Contains(err.Error(), "gh pr list") || !strings.Contains(err.Error(), "Bad credentials") {
		t.Fatalf("unexpected error: %v", err)
	}
	logBytes, rerr := os.ReadFile(ghLog)
	if rerr != nil {
		t.Fatal(rerr)
	}
	logged := string(logBytes)
	if strings.Contains(logged, "pr edit") || strings.Contains(logged, "pr create") {
		t.Fatalf("gh pr list failure must not run pr edit/create; log:\n%s", logged)
	}
	reps, rerr := h.Reports(reqID)
	if rerr != nil || len(reps) != 1 || reps[0].Verdict != record.Blocked {
		t.Fatalf("expected 1 blocked report, got %+v (err=%v)", reps, rerr)
	}
}

func TestOpenPropagatesBriefAndWriteBlockedErrors(t *testing.T) {
	t.Run("corrupt event log fails rollup brief", func(t *testing.T) {
		h := recordtest.New(t)
		const reqID = "r-20261126-120100-brief"
		if _, err := h.Create(reqID, map[string]any{"title": "Corrupt"}); err != nil {
			t.Fatal(err)
		}
		dbtest.Tamper(t, h.DB, db.S(`UPDATE events SET line = $2::bytea WHERE stream = $1 AND seq = 1`, record.RequestStream(reqID), []byte("{corrupt")))
		if _, err := release.Open(release.Input{
			Home: h, Request: reqID, Lane: "release", Body: "Release body",
		}); err == nil {
			t.Fatal("expected error from corrupt events.jsonl in BriefOf, got nil")
		}
	})

	t.Run("writeBlocked joins report write error with cause", func(t *testing.T) {
		work, h := setupPushableRepo(t)
		const reqID = "r-20261126-120200-wblk"
		if _, err := h.Create(reqID, map[string]any{"title": "Blocked report fail"}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.DB.Exec(context.Background(), `ALTER TABLE role_reports ADD CONSTRAINT reports_blocked CHECK (false) NOT VALID`); err != nil {
			t.Fatal(err)
		}
		binDir := t.TempDir()
		script := "#!/bin/sh\n" +
			"if [ \"$1\" = \"repo\" ] && [ \"$2\" = \"view\" ]; then exit 0; fi\n" +
			"if [ \"$1\" = \"pr\" ] && [ \"$2\" = \"list\" ]; then echo 'boom-pr-list' >&2; exit 1; fi\n" +
			"exit 0\n"
		if err := exefile.Write(filepath.Join(binDir, "gh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		_, err := release.Open(release.Input{
			Home: h, Request: reqID, Lane: "release", Repo: work,
			Slug: "acme/shop", Main: "main", Staging: "staging", Body: "Release body",
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "gh pr list") || !strings.Contains(err.Error(), "write blocked release report") {
			t.Fatalf("expected both cause and writeBlocked error, got: %v", err)
		}
	})
}
