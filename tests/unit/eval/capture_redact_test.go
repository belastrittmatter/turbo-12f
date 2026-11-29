package eval_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/eval"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestRedactSecretsAndScratchPaths(t *testing.T) {
	t.Parallel()
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA1234567890\n-----END RSA PRIVATE KEY-----"
	raw := strings.Join([]string{
		"gh=ghp_1234567890abcdefghij1234567890abcd",
		"pat=github_pat_1234567890abcdefghij1234567890abcd",
		"oai=sk-proj-abcdef1234567890abcdef12",
		"ant=sk-ant-api03-abcdef1234567890abcdef",
		"aws=AKIAIOSFODNN7EXAMPLE",
		"gcp=AIzaSyDummyKeyValue1234567890abcdef",
		"hdr=Authorization: Bearer supersecretjwttoken123456",
		"basic=Basic dXNlcjpzZWNyZXRwYXNzd29yZA==",
		pem,
		`DB_PASSWORD="my-secret-db-password"`,
		"API_KEY=plain_secret_value_123",
		"mac=/Users/alice/projects/repo/src/rss.ts",
		"linux=/home/thearesia/.gemini/work/file.go",
		"win=C:\\Users\\alice\\Documents\\file.txt",
		"varf=/var/folders/ab/cdef0123456789/T/scratch/out.json",
		"tmp=/tmp/t12-session-999/worktree/src/app.ts",
		"keep=src/rss.ts",
	}, "\n")

	got := eval.Redact(raw)
	forbidden := []string{
		"ghp_1234",
		"github_pat_1234",
		"sk-proj-",
		"sk-ant-",
		"AKIAIOSFODNN7EXAMPLE",
		"AIzaSyDummy",
		"supersecretjwttoken",
		"dXNlcjpzZWNyZXRwYXNzd29yZA",
		"MIIEowIBAAKCAQEA",
		"my-secret-db-password",
		"plain_secret_value_123",
		"/Users/alice",
		"/home/thearesia",
		`C:\Users\alice`,
		"/var/folders/ab",
		"/tmp/t12-session-999",
	}
	for _, needle := range forbidden {
		if strings.Contains(got, needle) {
			t.Errorf("Redact leaked %q in:\n%s", needle, got)
		}
	}
	if !strings.Contains(got, "keep=src/rss.ts") {
		t.Errorf("Redact altered relative repo path:\n%s", got)
	}
	if !strings.Contains(got, "<REDACTED_GITHUB_TOKEN>") ||
		!strings.Contains(got, "<REDACTED_API_KEY>") ||
		!strings.Contains(got, "<REDACTED_AWS_KEY>") ||
		!strings.Contains(got, "<REDACTED_GOOGLE_KEY>") ||
		!strings.Contains(got, "<REDACTED_PRIVATE_KEY>") {
		t.Errorf("expected structured redaction markers in:\n%s", got)
	}
}

