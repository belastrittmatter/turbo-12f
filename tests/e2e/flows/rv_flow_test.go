package flows

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// Review, QC, check and verify over a real git worktree: the commit the final step pinned is the
// commit the static checks, the verification, the reviews and check all look at, and a real commit
// on the branch is noticed by `verify` and refused by `check`.

// reviewRoles are the two built-in review roles, in the order the run asks for them.
var reviewRoles = []string{"reviewer-bugs", "reviewer-quality"}

// rvToReview runs the shell toy through red, green, the final step and the QC steps before review
// (static, verification, the verifier): a run that waits for its reviewers.
func rvToReview(t *testing.T) *toyrepo.Repo {
	t.Helper()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	redOK(t, r)
	green := r.Diff(map[string]*string{"app.sh": new("greet() { echo v2; }\n")})
	if res := r.CallPatch("green", "green_ready", map[string]any{"summary": "v2"}, green); res.Code != 0 {
		t.Fatalf("green exited %d:\n%s", res.Code, res.Out())
	}
	refactor := r.Diff(map[string]*string{"app.sh": new("# says v2\ngreet() { echo v2; }\n")})
	if res := r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "comment", "changed": true}, refactor); res.Code != 0 {
		t.Fatalf("refactor exited %d:\n%s", res.Code, res.Out())
	}
	finish(t, r)
	qcToReview(t, r)
	return r
}

func rvReview(r *toyrepo.Repo, role, verdict string) toyrepo.Result {
	report := filepath.Join(r.Root, "review-"+role+"-"+verdict+".md")
	if err := os.WriteFile(report, []byte("Verdict: "+verdict+"\n\nChecked the diff against the criteria.\n"), 0o600); err != nil {
		r.T.Fatal(err)
	}
	return r.T12(append([]string{"review"}, append(r.Flags(), "--role", role, "--session", role+"-session",
		"--verdict", verdict, "--report", report)...)...)
}

// rvApproveAll approves with every review role.
func rvApproveAll(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	for _, role := range reviewRoles {
		if res := rvReview(r, role, "approve"); res.Code != 0 {
			t.Fatalf("%s review exited %d:\n%s", role, res.Code, res.Out())
		}
	}
}

// boardNext is the toy's row of `board --json`: its next step and the reviews it could run together.
func boardNext(t *testing.T, r *toyrepo.Repo) (next string, parallel []string) {
	t.Helper()
	var rows []struct {
		TaskID   string   `json:"task_id"`
		Next     string   `json:"next"`
		Parallel []string `json:"parallel"`
	}
	if err := json.Unmarshal([]byte(r.Must("board", "--json", "--home", r.Home).Stdout), &rows); err != nil {
		t.Fatalf("board --json: %v", err)
	}
	for _, row := range rows {
		if row.TaskID == r.ID {
			return row.Next, row.Parallel
		}
	}
	t.Fatalf("the board has no row for %s", r.ID)
	return "", nil
}

func TestRvTheBoardNamesTheVerifierBeforeTheReviewsAndThenBothReviewersTogether(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	redOK(t, r)
	green := r.Diff(map[string]*string{"app.sh": new("greet() { echo v2; }\n")})
	mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "v2"}, green))
	mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "none", "changed": false}, ""))
	finish(t, r)
	r.Must(append([]string{"qc"}, r.Flags()...)...)
	r.Must(append([]string{"qc"}, r.Flags()...)...)
	if next, parallel := boardNext(t, r); next != "verifier: verify" || len(parallel) != 0 {
		t.Errorf("at the verifier step the board says next %q, parallel %v; want verifier: verify and no parallel reviews", next, parallel)
	}
	mustAct(t, r.Verify("pass"))
	if _, parallel := boardNext(t, r); !slices.Equal(parallel, []string{"reviewer-bugs: review", "reviewer-quality: review"}) {
		t.Errorf("with both reviews pending the board says parallel %v", parallel)
	}
	if res := rvReview(r, "reviewer-bugs", "approve"); res.Code != 0 {
		t.Fatalf("review exited %d:\n%s", res.Code, res.Out())
	}
	if _, parallel := boardNext(t, r); !slices.Equal(parallel, []string{"reviewer-quality: review"}) {
		t.Errorf("with one review left the board says parallel %v", parallel)
	}
}

func rvVerify(r *toyrepo.Repo) toyrepo.Result {
	return r.T12(append([]string{"verify"}, r.Flags()...)...)
}

