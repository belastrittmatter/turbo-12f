package mergequeue

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	DefaultStaging = "staging"
	lockName       = "merge-queue"
	gitTimeout     = 2 * time.Minute
)

type Status string

const (
	Merged        Status = "merged"
	AlreadyMerged Status = "already-merged"
	Conflict      Status = "conflict"
	RecheckFailed Status = "recheck-failed"
)

type Outcome struct {
	Pass     bool
	Summary  string
	Findings []record.Finding
	Evidence []record.Ref
}

type Recheck func(worktree, commit string) (Outcome, error)

type Input struct {
	Home        record.Home
	Request     string
	Lane        string
	Repo        string
	Branch      string
	Staging     string
	Scratch     string
	Base        string
	CheckedTree string
	Recheck     Recheck
}

type Result struct {
	Status    Status
	Previous  string
	Commit    string
	Tree      string
	Rechecked bool
	Conflicts []string
	Overlap   []string
	Outcome   Outcome
	Report    record.Ref
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func Merge(in Input) (Result, error) {
	switch {
	case in.Home.Dir == "" || in.Request == "":
		return Result{}, fmt.Errorf("mergequeue: state home and request id are required")
	case in.Repo == "" || in.Branch == "":
		return Result{}, fmt.Errorf("mergequeue: repo and branch are required")
	case in.Recheck == nil:
		return Result{}, fmt.Errorf("mergequeue: a recheck function is required")
	}
	if in.Staging == "" {
		in.Staging = DefaultStaging
	}
	if in.Scratch == "" {
		in.Scratch = filepath.Join(in.Home.Dir, "merge-scratch", unsafeName.ReplaceAllString(in.Request+"-"+in.Lane, "-"))
	}
	var res Result
	err := in.Home.LockWait(lockName, func() (err error) {
		res, err = merge(in)
		return err
	})
	return res, err
}

func merge(in Input) (Result, error) {
	started := time.Now()
	if problems := in.Home.Verify(in.Request); len(problems) > 0 {
		return Result{}, fmt.Errorf("mergequeue: record integrity check failed for %s: %s", in.Request, strings.Join(problems, "; "))
	}
	staging, err := resolve(in.Repo, "refs/heads/"+in.Staging)
	if err != nil {
		return Result{}, fmt.Errorf("mergequeue: no %s branch in %s: %w", in.Staging, in.Repo, err)
	}
	lane, err := resolve(in.Repo, "refs/heads/"+in.Branch)
	if err != nil {
		return Result{}, fmt.Errorf("mergequeue: no lane branch %s in %s: %w", in.Branch, in.Repo, err)
	}
	checked := in.CheckedTree
	if checked == "" {
		if checked, err = gitio.Run(in.Repo, "rev-parse", lane+"^{tree}"); err != nil {
			return Result{}, err
		}
	}
	res := Result{Previous: staging}
	if in.Base != "" && in.Base != staging {
		if res.Overlap, err = overlap(in.Repo, in.Base, lane, staging); err != nil {
			return Result{}, err
		}
	}
	if ancestor(in.Repo, lane, staging) {
		res.Status, res.Commit = AlreadyMerged, staging
		res.Tree, err = gitio.Run(in.Repo, "rev-parse", staging+"^{tree}")
		if err != nil {
			return res, err
		}
		return res, finish(in, &res, started, checked)
	}
	remove, err := gitio.Exec.DetachedCheckout(in.Repo, in.Scratch, lane)
	if err != nil {
		return Result{}, err
	}
	defer remove()
	if conflicts, err := rebase(in.Scratch, staging); err != nil {
		return Result{}, err
	} else if len(conflicts) > 0 {
		res.Status, res.Conflicts = Conflict, conflicts
		return res, finish(in, &res, started, checked)
	}
	if res.Commit, err = gitio.Run(in.Scratch, "rev-parse", "HEAD"); err != nil {
		return Result{}, err
	}
	if res.Tree, err = gitio.Run(in.Scratch, "rev-parse", "HEAD^{tree}"); err != nil {
		return Result{}, err
	}
	if res.Commit == staging {
		res.Status = AlreadyMerged
		return res, finish(in, &res, started, checked)
	}
	if res.Tree != checked {
		res.Rechecked = true
		if res.Outcome, err = in.Recheck(in.Scratch, res.Commit); err != nil {
			return Result{}, err
		}
		if !res.Outcome.Pass {
			res.Status = RecheckFailed
			return res, finish(in, &res, started, checked)
		}
	}
	if err := fastForward(in.Repo, in.Staging, staging, res.Commit); err != nil {
		return Result{}, err
	}
	res.Status = Merged
	return res, finish(in, &res, started, checked)
}

func resolve(repo, ref string) (string, error) {
	return gitio.Run(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
}

func ancestor(repo, a, b string) bool {
	obs, err := git(repo, "merge-base", "--is-ancestor", a, b)
	return err == nil && obs.ExitCode == 0 && !obs.TimedOut
}

var identity = map[string]string{
	"GIT_COMMITTER_NAME": "t12 merge queue", "GIT_COMMITTER_EMAIL": "merge-queue@t12.local",
	"GIT_AUTHOR_NAME": "t12 merge queue", "GIT_AUTHOR_EMAIL": "merge-queue@t12.local",
}

func git(dir string, args ...string) (runner.Observation, error) {
	argv := append([]string{"git"}, gitio.Hardened...)
	argv = append(argv, "-c", "commit.gpgsign=false")
	return runner.Run(runner.Spec{Argv: append(argv, args...), Dir: dir, Env: identity, Timeout: gitTimeout})
}

func mustGit(dir string, args ...string) (string, error) {
	obs, err := git(dir, args...)
	if err != nil {
		return "", err
	}
	if obs.TimedOut || obs.ExitCode != 0 {
		return "", fmt.Errorf("git %s failed (exit=%d, timed_out=%t): %.500s", strings.Join(args, " "), obs.ExitCode, obs.TimedOut,
			strings.TrimSpace(obs.Stderr+obs.Stdout))
	}
	return strings.TrimSpace(obs.Stdout), nil
}

func rebase(dir, onto string) ([]string, error) {
	obs, err := git(dir, "rebase", onto)
	if err != nil {
		return nil, err
	}
	if obs.ExitCode == 0 && !obs.TimedOut {
		return nil, nil
	}
	out, _ := mustGit(dir, "diff", "--name-only", "--diff-filter=U")
	var files []string
	for f := range strings.SplitSeq(out, "\n") {
		if f != "" {
			files = append(files, f)
		}
	}
	_, _ = git(dir, "rebase", "--abort")
	if len(files) == 0 {
		return nil, fmt.Errorf("git rebase %s failed without a text conflict (exit=%d): %.500s", onto, obs.ExitCode, strings.TrimSpace(obs.Stderr+obs.Stdout))
	}
	return files, nil
}

func fastForward(repo, staging, old, commit string) error {
	tip, err := resolve(repo, "refs/heads/"+staging)
	if err != nil {
		return err
	}
	if tip != old {
		return fmt.Errorf("mergequeue: %s moved from %.12s to %.12s during the merge", staging, old, tip)
	}
	if !ancestor(repo, old, commit) {
		return fmt.Errorf("mergequeue: %.12s does not descend from %s (%.12s)", commit, staging, old)
	}
	if dir := checkedOutAt(repo, staging); dir != "" {
		_, err := mustGit(dir, "merge", "--ff-only", commit)
		return err
	}
	_, err = mustGit(repo, "update-ref", "-m", "t12 merge queue: fast-forward "+staging, "refs/heads/"+staging, commit, old)
	return err
}

func checkedOutAt(repo, branch string) string {
	out, err := mustGit(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	dir := ""
	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch:
			return dir
		}
	}
	return ""
}

func finish(in Input, res *Result, started time.Time, checked string) error {
	merged := res.Status == Merged || res.Status == AlreadyMerged
	if merged {
		if err := logMerged(in, res); err != nil {
			return err
		}
	}
	rep := record.RoleReport{Role: "orchestrator", Request: in.Request, Lane: in.Lane, Step: "merge", Started: started, Ended: time.Now(),
		NotDone: []string{"Code review does not rerun on what a conflict resolution changed."}}
	rep.Cost.Seconds = rep.Ended.Sub(started).Seconds()
	rep.Did = append(rep.Did, fmt.Sprintf("Rebased lane branch %s onto %s at %.12s in a scratch worktree under the merge-queue lock.",
		in.Branch, in.Staging, res.Previous))
	if len(res.Overlap) > 0 {
		rep.Did = append(rep.Did, fmt.Sprintf("The lane and %s both changed %s since the lane began.", in.Staging, strings.Join(res.Overlap, ", ")))
	}
	switch res.Status {
	case Merged, AlreadyMerged:
		rep.Verdict = record.Pass
		if res.Status == Merged {
			rep.Did = append(rep.Did, fmt.Sprintf("Fast-forwarded %s to %.12s (tree %.12s).", in.Staging, res.Commit, res.Tree))
			rep.Done = append(rep.Done, fmt.Sprintf("%s is at %.12s", in.Staging, res.Commit))
		} else {
			rep.Did = append(rep.Did, in.Staging+" already holds the lane's changes; nothing moved.")
			rep.Done = append(rep.Done, "the lane's changes are in "+in.Staging)
		}
		rep.Next = "DevOps deploy dry-run"
	case Conflict:
		rep.Verdict = record.Fail
		rep.Did = append(rep.Did, fmt.Sprintf("Rebase stopped on a text conflict in %s and was aborted.", strings.Join(res.Conflicts, ", ")))
		rep.NotDone = append(rep.NotDone, in.Staging+" was not changed.")
		rep.Next = "Resume the Engineer to resolve the conflict, then merge again."
		for _, f := range res.Conflicts {
			rep.Findings = append(rep.Findings, record.Finding{ID: "merge-conflict-" + shortHash(f), Severity: record.Blocking,
				Rule: "merge-conflict", Path: f, Message: fmt.Sprintf("text conflict in %s when rebasing %s onto %s", f, in.Branch, in.Staging)})
		}
	case RecheckFailed:
		rep.Verdict = record.Fail
		rep.Did = append(rep.Did, fmt.Sprintf("The merged tree %.12s differs from the checked tree %.12s and failed the recheck: %s",
			res.Tree, checked, res.Outcome.Summary))
		rep.NotDone = append(rep.NotDone, in.Staging+" was not changed.")
		rep.Next = "Follow the fix loop on the merged tree, then merge again."
		rep.Findings = append(rep.Findings, res.Outcome.Findings...)
		rep.Evidence = append(rep.Evidence, res.Outcome.Evidence...)
	}
	if res.Rechecked && res.Status != RecheckFailed {
		rep.Did = append(rep.Did, fmt.Sprintf("The merged tree %.12s differed from the checked tree %.12s; the recheck passed: %s",
			res.Tree, checked, res.Outcome.Summary))
		rep.Evidence = append(rep.Evidence, res.Outcome.Evidence...)
	} else if res.Status == Merged {
		rep.Did = append(rep.Did, fmt.Sprintf("The merged tree equals the checked tree %.12s; no recheck needed.", checked))
	}
	ref, err := in.Home.WriteReport(rep)
	res.Report = ref
	return err
}

func logMerged(in Input, res *Result) error {
	events, err := in.Home.Events(in.Request)
	if err != nil {
		return err
	}
	if res.Status == AlreadyMerged {
		for _, e := range events {
			if e.Type == record.EvMerged && e.Lane == in.Lane && e.Detail["branch"] == in.Branch {
				return nil
			}
		}
	}
	_, err = in.Home.Append(in.Request, record.Event{Lane: in.Lane, Role: "orchestrator", Step: "merge", Type: record.EvMerged,
		Detail: map[string]any{"branch": in.Branch, "staging": in.Staging, "previous": res.Previous, "commit": res.Commit,
			"tree": res.Tree, "rechecked": res.Rechecked, "already_merged": res.Status == AlreadyMerged, "overlap": res.Overlap}})
	return err
}

func overlap(repo, base, lane, staging string) ([]string, error) {
	changed := func(to string) (map[string]bool, error) {
		out, err := gitio.Run(repo, "diff", "--name-only", "--no-renames", "-z", base, to)
		if err != nil {
			return nil, err
		}
		set := map[string]bool{}
		for p := range strings.SplitSeq(out, "\x00") {
			if p != "" {
				set[p] = true
			}
		}
		return set, nil
	}
	ours, err := changed(lane)
	if err != nil {
		return nil, err
	}
	theirs, err := changed(staging)
	if err != nil {
		return nil, err
	}
	var both []string
	for p := range ours {
		if theirs[p] {
			both = append(both, p)
		}
	}
	slices.Sort(both)
	return both, nil
}

func shortHash(s string) string { return store.SHA256([]byte(s))[:8] }
