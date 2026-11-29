package bencheval_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func buildBenchCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "t12-bench")
	out, err := exec.Command("go", "build", "-o", bin, "../../../cmd/t12-bench").CombinedOutput()
	if err != nil {
		t.Fatalf("build cmd/t12-bench: %v\n%s", err, out)
	}
	return bin
}

func TestBenchCLITokensSummarizeAndPreFlight(t *testing.T) {
	t.Parallel()
	bin := buildBenchCLI(t)
	tmp := t.TempDir()

	h := recordtest.New(t)
	events := `{"seq":1,"type":"session","detail":{"id":"s1","usage":[{"input":12,"output":8,"cache_read":100,"cache_write":5,"reasoning":3}]}}` + "\n"
	putLog(t, h, "r-1", []byte(events))
	tokens := exec.Command(bin, "tokens", "--home", h.Dir, "--request", "r-1")
	tokens.Env = append(os.Environ(), recordtest.Env(h)...)
	out, err := tokens.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "125" {
		t.Fatalf("tokens = %q (%v), want 125", out, err)
	}

	logPath := filepath.Join(tmp, "baseline.txt")
	logBody := strings.Join([]string{
		"bench: pass arm=t12-omp-r1 task=plant-sitting request=r-1 lanes=1/1 paused=0 blocked=0 elapsed=12s tokens=125 home=/tmp/h1",
		"bench: fail arm=t12-omp-r2 task=plant-sitting request=r-2 lanes=1/1 paused=0 blocked=0 elapsed=18s tokens=225 home=/tmp/h2",
		"bench: pass arm=t12-omp-r3 task=plant-sitting request=r-3 lanes=1/1 paused=0 blocked=0 elapsed=15s tokens=175 home=/tmp/h3",
	}, "\n") + "\n"
	if err := os.WriteFile(logPath, []byte(logBody), 0o600); err != nil {
		t.Fatal(err)
	}
	sumOut, err := exec.Command(bin, "summarize", "--log", logPath, "--k", "3").CombinedOutput()
	if err != nil {
		t.Fatalf("summarize failed: %v\n%s", err, sumOut)
	}
	for _, want := range []string{"plant-sitting", "2/3", "pass@3", "pass^3", "0.667", "1.000", "0.296", "15.0s (IQR 3.0s)", "175 (IQR 50)"} {
		if !strings.Contains(string(sumOut), want) {
			t.Errorf("summarize missing %q:\n%s", want, sumOut)
		}
	}

	cmd := exec.Command(bin, "grade", "--home", h.Dir, "--request", "r-1", "--repo", tmp, "--check", filepath.Join(tmp, "missing.sh"))
	cmd.Env = append(os.Environ(), recordtest.Env(h)...)
	gradeOut, gradeErr := cmd.CombinedOutput()
	if gradeErr == nil || !strings.Contains(string(gradeOut), "missing.sh") {
		t.Fatalf("expected failure for missing check script, got err=%v out=%s", gradeErr, gradeOut)
	}

	usageCmd := exec.Command(bin, "tokens")
	usageOut, usageErr := usageCmd.CombinedOutput()
	if usageErr == nil || usageCmd.ProcessState.ExitCode() != 2 {
		t.Fatalf("expected exit 2 on missing --request, got code=%d err=%v out=%s", usageCmd.ProcessState.ExitCode(), usageErr, usageOut)
	}
}