func TestRvARunOverRealGitIsReviewedCheckedAndVerified(t *testing.T) {
	t.Parallel()
	r := rvToReview(t)
	if res := r.T12(append([]string{"check"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "check requires every QC step passed on the candidate") {
		t.Fatalf("check before the reviews: exit %d:\n%s", res.Code, res.Out())
	}
	if res := rvReview(r, "reviewer-bugs", "approve"); res.Code != 0 || strings.Contains(res.Stdout, "check next") {
		t.Fatalf("the first review exited %d:\n%s", res.Code, res.Out())
	}
	if step := model.QCStepOf(r.Run()); step != "review" {
		t.Fatalf("one of two reviews left QC at %s, want review", step)
	}
	if res := rvReview(r, "reviewer-quality", "approve"); res.Code != 0 || !strings.Contains(res.Stdout, "every required review approves, check next") {
		t.Fatalf("the last review exited %d:\n%s", res.Code, res.Out())
	}
	if step := model.QCStepOf(r.Run()); step != "passed" || r.Run()["phase"] != "qc" {
		t.Fatalf("after both reviews: phase %v, QC %s", r.Run()["phase"], step)
	}
	r.Must(append([]string{"check"}, r.Flags()...)...)
	run := r.Run()
	candidate := model.Str(model.Obj(run["candidate"])["commit"])
	if run["phase"] != "local-verified" || candidate != r.WT("rev-parse", "HEAD") {
		t.Fatalf("phase %v, candidate %s, HEAD %s", run["phase"], candidate, r.WT("rev-parse", "HEAD"))
	}
	manifest := r.Evidence("manifest.txt")
	for _, want := range []string{"candidate commit: " + candidate, "QC on " + candidate[:12] + ": step passed", "static unit: passed",
		"verification: skipped", "review reviewer-bugs: approve", "review reviewer-quality: approve"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest lacks %q:\n%s", want, manifest)
		}
	}
	res := rvVerify(r)
	if res.Code != 0 {
		t.Fatalf("verify exited %d:\n%s", res.Code, res.Out())
	}
	for _, name := range []string{"PASS event-chain", "PASS evidence-refs", "PASS exit-codes", "PASS worktree", "PASS manifest"} {
		if !strings.Contains(res.Stdout, name) {
			t.Errorf("verify printed %q, want %q", res.Stdout, name)
		}
	}
}

func TestRvARealCommitOnTheBranchIsNoticedByVerifyAndRefusedByCheck(t *testing.T) {
	t.Parallel()
	r := rvToReview(t)
	rvApproveAll(t, r)
	candidate := r.WT("rev-parse", "HEAD")

	// the locked red test is deleted in a real commit
	r.WT("rm", "-q", greetTestFile)
	r.WT("commit", "-qm", "test: drop the red test")
	res := rvVerify(r)
	if res.Code != 1 || !strings.Contains(res.Stdout, "FAIL worktree: HEAD moved (expected "+candidate[:12]+")") {
		t.Errorf("verify after the deleted test: exit %d\n%s", res.Code, res.Out())
	}
	if res := r.T12(append([]string{"check"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "refusing check: HEAD moved since the final step") {
		t.Errorf("check after the deleted test: exit %d\n%s", res.Code, res.Out())
	}
	if phase := model.Str(r.Run()["phase"]); phase != "qc" {
		t.Errorf("a refused check left the phase at %s", phase)
	}

	// a dirty worktree on the right commit is refused by check but not by verify's pinned commit
	r.WT("reset", "-q", "--hard", candidate)
	r.Write("scratch.txt", "dirty\n")
	if res := r.T12(append([]string{"check"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "refusing check: worktree has uncommitted changes") {
		t.Errorf("check with a dirty worktree: exit %d\n%s", res.Code, res.Out())
	}
	if res := rvVerify(r); res.Code != 0 {
		t.Errorf("verify on the candidate commit: exit %d\n%s", res.Code, res.Out())
	}
	r.WT("clean", "-qfd")
	r.Must(append([]string{"check"}, r.Flags()...)...)
}

func TestRvAReviewIsRefusedOnACommitThatIsNotTheCandidate(t *testing.T) {
	t.Parallel()
	r := rvToReview(t)
	r.Write("notes.txt", "later\n")
	r.WT("add", "-A")
	r.WT("commit", "-qm", "chore: notes")
	if res := rvReview(r, "reviewer-bugs", "approve"); res.Code != 1 || !strings.Contains(res.Stderr, "refusing review: HEAD moved since the final step") {
		t.Errorf("review exited %d:\n%s", res.Code, res.Out())
	}
	if reviews := model.List(r.Run()["reviews"]); len(reviews) != 0 {
		t.Errorf("reviews %v", reviews)
	}
}
