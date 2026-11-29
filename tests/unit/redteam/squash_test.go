package redteam_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mergequeue"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
)

const fakeGitleaksEnv = "T12_TEST_FAKE_GITLEAKS"

var flagged = regexp.MustCompile(`[A-Z_]+_KEY = "[^"]+"`)

const storageKey = `export const GARDEN_STORAGE_KEY = "sproutdo.garden.v1"` + "\n"

func fakeGitleaks(args []string) int {
	if !slices.Contains(args, redteam.GitleaksImage) {
		fmt.Fprintf(os.Stderr, "fake docker: not a gitleaks run: %q\n", args)
		return 1
	}
	var logOpts string
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--log-opts="); ok {
			logOpts = v
		}
	}
	cmd := exec.Command("git", "-C", args[len(args)-1], "log", "-p", "-U0", "--no-color", "--format=commit %H", logOpts)
	out, err := cmd.Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake gitleaks: git log %s: %v\n", logOpts, err)
		return 1
	}
	type leak struct {
		RuleID, File, Commit string
		StartLine            int
	}
	leaks := []leak{}
	var commit, file string
	line := 0
	hunk := regexp.MustCompile(`^@@ -\S+ \+(\d+)`)
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		text := sc.Text()
		switch {
		case strings.HasPrefix(text, "commit "):
			commit = strings.TrimPrefix(text, "commit ")
		case strings.HasPrefix(text, "+++ "):
			file = strings.TrimPrefix(strings.TrimPrefix(text, "+++ "), "b/")
		case hunk.MatchString(text):
			line, _ = strconv.Atoi(hunk.FindStringSubmatch(text)[1])
		case strings.HasPrefix(text, "+"):
			if flagged.MatchString(text) {
				leaks = append(leaks, leak{RuleID: "generic-api-key", File: file, Commit: commit, StartLine: line})
			}
			line++
		}
	}
	data, _ := json.Marshal(leaks)
	fmt.Println(string(data))
	return 0
}

func fakeDockerOnPath(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\n" + fakeGitleaksEnv + "=1 exec '" + exe + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func laneRepo(t *testing.T) (repo, wt, base string, home record.Home) {
	t.Helper()
	fakeDockerOnPath(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	base = commitFiles(t, repo, map[string]string{"src/index.ts": "export const app = 1\n"})
	git(t, repo, "branch", "staging")
	lanes, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt = filepath.Join(lanes, "lane")
	git(t, repo, "worktree", "add", "-q", "-b", "lane", wt, base)
	home = recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	return repo, wt, base, home
}

func TestASecretOnlyInTheLaneHistoryIsSquashedAwayAndTheMergeTakesTheSquash(t *testing.T) {
	repo, wt, base, home := laneRepo(t)
	commitFiles(t, wt, map[string]string{"src/garden.ts": storageKey})
	renamed := commitFiles(t, wt, map[string]string{"src/garden.ts": `export const GARDEN_STORE = "sproutdo.garden.v1"` + "\n"})

	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base, OSVCache: t.TempDir(), SquashHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || len(res.Findings) != 0 {
		t.Fatalf("verdict %s, findings %+v; want a pass once the history-only secret is squashed away", res.Verdict, res.Findings)
	}
	lane := git(t, repo, "rev-parse", "refs/heads/lane")
	if res.Squashed != lane || res.SquashedFrom != renamed {
		t.Fatalf("squashed %q from %q; lane is at %s, the candidate was %s", res.Squashed, res.SquashedFrom, lane, renamed)
	}
	if head := git(t, wt, "rev-parse", "HEAD"); head != lane {
		t.Errorf("the lane worktree HEAD %s is not the lane branch %s", head, lane)
	}
	if n := git(t, repo, "rev-list", "--count", base+".."+lane); n != "1" {
		t.Errorf("the lane has %s commits after base; want one", n)
	}
	if parent := git(t, repo, "rev-parse", lane+"^"); parent != base {
		t.Errorf("the squash's parent is %s; want the base %s", parent, base)
	}
	if got, want := git(t, repo, "rev-parse", lane+"^{tree}"), git(t, repo, "rev-parse", renamed+"^{tree}"); got != want {
		t.Errorf("the squash's tree %s differs from the candidate's %s", got, want)
	}
	if status := git(t, wt, "status", "--porcelain"); status != "" {
		t.Errorf("the lane worktree is dirty after the squash:\n%s", status)
	}

	m, err := mergequeue.Merge(mergequeue.Input{Home: home, Request: req, Lane: "t1", Repo: repo, Branch: "lane", Staging: "staging", Base: base,
		Recheck: func(string, string) (mergequeue.Outcome, error) {
			t.Error("the squash has the checked tree, so the merge needs no recheck")
			return mergequeue.Outcome{Pass: true}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != mergequeue.Merged || m.Commit != res.Squashed {
		t.Fatalf("merge %s at %s; want the squash %s merged", m.Status, m.Commit, res.Squashed)
	}
	if history := git(t, repo, "log", "-p", "staging"); strings.Contains(history, "GARDEN_STORAGE_KEY") {
		t.Errorf("staging's history still holds the flagged line:\n%s", history)
	}
}

func TestASecretStillInTheCandidateTreeIsAFindingAndNothingIsSquashed(t *testing.T) {
	repo, wt, base, home := laneRepo(t)
	commitFiles(t, wt, map[string]string{"src/garden.ts": storageKey})
	candidate := commitFiles(t, wt, map[string]string{"src/plot.ts": "export const plot = 1\n"})

	res, err := redteam.Run(redteam.Input{Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base, OSVCache: t.TempDir(), SquashHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || len(res.Findings) != 1 || res.Findings[0].Rule != "secret" || res.Findings[0].Path != "src/garden.ts" {
		t.Fatalf("verdict %s, findings %+v; want the secret in src/garden.ts sent back", res.Verdict, res.Findings)
	}
	if res.Squashed != "" || res.SquashedFrom != "" {
		t.Errorf("squashed %q from %q; a secret still in the tree must not be squashed", res.Squashed, res.SquashedFrom)
	}
	if lane := git(t, repo, "rev-parse", "refs/heads/lane"); lane != candidate {
		t.Errorf("the lane moved to %s; want it left at the candidate %s", lane, candidate)
	}
	if n := git(t, repo, "rev-list", "--count", base+"..refs/heads/lane"); n != "2" {
		t.Errorf("the lane has %s commits after base; want its two commits kept", n)
	}
}
