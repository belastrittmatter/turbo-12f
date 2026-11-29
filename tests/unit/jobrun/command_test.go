package jobrun

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/jobrun"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
)

// runJob runs t12-job in this process against the fixture's real repo and home.
func runJob(f *jobfix.Fix, name string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env := common.OSEnv()
	env.Stdout, env.Stderr = &out, &errb
	env.Open = f.Open
	code = jobrun.Main([]string{"--home", f.Home, "--name", name}, env)
	return code, out.String(), errb.String()
}

// commandFix is a fixture whose command job really runs, so it skips where no sandbox exists.
func commandFix(t testing.TB, command ...string) *jobfix.Fix {
	jobfix.SkipWithoutSandbox(t)
	return jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("check", command...)}})
}

func expect(t *testing.T, what string, got, want any) {
	t.Helper()
	if !equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func equal(a, b any) bool {
	if as, ok := a.([]string); ok {
		bs, _ := b.([]string)
		return slices.Equal(as, bs)
	}
	return a == b
}

func TestACommandThatExitsZeroWritesAnEmptyFindingsFile(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "true")
	code, _, stderr := runJob(f, "check")
	expect(t, "exit code "+stderr, code, 0)
	findings, _ := f.Record("check", 1)["findings"].([]any)
	if findings == nil || len(findings) != 0 {
		t.Errorf("findings = %v, want an empty list", f.Record("check", 1)["findings"])
	}
}

func TestTheFindingsFileRecordsTheTrunkTipAsCommit(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "true")
	runJob(f, "check")
	expect(t, "commit", f.Record("check", 1)["commit"], f.Tip())
}

func TestASecondRunWritesFindings2AndKeepsFindings1(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "true")
	runJob(f, "check")
	code, _, _ := runJob(f, "check")
	entries, _ := os.ReadDir(f.JobDir("check"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	expect(t, "exit code", code, 0)
	expect(t, "job dir", names, []string{"findings-1.json", "findings-2.json"})
}

func TestAFailingCommandExits1WithOneCheckCommandFinding(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", "echo boom; exit 3")
	code, _, _ := runJob(f, "check")
	expect(t, "exit code", code, 1)
	expect(t, "fingerprints", f.Fingerprints("check", 1), []string{"check:command"})
}

func TestTheFailingCommandFindingDetailContainsTheCommandOutput(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", "echo boom; echo oops >&2; exit 3")
	runJob(f, "check")
	detail := strings.Join(f.Details("check", 1), "")
	if !strings.Contains(detail, "boom") || !strings.Contains(detail, "oops") {
		t.Errorf("detail = %q, want stdout and stderr", detail)
	}
}

func TestACommandThatCannotBeStartedExits1WithOneCheckCommandFinding(t *testing.T) {
	t.Parallel()
	if adapter, _, _ := sandbox.ResolveAdapter(sandbox.OSHost, "", ""); adapter == "docker" {
		t.Skip("legacy t12-job test assumes host/landlock exec, not docker (retired in G1)")
	}
	f := commandFix(t, "/nonexistent/t12-no-such-command")
	code, _, _ := runJob(f, "check")
	expect(t, "exit code", code, 1)
	expect(t, "fingerprints", f.Fingerprints("check", 1), []string{"check:command"})
	if detail := strings.Join(f.Details("check", 1), ""); !strings.Contains(detail, "command could not be run") {
		t.Errorf("detail = %q", detail)
	}
}

func TestAFailingCommandWithNonUTF8OutputStillWritesOneCheckCommandFinding(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", `printf 'bad\377\376'; exit 3`)
	code, _, _ := runJob(f, "check")
	expect(t, "exit code", code, 1)
	expect(t, "fingerprints", f.Fingerprints("check", 1), []string{"check:command"})
}

func TestACommandJobDoesNotSeeTheFactorysForbiddenEnvironment(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "secret123")
	t.Setenv("T12_PLAIN_HOST_VARIABLE", "visible456")
	f := commandFix(t, "sh", "-c", `echo "[$GITHUB_TOKEN][$T12_PLAIN_HOST_VARIABLE]"; exit 1`)
	code, _, _ := runJob(f, "check")
	details := f.Details("check", 1)
	expect(t, "exit code", code, 1)
	expect(t, "findings", len(details), 1)
	// Secrets are stripped, and so is every host variable the job did not ask for.
	expect(t, "detail", strings.Join(details, ""), "[][]\n")
}

