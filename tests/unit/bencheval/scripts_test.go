package bencheval_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

type benchTaskSpec struct {
	ID           string   `json:"id"`
	Sentence     string   `json:"sentence"`
	Type         string   `json:"type"`
	Issue        string   `json:"issue"`
	IssuesFile   string   `json:"issues_file"`
	Issues       []string `json:"issues"`
	Check        string   `json:"check"`
	FixtureSetup string   `json:"fixture_setup"`
	Acceptor     string   `json:"acceptor"`
}

func TestBenchTasksAndFixturesAreValidOffline(t *testing.T) {
	t.Parallel()
	benchDir, err := filepath.Abs("../../../bench")
	if err != nil {
		t.Fatal(err)
	}
	taskFiles, err := filepath.Glob(filepath.Join(benchDir, "tasks", "*.json"))
	if err != nil || len(taskFiles) < 5 {
		t.Fatalf("expected at least 5 bench tasks, got %v (%v)", taskFiles, err)
	}

	seen := map[string]bool{}
	for _, tf := range taskFiles {
		data, err := os.ReadFile(tf)
		if err != nil {
			t.Fatal(err)
		}
		var spec benchTaskSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			t.Fatalf("%s: decode JSON: %v", tf, err)
		}
		seen[spec.ID] = true
		if spec.ID == "" || spec.Sentence == "" || spec.Type == "" || spec.Acceptor == "" || spec.Check == "" {
			t.Errorf("%s: missing required field in %+v", tf, spec)
		}
		if spec.Issue == "" && len(spec.Issues) == 0 {
			t.Errorf("%s: missing issue or issues", tf)
		}

		checkPath := filepath.Join(benchDir, filepath.FromSlash(spec.Check))
		info, err := os.Stat(checkPath)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			t.Errorf("%s: hidden check %s must exist and be executable (err=%v)", tf, checkPath, err)
		}

		if spec.FixtureSetup != "" {
			fixPath := filepath.Join(benchDir, filepath.FromSlash(spec.FixtureSetup))
			finfo, ferr := os.Stat(fixPath)
			if ferr != nil || !finfo.Mode().IsRegular() || finfo.Mode()&0o111 == 0 {
				t.Errorf("%s: fixture_setup %s must exist and be executable (err=%v)", tf, fixPath, ferr)
			}
			repo := filepath.Join(t.TempDir(), spec.ID)
			if out, rerr := exec.Command("bash", fixPath, repo).CombinedOutput(); rerr != nil {
				t.Fatalf("%s: fixture_setup failed: %v\n%s", tf, rerr, out)
			}
			if got, gerr := gitio.Exec.FileAt(repo, "refs/heads/main", project.ConfigPath); gerr != nil || got != nil {
				t.Errorf("%s: main branch must not contain %s (got=%q err=%v)", tf, project.ConfigPath, got, gerr)
			}
			prod, _, perr := project.LoadRepo(repo)
			if perr != nil {
				t.Fatalf("%s: LoadRepo on staging failed: %v", tf, perr)
			}
			if prod.Repository != "" {
				t.Errorf("%s: brownfield fixture staging config.json must omit repository, got %q", tf, prod.Repository)
			}
			if len(prod.Commands.Serve) == 0 || prod.ServeURL == "" || prod.CageImage == "" {
				t.Errorf("%s: brownfield fixture missing serve/serve_url/cage_image: %+v", tf, prod)
			}
			if probs := project.Check(repo); len(probs) > 0 {
				t.Errorf("%s: project.Check problems: %v", tf, probs)
			}
			if out, terr := exec.Command("npm", "--prefix", repo, "test").CombinedOutput(); terr != nil {
				t.Errorf("%s: baseline fixture tests failed: %v\n%s", tf, terr, out)
			}
		}

		if spec.IssuesFile != "" {
			ifPath := filepath.Join(benchDir, filepath.FromSlash(spec.IssuesFile))
			raw, rerr := os.ReadFile(ifPath)
			if rerr != nil {
				t.Fatalf("%s: read issues_file %s: %v", tf, ifPath, rerr)
			}
			var issues []ghissue.Issue
			if uerr := json.Unmarshal(raw, &issues); uerr != nil {
				t.Fatalf("%s: decode issues_file: %v", tf, uerr)
			}
			norm, nerr := ghissue.NormalizeIssues(issues, "", len(issues))
			if nerr != nil || len(norm) < 3 {
				t.Fatalf("%s: invalid issues_file contents: len=%d err=%v", tf, len(norm), nerr)
			}
			var refs []string
			for _, iss := range norm {
				refs = append(refs, iss.Ref)
			}
			for _, want := range spec.Issues {
				if !slices.Contains(refs, want) {
					t.Errorf("%s: issues_file missing initial issue %s", tf, want)
				}
			}
		}
	}

	for _, required := range []string{"plant-sitting", "bike-hours", "brownfield-notes-search", "brownfield-tasks-status", "multi-issue-reversal"} {
		if !seen[required] {
			t.Errorf("missing expected bench task %q", required)
		}
	}
}

func TestBenchScriptPreFlightAndOfflineSelftest(t *testing.T) {
	t.Parallel()
	benchDir, err := filepath.Abs("../../../bench")
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	missingTask := filepath.Join(tmp, "bad-task.json")
	taskBody := `{
  "id": "bad-task",
  "sentence": "Add a page",
  "type": "web-blog",
  "issue": "t12-bench/bench#99",
  "check": "checks/missing-check.sh",
  "acceptor": "Mara"
}`
	if err := os.WriteFile(missingTask, []byte(taskBody), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", filepath.Join(benchDir, "bench.sh"), missingTask, "omp", "arm")
	cmd.Env = append(os.Environ(), "T12_BENCH_HOME="+tmp)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "does not exist or is not executable") {
		t.Fatalf("expected bench.sh pre-flight failure for missing check, got err=%v out=%s", err, out)
	}

	if testing.Short() {
		return
	}
	self := exec.Command("bash", filepath.Join(benchDir, "selftest.sh"))
	self.Env = append(os.Environ(), recordtest.Env(recordtest.New(t))...) // the real t12-bench grade opens a database
	selfOut, selfErr := self.CombinedOutput()
	if selfErr != nil || !strings.Contains(string(selfOut), "selftest: ok") {
		t.Fatalf("selftest.sh failed: %v\n%s", selfErr, selfOut)
	}
}
