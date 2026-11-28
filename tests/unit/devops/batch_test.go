package devops_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func linearStaging(t *testing.T) (repo string, commits []string) {
	t.Helper()
	repo = t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "staging")
	run("commit", "-q", "--allow-empty", "-m", "base")
	commits = append(commits, run("rev-parse", "HEAD"))
	for i := 1; i <= 5; i++ {
		content := "ok"
		if i >= 3 {
			content = "BROKEN"
		}
		if err := os.WriteFile(filepath.Join(repo, "state"), []byte(content+strconv.Itoa(i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "state")
		run("commit", "-q", "-m", "c"+strconv.Itoa(i))
		commits = append(commits, run("rev-parse", "HEAD"))
	}
	return repo, commits
}

func TestABrokenTipIsBisectedAndOnlyTheLaneThatMergedTheCulpritFails(t *testing.T) {
	repo, c := linearStaging(t)
	var runs []string
	b := &devops.Batch{DryRun: func(lane, commit string) (devops.DeployResult, error) {
		runs = append(runs, commit)
		out, err := exec.Command("git", "-C", repo, "show", commit+":state").Output()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(string(out), "BROKEN") {
			return devops.DeployResult{Verdict: record.Fail}, nil
		}
		return devops.DeployResult{Verdict: record.Pass}, nil
	}}
	lanes := []struct {
		name           string
		previous, last string
		want           record.Verdict
	}{
		{"a", c[0], c[2], record.Pass},
		{"b", c[2], c[3], record.Fail},
		{"c", c[3], c[5], record.Pass},
	}
	for i, l := range lanes {
		v, findings, res, err := b.Check(l.name, repo, "staging", c[0], l.previous, l.last)
		if err != nil {
			t.Fatal(err)
		}
		if v != l.want || res.Culprit != c[3] || res.Tip != c[5] || res.Shared != (i > 0) {
			t.Fatalf("lane %s: verdict %s, result %+v", l.name, v, res)
		}
		if (len(findings) == 1) != (l.want == record.Fail) {
			t.Fatalf("lane %s: findings %v", l.name, findings)
		}
	}
	seen := map[string]int{}
	for _, r := range runs {
		seen[r]++
		if seen[r] > 1 {
			t.Fatalf("commit %.7s was dry-run twice: %v", r, runs)
		}
	}
	if seen[c[5]] != 1 || len(runs) > 4 {
		t.Fatalf("the tip runs once and the bisect at most three probes: %v", runs)
	}
}

func TestABlockedBisectProbeStopsTheBisectAndBlamesNoLane(t *testing.T) {
	t.Parallel()
	repo, c := linearStaging(t)
	blockProbes := true
	runs := 0
	b := &devops.Batch{DryRun: func(lane, commit string) (devops.DeployResult, error) {
		runs++
		out, err := exec.Command("git", "-C", repo, "show", commit+":state").Output()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case commit != c[5] && blockProbes:
			return devops.DeployResult{Verdict: record.Blocked}, nil
		case strings.HasPrefix(string(out), "BROKEN"):
			return devops.DeployResult{Verdict: record.Fail}, nil
		}
		return devops.DeployResult{Verdict: record.Pass}, nil
	}}
	v, findings, _, err := b.Check("b", repo, "staging", c[0], c[2], c[3])
	if err != nil {
		t.Fatal(err)
	}
	if v != record.Blocked || len(findings) != 1 || findings[0].ID != "deploy-blocked" {
		t.Fatalf("a blocked probe: %s %v", v, findings)
	}
	blockProbes = false
	before := runs
	if v, _, res, err := b.Check("b", repo, "staging", c[0], c[2], c[3]); err != nil || v != record.Fail || res.Culprit != c[3] || runs == before {
		t.Fatalf("probes run again once they can run: %s %+v %v (runs %d, before %d)", v, res, err, runs, before)
	}
}