func TestACommandJobKeepsPathAndLang(t *testing.T) {
	if adapter, _, _ := sandbox.ResolveAdapter(sandbox.OSHost, "", ""); adapter == "docker" {
		t.Skip("legacy t12-job test assumes host/landlock exec, not docker (retired in G1)")
	}
	t.Setenv("LANG", "C.UTF-8")
	f := commandFix(t, "sh", "-c", `echo "$LANG"; command -v sh; exit 1`)
	runJob(f, "check")
	detail := strings.Join(f.Details("check", 1), "")
	if !strings.HasPrefix(detail, "C.UTF-8\n") || !strings.Contains(detail, "sh") {
		t.Errorf("detail = %q, want LANG and a PATH that finds sh", detail)
	}
}

func TestACommandJobRunsOnTheTrunkTipWhateverTheRepoHasCheckedOut(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "test", "-f", "ok")
	f.WriteRepo("ok", "ok")
	f.Git("add", "ok")
	f.Git("commit", "-qm", "add ok")
	f.Git("checkout", "-q", "--detach", "main~1")
	tip := f.Git("rev-parse", "main")
	code, _, _ := runJob(f, "check")
	expect(t, "exit code", code, 0)
	expect(t, "commit", f.Record("check", 1)["commit"], tip)
}

func TestAFailingCommandJobRecordsItsNameAndKindCommand(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", "exit 3")
	runJob(f, "check")
	rec := f.Record("check", 1)
	expect(t, "job", rec["job"], "check")
	expect(t, "kind", rec["kind"], "command")
}

func TestAFailingCommandJobRecordsAtAsEpochSecondsNearNow(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", "exit 3")
	before := time.Now().Unix()
	runJob(f, "check")
	after := time.Now().Unix()
	at, _ := f.Record("check", 1)["at"].(float64)
	if at < float64(before-5) || at > float64(after+5) {
		t.Errorf("at = %v, want epoch seconds in [%d, %d]", at, before, after)
	}
}

func TestAFailingCommandFindingHasAStringTitleAndANullURL(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "sh", "-c", "exit 3")
	runJob(f, "check")
	finding := f.Record("check", 1)["findings"].([]any)[0].(map[string]any)
	if _, ok := finding["title"].(string); !ok {
		t.Errorf("title = %v, want a string", finding["title"])
	}
	if v, present := finding["url"]; !present || v != nil {
		t.Errorf("url = %v (present %v), want null", v, present)
	}
}

func TestAFailingCommandJobNamedLintReportsALintCommandFingerprint(t *testing.T) {
	t.Parallel()
	jobfix.SkipWithoutSandbox(t)
	f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("lint", "sh", "-c", "exit 3")}})
	code, _, _ := runJob(f, "lint")
	expect(t, "exit code", code, 1)
	expect(t, "fingerprints", f.Fingerprints("lint", 1), []string{"lint:command"})
}

