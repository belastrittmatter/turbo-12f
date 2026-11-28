package release_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func t12(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Main(args, &out, &errOut, cli.Real())
	return code, out.String() + errOut.String()
}

const req = "r-20261122-210000-c0de"

func inRelease(t *testing.T) (repo string, h record.Home, tree string) {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	cat, err := product.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := product.Write(repo, cat.NewProduct("bakery-blog"), product.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "product")
	git(t, repo, "branch", "staging")
	git(t, repo, "checkout", "-q", "staging")
	if err := os.WriteFile(filepath.Join(repo, "comments.ts"), []byte("export const comments = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "comments")
	git(t, repo, "checkout", "-q", "main")

	h, err = record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Comments"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	tree = git(t, repo, "rev-parse", "staging^{tree}")
	if err := release.LedgerOf(h, "bakery-blog").SaveChecks(release.Checks{Tree: tree, Checks: []release.Check{{Name: "full E2E and the build", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}
	return repo, h, tree
}

func TestAnOpenSevereBugFromTheBugBashKeepsTheGateRed(t *testing.T) {
	repo, h, tree := inRelease(t)
	if err := release.LedgerOf(h, "bakery-blog").SignOff(release.SignOff{Request: req, Tree: tree, By: "lan"}); err != nil {
		t.Fatal(err)
	}
	const bug = "r-20261122-210500-b0b0"
	if _, err := h.Create(bug, map[string]any{"title": "Comments lose emoji"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comments lose emoji", "type": "bug", "severity": "Sev-2", "parent": ""}},
	} {
		if _, err := h.Append(bug, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Append(req, record.Event{Type: record.EvBugReported, Detail: map[string]any{"request": bug, "by": "tess"}}); err != nil {
		t.Fatal(err)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "Comments lose emoji") {
		t.Fatalf("gate with an open Sev-2 from the bug bash: %d\n%s", code, out)
	}
	if _, err := h.Append(bug, record.Event{Type: record.EvDelivered, Detail: map[string]any{"by": "lan"}}); err != nil {
		t.Fatal(err)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code != 0 {
		t.Fatalf("gate once the bug is delivered: %d\n%s", code, out)
	}
}

func TestASevereBugWhoseFixMergedDoesNotHoldTheGate(t *testing.T) {
	_, h, tree := inRelease(t)
	if err := release.LedgerOf(h, "bakery-blog").SignOff(release.SignOff{Request: req, Tree: tree, By: "lan"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded,
		Detail: map[string]any{"title": "bug: post-formatting-fix", "type": "bug", "severity": "sev-2", "parent": ""}}); err != nil {
		t.Fatal(err)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "post-formatting-fix") {
		t.Fatalf("gate with the bug's fix not merged: %d\n%s", code, out)
	}
	if _, err := h.Append(req, record.Event{Lane: "t2", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code != 0 {
		t.Fatalf("gate once the fix merged: %d\n%s", code, out)
	}
}

func TestTheReleaseMergesOnlyOnAGreenGateAndDeliversTheSignedOffRequest(t *testing.T) {
	repo, h, tree := inRelease(t)

	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "is not signed off") {
		t.Fatalf("gate before sign-off: %d\n%s", code, out)
	}
	if code, out := t12(t, "release", "merge", "--home", h.Dir, "--request", req, "--by", "lan"); code == 0 || !strings.Contains(out, "red") {
		t.Fatalf("merge on a red gate: %d\n%s", code, out)
	}
	if git(t, repo, "rev-parse", "main^{tree}") == tree {
		t.Fatal("a red gate merged")
	}
	if code, out := t12(t, "release", "signoff", "--home", h.Dir, "--request", req, "--by", "lan"); code != 0 {
		t.Fatalf("signoff: %d\n%s", code, out)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code != 0 || !strings.Contains(out, "Release gate: green") {
		t.Fatalf("gate after sign-off: %d\n%s", code, out)
	}
	code, out := t12(t, "release", "merge", "--home", h.Dir, "--request", req, "--by", "lan")
	if code != 0 || git(t, repo, "rev-parse", "main^{tree}") != tree {
		t.Fatalf("merge on a green gate: %d\n%s", code, out)
	}
	events, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != record.EvDelivered || last.Detail["promotion"] != "refused" || last.Detail["rolled_back"] != false {
		t.Fatalf("delivery: %+v\n%s", last, out)
	}
	if code, out := t12(t, "release", "signoff", "--home", h.Dir, "--request", req, "--by", "lan"); code == 0 {
		t.Fatalf("a delivered request was signed off again: %s", out)
	}
}

func TestTheReleaseCarriesOnlyTheMergedLanesCriteria(t *testing.T) {
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Blog"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"criteria": []any{"BLOG-REQ-001", "BLOG-SC-001"}}},
		{Lane: "t1-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"criteria": []any{"BLOG-REQ-003", "BLOG-SC-005"}}},
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := h.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, err := release.MergedCriteria(h, req)
	if err != nil {
		t.Fatal(err)
	}
	if !got["BLOG-SC-001"] || !got["BLOG-REQ-001"] || got["BLOG-SC-005"] || len(got) != 2 {
		t.Fatalf("carried criteria %v: want only the merged lane's", got)
	}
}

type movingStaging struct {
	gitio.Git
	t     *testing.T
	repo  string
	armed bool
}

func (m *movingStaging) RevParse(dir, ref string) (string, error) {
	out, err := m.Git.RevParse(dir, ref)
	if m.armed && ref == "staging^{tree}" {
		m.armed = false
		git(m.t, m.repo, "checkout", "-q", "staging")
		if err := os.WriteFile(filepath.Join(m.repo, "late.ts"), []byte("export const late = 1\n"), 0o644); err != nil {
			m.t.Fatal(err)
		}
		git(m.t, m.repo, "add", "-A")
		git(m.t, m.repo, "commit", "-q", "-m", "a later lane")
		git(m.t, m.repo, "checkout", "-q", "main")
	}
	return out, err
}

func TestTheReleaseRefusesToMergeAStagingThatMovedAfterTheGate(t *testing.T) {
	repo, h, _ := inRelease(t)
	if code, out := t12(t, "release", "signoff", "--home", h.Dir, "--request", req, "--by", "lan"); code != 0 {
		t.Fatalf("signoff: %d\n%s", code, out)
	}
	before := git(t, repo, "rev-parse", "main")
	moving := &movingStaging{Git: gitio.Exec, t: t, repo: repo, armed: true}
	gitio.Exec = moving
	t.Cleanup(func() { gitio.Exec = moving.Git })
	code, out := t12(t, "release", "merge", "--home", h.Dir, "--request", req, "--by", "lan")
	if code == 0 || !strings.Contains(out, "moved after the release gate") {
		t.Fatalf("merge after staging moved: %d\n%s", code, out)
	}
	if after := git(t, repo, "rev-parse", "main"); after != before {
		t.Fatalf("main moved to %s although the gate judged another tree", after)
	}
}

type lateTampering struct {
	gitio.Git
	t      *testing.T
	evPath string
	armed  bool
}

func (m *lateTampering) RevParse(dir, ref string) (string, error) {
	out, err := m.Git.RevParse(dir, ref)
	if m.armed && strings.HasSuffix(ref, "^{tree}") {
		m.armed = false
		raw, rerr := os.ReadFile(m.evPath)
		if rerr != nil {
			m.t.Fatal(rerr)
		}
		tampered := strings.Replace(string(raw), `"title":"Comments"`, `"title":"Tampered"`, 1)
		if werr := os.WriteFile(m.evPath, []byte(tampered), 0o600); werr != nil {
			m.t.Fatal(werr)
		}
	}
	return out, err
}

func TestReleaseGateAndMergeFailClosedOnTamperedRecord(t *testing.T) {
	repo, h, _ := inRelease(t)
	if code, out := t12(t, "release", "signoff", "--home", h.Dir, "--request", req, "--by", "lan"); code != 0 {
		t.Fatalf("signoff: %d\n%s", code, out)
	}
	evPath := filepath.Join(h.RequestDir(req), "events.jsonl")
	orig, err := os.ReadFile(evPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(orig), `"title":"Comments"`, `"title":"Tampered"`, 1)
	if err := os.WriteFile(evPath, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	g, _, _, err := release.GateFor(h, req)
	if err != nil || g.Green || !strings.Contains(strings.Join(g.Reasons, "\n"), "integrity") {
		t.Fatalf("GateFor must fail closed on tampered record: g=%+v err=%v", g, err)
	}
	if code, out := t12(t, "release", "gate", "--home", h.Dir, "--request", req); code == 0 || !strings.Contains(out, "integrity") {
		t.Fatalf("t12 release gate on tampered record: code=%d\n%s", code, out)
	}

	if err := os.WriteFile(evPath, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	before := git(t, repo, "rev-parse", "main")
	hook := &lateTampering{Git: gitio.Exec, t: t, evPath: evPath, armed: true}
	gitio.Exec = hook
	t.Cleanup(func() { gitio.Exec = hook.Git })
	if code, out := t12(t, "release", "merge", "--home", h.Dir, "--request", req, "--by", "lan"); code == 0 || !strings.Contains(out, "integrity") {
		t.Fatalf("release merge must fail closed on late tamper: code=%d\n%s", code, out)
	}
	if after := git(t, repo, "rev-parse", "main"); after != before {
		t.Fatalf("main moved despite tampered record")
	}
}
