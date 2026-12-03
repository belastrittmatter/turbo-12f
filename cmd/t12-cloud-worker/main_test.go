package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

func TestRollingTailAndResolveFromBound(t *testing.T) {
	var tail rollingTail
	_, _ = tail.Write([]byte("line 1\n\nline 2\r\n"))
	got := tail.snapshot()
	if len(got) != 2 || got[0] != "line 1" || got[1] != "line 2" {
		t.Fatalf("tail = %+v", got)
	}

	home := recordtest.New(t)
	reqID := "r-20261128-090000-1234"
	if _, err := home.Create(reqID, map[string]any{"title": "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Type:   record.EvProjectBound,
		Detail: map[string]any{"repo": "/tmp/t12/bakery-blog", "github": "acme/bakery-blog"},
	}); err != nil {
		t.Fatal(err)
	}
	dir, prod, gh := resolveFromBound(home, reqID, "", "")
	if prod != "bakery-blog" || gh != "acme/bakery-blog" || dir == "" {
		t.Fatalf("resolveFromBound = %q, %q, %q", dir, prod, gh)
	}
}

func TestFilterWorkerEnvStripsSSHAndEmptyKeys(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
		"SSH_CLIENT=1.2.3.4",
		"SSH_TTY=/dev/pts/0",
		"GEMINI_API_KEY=",
		"ANTHROPIC_API_KEY=  ",
		"T12_HARNESS=claude",
	}
	rm := &project.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"}
	env := filterWorkerEnv(base, "/tmp/h", "", "", rm, "full")
	for _, kv := range env {
		if strings.HasPrefix(kv, "SSH_") || strings.HasPrefix(kv, "GEMINI_API_KEY=") || strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			t.Fatalf("unexpected env var %q in %v", kv, env)
		}
	}
	if !slices.Contains(env, "T12_HARNESS=agy") || !slices.Contains(env, "T12_MODEL=gemini-4-neon") {
		t.Fatalf("missing overridden role model in %v", env)
	}
	if slices.Contains(env, "T12_HARNESS=claude") {
		t.Fatalf("duplicate T12_HARNESS in %v", env)
	}
}

func TestSyncNeedDecisionIssuesOpensAndDeduplicates(t *testing.T) {
	t.Setenv("T12_DECISION_ASSIGNEES", "@ba-lead, pm-owner")
	var createCalls int
	var gotLabels, gotAssignees []string
	var gotBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/app/issues" {
			http.NotFound(w, r)
			return
		}
		createCalls++
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Title     string   `json:"title"`
			Body      string   `json:"body"`
			Labels    []string `json:"labels"`
			Assignees []string `json:"assignees"`
		}
		_ = json.Unmarshal(raw, &payload)
		gotBody = payload.Body
		gotLabels = payload.Labels
		gotAssignees = payload.Assignees
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":99,"title":"[Need Decision] Checkout","state":"open","html_url":"https://github.com/acme/app/issues/99","labels":[{"name":"need-decision"}]}`))
	}))
	defer srv.Close()

	home := recordtest.New(t)
	const reqID = "r-20261128-201000-aa11"
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Checkout"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Lane: "t1",
		Role: "engineer",
		Step: "engineer",
		Type: record.EvQuestion,
		Detail: map[string]any{
			"question":    "Which receipt format?",
			"options":     []string{"Email", "PDF", "None"},
			"recommended": "Option A",
		},
	}); err != nil {
		t.Fatal(err)
	}

	client := &ghapi.Client{Token: "tok", BaseURL: srv.URL}
	var log bytes.Buffer
	opened, err := syncNeedDecisionIssues(context.Background(), client, home, reqID, "acme/app", "", &log)
	if err != nil || opened != 1 {
		t.Fatalf("syncNeedDecisionIssues = %d, %v", opened, err)
	}
	if createCalls != 1 || !slices.Equal(gotLabels, []string{decisions.LabelNeedDecision}) || !slices.Equal(gotAssignees, []string{"ba-lead", "pm-owner"}) {
		t.Fatalf("calls=%d labels=%v assignees=%v", createCalls, gotLabels, gotAssignees)
	}
	if !strings.Contains(gotBody, "- **Option B:** PDF") || !strings.Contains(gotBody, "<!-- t12-decision: request=r-20261128-201000-aa11 lane=t1 step=engineer seq=3 -->") {
		t.Fatalf("unexpected issue body:\n%s", gotBody)
	}

	opened2, err := syncNeedDecisionIssues(context.Background(), client, home, reqID, "acme/app", "", &log)
	if err != nil || opened2 != 0 || createCalls != 1 {
		t.Fatalf("expected idempotent second sync, got opened=%d err=%v calls=%d", opened2, err, createCalls)
	}
}