func TestACommandJobCannotReadCredentialFilesFromTheOperatorsHome(t *testing.T) {
	realHome := filepath.Join(t.TempDir(), "operator")
	if err := os.MkdirAll(filepath.Join(realHome, ".config", "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realHome, ".config", "gh", "hosts.yml"), []byte("oauth_token: ghp_SECRET123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", realHome)
	f := commandFix(t, "sh", "-c", `cat "$HOME/.config/gh/hosts.yml"; exit 1`)
	code, _, _ := runJob(f, "check")
	details := f.Details("check", 1)
	expect(t, "exit code", code, 1)
	expect(t, "findings", len(details), 1)
	if strings.Contains(strings.Join(details, ""), "ghp_SECRET123") {
		t.Errorf("the command read the operator's credentials: %q", details)
	}
}

func TestACommandJobCannotReadAFileOutsideItsCheckoutWhereTheCageIsAvailable(t *testing.T) {
	if !sandbox.LandlockAvailable() {
		t.Skip("no landlock cage on this kernel")
	}
	secret := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(secret, []byte("CAGE-ESCAPE-4711\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := commandFix(t, "sh", "-c", "cat '"+secret+"'; exit 1")
	code, _, _ := runJob(f, "check")
	details := f.Details("check", 1)
	expect(t, "exit code", code, 1)
	expect(t, "findings", len(details), 1)
	if strings.Contains(strings.Join(details, ""), "CAGE-ESCAPE-4711") {
		t.Errorf("the command escaped its cage: %q", details)
	}
}

func TestACommandJobSeesATrackedFileThatGitattributesMarksExportIgnore(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "test", "-f", "ok")
	f.WriteRepo("ok", "ok")
	f.WriteRepo(".gitattributes", "ok export-ignore\n")
	f.Git("add", "ok", ".gitattributes")
	f.Git("commit", "-qm", "add ok")
	code, _, stderr := runJob(f, "check")
	expect(t, "exit code "+stderr, code, 0)
	expect(t, "findings", len(f.Fingerprints("check", 1)), 0)
}

func TestATrunkCheckoutThatGitCannotMakeExits2WithNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "true")
	f.WriteRepo(".gitattributes", "* filter=broken\n")
	for _, args := range [][]string{{"config", "filter.broken.clean", "cat"}, {"config", "filter.broken.smudge", "false"},
		{"config", "filter.broken.required", "true"}, {"add", ".gitattributes"}, {"commit", "-qm", "add broken filter"}} {
		f.Git(args...)
	}
	code, _, stderr := runJob(f, "check")
	expect(t, "exit code", code, 2)
	expect(t, "findings file written", f.Exists("check", 1), false)
	if !strings.Contains(stderr, "cannot check out trunk tip") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestACommandWithAVeryLongTimeoutSRunsNormallyAndWritesAnEmptyFindingsFile(t *testing.T) {
	t.Parallel()
	job := jobfix.Job("check", "true")
	job["timeout_s"] = 10000000
	jobfix.SkipWithoutSandbox(t)
	f := jobfix.New(t, map[string]any{"jobs": []any{job}})
	code, _, stderr := runJob(f, "check")
	expect(t, "exit code "+stderr, code, 0)
	expect(t, "findings", len(f.Fingerprints("check", 1)), 0)
}

type noKernel struct{}

func (noKernel) Getenv(string) string { return "" }

func (noKernel) GOOS() string { return "linux" }

func (noKernel) MacOSMajor() (int, error) { return 0, nil }

func (noKernel) LandlockAvailable() bool { return false }

func (noKernel) DockerAvailable() bool { return false }

func (noKernel) DockerImagePresent(string) bool { return false }

func TestALandlockProfileOnAHostWithoutLandlockExits2AndWritesNoFindingsFile(t *testing.T) {
	// Not parallel: it swaps the package's view of the host.
	old := jobrun.Host
	jobrun.Host = noKernel{}
	t.Cleanup(func() { jobrun.Host = old })
	for _, adapter := range []string{"landlock", "auto"} {
		f := jobfix.New(t, map[string]any{"sandbox_adapter": adapter, "jobs": []any{jobfix.Job("check", "true")}})
		code, _, stderr := runJob(f, "check")
		expect(t, adapter+" exit code", code, 2)
		expect(t, adapter+" findings file written", f.Exists("check", 1), false)
		if adapter == "auto" && !strings.Contains(stderr, "no sandbox available on this host") {
			t.Errorf("stderr = %q", stderr)
		}
	}
}

func TestATimeoutSThatIsNotAFinitePositiveFloatExits2WithNoFindingsFile(t *testing.T) {
	t.Parallel()
	// Written by hand, not marshaled: Python's json.dump wrote NaN and Infinity, which no Go encoder will.
	for name, timeout := range map[string]string{
		"a string": `"soon"`, "NaN": `NaN`, "infinity": `Infinity`, "zero": `0`, "negative": `-3`,
		"a boolean": `true`, "10**400": "1" + strings.Repeat("0", 400), "1e400": `1e400`, "tiny": `1e-400`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("check", "true")}}) // exits 2 before any sandbox is needed
			f.WriteRepo(".t12/project.json", `{"version": 3, "jobs": [{"name": "check", "timeout_s": `+timeout+`, "command": ["true"]}]}`)
			f.Git("commit", "-qam", "bad timeout")
			code, _, stderr := runJob(f, "check")
			if code != 2 || f.Exists("check", 1) {
				t.Errorf("exit %d, findings file written %v, want exit 2 and no file\nstderr: %s", code, f.Exists("check", 1), stderr)
			}
		})
	}
}