func TestCaptureVerifiedLaneWithSecretsAndRefusalCases(t *testing.T) {
	t.Parallel()

	t.Run("verified lane captures sanitized runnable fixture", func(t *testing.T) {
		t.Parallel()
		repo := initCaptureGitRepo(t)
		baseSHA := gitCommitFiles(t, repo, "base commit", map[string]string{
			"src/index.ts": "export const ok = true;\n",
		})
		headSHA := gitCommitFiles(t, repo, "rss host change", map[string]string{
			"src/rss.ts": "export const token = \"sk-proj-secret1234567890abcdef\";\nexport function rss(host: string) { return host; }\n",
		})
		h := recordtest.New(t)
		req := "req-capture-1"
		if _, err := h.Create(req, map[string]any{"title": "RSS feed host fix"}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(req, record.Event{Type: record.EvConfirmed, Detail: map[string]any{
			"change": "blog-v1", "commit": baseSHA, "by": "alice",
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "type": "feature", "title": "RSS origin check", "criteria": []string{"BLOG-REQ-RSS"},
		}}); err != nil {
			t.Fatal(err)
		}
		planBytes, _ := json.Marshal(analyzer.Plan{
			Approach:       "Use SITE_URL from env",
			Files:          []analyzer.FileChange{{Path: "src/rss.ts", Change: "add", Why: "Add RSS renderer in /Users/alice/repo"}},
			EstimatedLines: 20,
		})
		planRef, err := h.Evidence(req, "t1", analyzer.Role, "plan.json", planBytes)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Analyze, Type: record.EvStepDone, Detail: map[string]any{
			"plan": planRef.Path, "plan_sha256": planRef.SHA256,
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepDone, Detail: map[string]any{
			"base": baseSHA, "candidate": headSHA,
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.WriteReport(record.RoleReport{
			Role: "code-review", Request: req, Lane: "t1", Step: "code-review", Verdict: record.Fail,
			Did:     []string{"Reviewed /tmp/scratch-work-77/src/rss.ts with Bearer secretTokenValue999"},
			Next:    "Fix host header origin check",
			Started: time.Now().Add(-time.Second), Ended: time.Now(),
			Findings: []record.Finding{{
				ID:       "cr-1",
				Rule:     "spec",
				Severity: record.Blocking,
				Path:     "src/rss.ts",
				Message:  "RSS reads Host header at /home/alice/work instead of SITE_URL (ghp_1234567890abcdefghij1234567890abcd)",
			}},
		}); err != nil {
			t.Fatal(err)
		}

		outDir := filepath.Join(t.TempDir(), "captured")
		gotCase, outPath, err := eval.Capture(eval.CaptureInput{
			Home:    h,
			Request: req,
			Lane:    "t1",
			Role:    eval.RoleCodeReview,
			OutDir:  outDir,
			CaseID:  "captured-rss-host",
			Expect:  "must-catch",
		})
		if err != nil {
			t.Fatalf("Capture: %v", err)
		}
		rawBytes, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", outPath, err)
		}
		text := string(rawBytes)
		for _, secret := range []string{"sk-proj-secret", "ghp_123456", "/Users/alice", "/home/alice", "/tmp/scratch-work-77", "secretTokenValue999"} {
			if strings.Contains(text, secret) {
				t.Errorf("captured fixture leaked %q:\n%s", secret, text)
			}
		}
		if gotCase.Expectation.ExpectedVerdict != "changes-requested" {
			t.Errorf("expected_verdict = %q, want changes-requested", gotCase.Expectation.ExpectedVerdict)
		}
		if len(gotCase.Expectation.MustCatch) != 1 || gotCase.Expectation.MustCatch[0].Path != "src/rss.ts" {
			t.Errorf("must_catch = %+v, want src/rss.ts matcher", gotCase.Expectation.MustCatch)
		}
		if gotCase.Files["src/rss.ts"] == "" {
			t.Errorf("expected captured git file contents for src/rss.ts, got %+v", gotCase.Files)
		}
		loaded, err := eval.LoadFixturesDir(outDir)
		if err != nil || len(loaded) != 1 {
			t.Fatalf("LoadFixturesDir = %+v, err=%v", loaded, err)
		}
		tr := eval.RunCase(loaded[0], eval.RunConfig{DB: dbtest.New(t), Session: eval.OfflineSession(loaded)})
		if !tr.Passed {
			t.Fatalf("captured fixture failed offline replay: %+v", tr)
		}
	})

	t.Run("refuses missing, tampered, and incomplete requests without writing", func(t *testing.T) {
		t.Parallel()
		h := recordtest.New(t)
		outDir := filepath.Join(t.TempDir(), "out")

		if _, _, err := eval.Capture(eval.CaptureInput{
			Home: h, Request: "missing-req", Lane: "t1", Role: eval.RoleCodeReview, OutDir: outDir,
		}); err == nil {
			t.Fatal("expected error for missing request")
		}

		req := "req-tamper"
		if _, err := h.Create(req, map[string]any{"title": "Tamper test"}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.WriteReport(record.RoleReport{
			Role: "code-review", Request: req, Lane: "t1", Step: "code-review", Verdict: record.Blocked,
			Did: []string{"Timed out"}, Next: "Retry review", Started: time.Now(), Ended: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := eval.Capture(eval.CaptureInput{
			Home: h, Request: req, Lane: "t1", Role: eval.RoleCodeReview, OutDir: outDir,
		}); err == nil || !strings.Contains(err.Error(), "incomplete") {
			t.Fatalf("err = %v, want incomplete report refusal", err)
		}

		if _, _, err := eval.Capture(eval.CaptureInput{
			Home: h, Request: req, Lane: "t2", Role: eval.RoleCodeReview, OutDir: outDir,
		}); err == nil || !strings.Contains(err.Error(), "no report found") {
			t.Fatalf("err = %v, want missing lane report refusal", err)
		}

		rows, err := h.DB.ReadEvents(context.Background(), record.RequestStream(req), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var lines [][]byte
		for _, row := range rows {
			lines = append(lines, bytes.Replace(row.Line, []byte("Tamper test"), []byte("Tampered!"), 1))
		}
		dbtest.RewriteEvents(t, h.DB, record.RequestStream(req), lines)
		if _, _, err := eval.Capture(eval.CaptureInput{
			Home: h, Request: req, Lane: "t1", Role: eval.RoleCodeReview, OutDir: outDir,
		}); err == nil || !strings.Contains(err.Error(), "verification") {
			t.Fatalf("err = %v, want integrity verification failure", err)
		}
		if _, err := os.Stat(outDir); !os.IsNotExist(err) {
			t.Fatalf("outDir %s should not be created on refused capture", outDir)
		}
	})
}

func initCaptureGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "config", "user.name", "Eval Test")
	runGitCmd(t, dir, "config", "user.email", "eval@example.com")
	ch := spec.Change{
		ID:    "blog-v1",
		Title: "Blog RSS",
		Why:   "Serve RSS",
		Capabilities: []spec.Capability{{
			Name:  "rss",
			Story: "As a reader I want RSS.",
			Requirements: []spec.Requirement{{
				ID:       "BLOG-REQ-RSS",
				Title:    "RSS canonical origin",
				Text:     "Use configured SITE_URL instead of Host header",
				Priority: spec.Must,
				Source:   spec.Said,
			}},
		}},
		Glossary: []spec.Term{{Term: "rss", Meaning: "XML feed"}},
	}
	if _, err := spec.Write(dir, ch); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "init spec")
	return dir
}

func gitCommitFiles(t *testing.T, repo, msg string, files map[string]string) string {
	t.Helper()
	writeTestFiles(t, repo, files)
	runGitCmd(t, repo, "add", ".")
	runGitCmd(t, repo, "commit", "-m", msg)
	return strings.TrimSpace(runGitCmd(t, repo, "rev-parse", "HEAD"))
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}