func TestSyncKanbanAndLanePRsCreatesMilestonesIssuesAndPRs(t *testing.T) {
	tmp := t.TempDir()
	originDir := filepath.Join(tmp, "origin.git")
	prodDir := filepath.Join(tmp, "prod")
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "init", "--bare", "-q", originDir).CombinedOutput(); err != nil {
		t.Fatalf("git init bare: %v\n%s", err, out)
	}
	if err := os.MkdirAll(prodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(prodDir, "init", "-q", "-b", "main")
	run(prodDir, "config", "user.name", "Test")
	run(prodDir, "config", "user.email", "t@example.com")
	if err := os.WriteFile(filepath.Join(prodDir, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(prodDir, "add", "README.md")
	run(prodDir, "commit", "-q", "-m", "init")
	c0 := run(prodDir, "rev-parse", "HEAD")
	run(prodDir, "branch", "staging")
	run(prodDir, "remote", "add", "origin", originDir)
	run(prodDir, "push", "-q", "origin", "staging")

	const reqID = "r-20261128-202000-cc11"
	run(prodDir, "checkout", "-q", "-b", "t12/"+reqID+"/t1", "staging")
	if err := os.WriteFile(filepath.Join(prodDir, "base.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(prodDir, "add", "base.txt")
	run(prodDir, "commit", "-q", "-m", "t1 base")
	c1 := run(prodDir, "rev-parse", "HEAD")
	run(prodDir, "branch", "-f", "staging", c1)

	run(prodDir, "checkout", "-q", "-b", "t12/"+reqID+"/t2", "staging")
	if err := os.WriteFile(filepath.Join(prodDir, "cart.txt"), []byte("cart\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(prodDir, "add", "cart.txt")
	run(prodDir, "commit", "-q", "-m", "t2 cart")
	run(prodDir, "checkout", "-q", "staging")

	home := recordtest.New(t)
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "type": "feature", "title": "feature: base", "sprint": 1}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1", Type: record.EvMerged, Detail: map[string]any{"previous": c0, "commit": c1}},
		{Lane: "t1", Type: record.EvLaneDone},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "type": "feature", "title": "feature: cart", "depends_on": []string{"t1"}, "sprint": 2}},
		{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.QC},
	} {
		if _, err := home.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}

	var milestones []string
	laneComments := map[string][]string{}
	issueCreates := map[string][]string{}
	issueUpdates := 0
	prCreates := map[string]string{}
	nextMS, nextIss, nextPR := 1, 10, 20

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/milestones":
			var list []ghapi.Milestone
			for i, title := range milestones {
				list = append(list, ghapi.Milestone{Number: i + 1, Title: title, State: "open"})
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/milestones":
			var body struct {
				Title string `json:"title"`
			}
			_ = json.Unmarshal(raw, &body)
			milestones = append(milestones, body.Title)
			num := nextMS
			nextMS++
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(ghapi.Milestone{Number: num, Title: body.Title, State: "open"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			var body struct {
				Title  string   `json:"title"`
				Labels []string `json:"labels"`
			}
			_ = json.Unmarshal(raw, &body)
			issueCreates[body.Title] = body.Labels
			num := nextIss
			nextIss++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":` + strconv.Itoa(num) + `,"title":` + strconv.Quote(body.Title) + `,"state":"open","html_url":"https://github.com/acme/app/issues/` + strconv.Itoa(num) + `"}`))
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/acme/app/issues/"):
			issueUpdates++
			_, _ = w.Write([]byte(`{"state":"closed"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls":
			var body struct {
				Head string `json:"head"`
				Body string `json:"body"`
			}
			_ = json.Unmarshal(raw, &body)
			prCreates[body.Head] = body.Body
			num := nextPR
			nextPR++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":` + strconv.Itoa(num) + `,"state":"open","html_url":"https://github.com/acme/app/pull/` + strconv.Itoa(num) + `","head":{"ref":` + strconv.Quote(body.Head) + `},"base":{"ref":"staging"}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/comments"):
			var body struct {
				Body string `json:"body"`
			}
			_ = json.Unmarshal(raw, &body)
			laneComments[r.URL.Path] = append(laneComments[r.URL.Path], body.Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/acme/app/pulls/"):
			_, _ = w.Write([]byte(`{"state":"open"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &ghapi.Client{Token: "tok", BaseURL: srv.URL}
	var log bytes.Buffer
	if err := syncKanbanAndLanePRs(context.Background(), client, home, reqID, "acme/app", prodDir, "staging", os.Environ(), &log); err != nil {
		t.Fatalf("syncKanbanAndLanePRs: %v\nlog:\n%s", err, log.String())
	}

	if !slices.Equal(milestones, []string{"Sprint 1", "Sprint 2"}) {
		t.Fatalf("milestones = %v", milestones)
	}
	if !slices.Contains(issueCreates["[t1] feature: base"], kanban.StatusDone) || !slices.Contains(issueCreates["[t2] feature: cart"], kanban.StatusInQC) {
		t.Fatalf("issueCreates = %+v", issueCreates)
	}
	if issueUpdates != 1 {
		t.Fatalf("expected close update on t1 issue, issueUpdates=%d", issueUpdates)
	}
	if !strings.Contains(prCreates["t12/"+reqID+"/t1"], "Closes #10") || !strings.Contains(prCreates["t12/"+reqID+"/t2"], "Closes #11") {
		t.Fatalf("prCreates = %+v", prCreates)
	}
	if got := strings.Join(laneComments["/repos/acme/app/issues/10/comments"], "\n"); !strings.Contains(got, "`"+c1[:12]+"`") || !strings.Contains(got, "pull request #20") {
		t.Fatalf("the merged lane's issue must say where its work went, comments = %q", got)
	}
	refs := run(originDir, "for-each-ref", "--format=%(refname)", "refs/heads/")
	for _, wantRef := range []string{"refs/heads/staging", "refs/heads/t12/" + reqID + "/t1", "refs/heads/t12/" + reqID + "/t2"} {
		if !strings.Contains(refs, wantRef) {
			t.Fatalf("origin missing ref %s:\n%s", wantRef, refs)
		}
	}

	prevCreates := len(issueCreates)
	prevPRs := len(prCreates)
	if err := syncKanbanAndLanePRs(context.Background(), client, home, reqID, "acme/app", prodDir, "staging", os.Environ(), &log); err != nil {
		t.Fatalf("second syncKanbanAndLanePRs: %v", err)
	}
	if len(issueCreates) != prevCreates || len(prCreates) != prevPRs {
		t.Fatalf("expected idempotent second sync, issues=%d->%d prs=%d->%d", prevCreates, len(issueCreates), prevPRs, len(prCreates))
	}
}

func TestProgressReportAction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			_, _ = w.Write([]byte(`[
				{"number":2,"title":"[t1] Base","state":"closed","milestone":{"number":1,"title":"Sprint 1"},"labels":[{"name":"status:done"}]},
				{"number":3,"title":"[t2] UI","state":"open","milestone":{"number":2,"title":"Sprint 2"},"labels":[{"name":"status:in-progress"}]}
			]`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls":
			_, _ = w.Write([]byte(`[{"number":9,"title":"[t1] Base","state":"closed","merged_at":"2026-11-28T12:00:00Z","head":{"ref":"t12/r-1/t1"},"base":{"ref":"staging"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	home := recordtest.New(t)
	homeDir := home.Dir
	var tail rollingTail
	cfg := workerConfig{
		HomeDir:    homeDir,
		RequestID:  "r-prog-1",
		Repository: "acme/app",
	}
	if err := runProgressReport(context.Background(), &ghapi.Client{Token: "tok", BaseURL: srv.URL}, cfg, home, &tail); err != nil {
		t.Fatalf("runProgressReport: %v", err)
	}
	raw, err := home.ReadFile("reports", "r-prog-1.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "| Sprint 1 | 1 / 1 |") || !strings.Contains(string(raw), "PR #9 [merged]") {
		t.Fatalf("unexpected progress report:\n%s", string(raw))
	}
}

func TestWorkerEnvAndImagesComeFromTheDatabase(t *testing.T) {
	home := recordtest.New(t)
	cfg := workerConfig{HomeDir: home.Dir, State: cloudstate.Open(home), JobKey: "r-9", Token: "tok"}
	ctx := context.Background()
	if err := approvals.WriteMode(home, approvals.Turbo, "op"); err != nil {
		t.Fatal(err)
	}
	if err := uistate.Open(home.DB).SetAgent(ctx, project.RoleModel{Harness: "agy", Model: "gemini-4-neon"}); err != nil {
		t.Fatal(err)
	}
	env := cfg.workerEnv()
	for _, want := range []string{"T12_AUTONOMY=turbo", "T12_HARNESS=agy", "T12_MODEL=gemini-4-neon", "T12_HOME=" + home.Dir} {
		if !slices.Contains(env, want) {
			t.Errorf("worker env lacks %s", want)
		}
	}

	src := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(src, []byte("pngdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	imgs, err := cfg.State.StageImages("r-9", []string{src}, os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := cfg.stageImages(cloudstate.AskTask{Images: imgs})
	if err != nil || len(paths) != 1 {
		t.Fatalf("stageImages = %v, %v", paths, err)
	}
	if got, err := os.ReadFile(paths[0]); err != nil || string(got) != "pngdata" {
		t.Fatalf("staged image = %q, %v", got, err)
	}
	if !strings.HasPrefix(paths[0], home.Dir) {
		t.Fatalf("images belong in the scratch directory, got %s", paths[0])
	}

	if _, err := cfg.loadAskTask(); err == nil {
		t.Fatal("a missing task must be an error")
	}
	if err := cfg.State.SaveTask("r-9", cloudstate.AskTask{Kind: "start", RequestID: "r-9"}); err != nil {
		t.Fatal(err)
	}
	if task, err := cfg.loadAskTask(); err != nil || task.RequestID != "r-9" {
		t.Fatalf("loadAskTask = %+v, %v", task, err)
	}
}

func TestWorkerFailureMessage(t *testing.T) {
	t.Parallel()
	bare := errors.New("exit status 1")

	cases := []struct {
		name  string
		lines []string
		err   error
		want  string
	}{
		{
			name: "extracts last meaningful output line when error is bare exit status",
			lines: []string{
				"Worker started: confirm (run 42)",
				"Credentials ready for alice@example.com",
				"running unit tests",
				"FAIL: TestCheckout expected 200, got 500",
			},
			err:  bare,
			want: "FAIL: TestCheckout expected 200, got 500",
		},
		{
			name: "prefers panic line over stack frames",
			lines: []string{
				"Worker started: ask (run 43)",
				"panic: runtime error: index out of range",
				"goroutine 1 [running]:",
				"main.main()",
			},
			err:  bare,
			want: "panic: runtime error: index out of range",
		},
		{
			name: "falls back to exit status when only worker boilerplate exists",
			lines: []string{
				"Worker started: confirm (run 44)",
				"Credentials ready for alice@example.com",
			},
			err:  bare,
			want: "exit status 1",
		},
		{
			name:  "falls back to exit status when output is empty",
			lines: nil,
			err:   bare,
			want:  "exit status 1",
		},
		{
			name:  "preserves rich error message directly",
			lines: []string{"some line"},
			err:   errors.New("database: connection refused"),
			want:  "database: connection refused",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := workerFailureMessage(tc.lines, tc.err); got != tc.want {
				t.Fatalf("workerFailureMessage() = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("preserves ExitOutcome bare exit status", func(t *testing.T) {
		t.Parallel()
		outcomeErr := exec.Command("sh", "-c", "exit "+strconv.Itoa(orchestrator.ExitOutcome)).Run()
		if got := workerFailureMessage([]string{"lane t1 waiting for review"}, outcomeErr); got != outcomeErr.Error() {
			t.Fatalf("workerFailureMessage(ExitOutcome) = %q, want %q", got, outcomeErr.Error())
		}
	})

	t.Run("truncates multi-byte UTF-8 safely", func(t *testing.T) {
		t.Parallel()
		got := workerFailureMessage([]string{"error: " + strings.Repeat("é", 450)}, bare)
		if !utf8.ValidString(got) || len([]rune(got)) != 400 {
			t.Fatalf("got invalid or wrong-length UTF-8: valid=%v runes=%d", utf8.ValidString(got), len([]rune(got)))
		}
	})
}
