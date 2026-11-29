package jobrun

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
)

// queueBin sits beside a fake `t12`; queueBinAlone has no `t12` next to it.
var jobBin, queueBin, queueBinAlone string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-job-e2e-")
	if err != nil {
		panic(err)
	}
	if jobBin, err = jobfix.Build(dir, "t12-job", "./cmd/t12-job"); err != nil {
		panic(err)
	}
	// t12-queue calls the `t12` next to it: here, one that only records a run.
	withT12 := filepath.Join(dir, "queue")
	if queueBin, err = jobfix.Build(withT12, "t12-queue", "./cmd/t12-queue"); err != nil {
		panic(err)
	}
	if _, err = jobfix.Build(withT12, "t12", "./tests/support/faket12"); err != nil {
		panic(err)
	}
	if queueBinAlone, err = jobfix.Build(filepath.Join(dir, "alone"), "t12-queue", "./cmd/t12-queue"); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

// job runs the built t12-job, optionally from another binary path, with extra environment
// entries and the given stdin.
type job struct {
	bin   string
	env   []string
	stdin string
	// path replaces PATH when not empty.
	path string
}

func (j job) run(t testing.TB, f *jobfix.Fix, name string) result {
	t.Helper()
	bin := j.bin
	if bin == "" {
		bin = jobBin
	}
	cmd := exec.Command(bin, "--home", f.Home, "--name", name)
	cmd.Env = append(append(os.Environ(), recordtest.Env(f.H)...), j.env...)
	if j.path != "" {
		cmd.Env = append(cmd.Env, "PATH="+j.path)
	}
	cmd.Stdin = strings.NewReader(j.stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("t12-job: %v", err)
		}
		code = exit.ExitCode()
	}
	return result{code, out.String(), errb.String()}
}

func runJob(t testing.TB, f *jobfix.Fix, name string) result { return job{}.run(t, f, name) }

func writeExe(t testing.TB, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

const finding = `{"fingerprint": "f1", "title": "t", "detail": "", "url": null}`

// adapterScript is a host adapter that writes the given JSON to its --out file, then runs extra shell.
func adapterScript(doc, extra string) string {
	return "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do [ \"$1\" = --out ] && out=\"$2\"; shift; done\n" +
		"cat > \"$out\" <<'EOF'\n" + doc + "\nEOF\n" + extra + "\n"
}

func adapterFix(t testing.TB, script string) *jobfix.Fix {
	f := jobfix.New(t, map[string]any{"jobs": []any{map[string]any{"name": "fake", "adapter": "fake"}}})
	writeExe(t, filepath.Join(f.Home, "adapters", "fake"), script)
	return f
}

// commandFix is a fixture whose one command job really runs, so it skips where no sandbox exists.
func commandFix(t testing.TB, name string, command ...string) *jobfix.Fix {
	t.Helper()
	jobfix.SkipWithoutSandbox(t)
	return jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job(name, command...)}})
}

func expectRefused(t *testing.T, f *jobfix.Fix, name string, r result) {
	t.Helper()
	if r.code != 2 || f.Exists(name, 1) {
		t.Errorf("exit %d, findings file written %v, want exit 2 and no file\nstderr: %s", r.code, f.Exists(name, 1), r.stderr)
	}
}

func TestACommandJobPrintsTheFindingsFilePathOnTheLastStdoutLine(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "check", "sh", "-c", "echo boom; exit 3")
	r := runJob(t, f, "check")
	if r.code != 1 || lastLine(r.stdout) != f.FindingsPath("check", 1) {
		t.Errorf("exit %d, stdout %q, want exit 1 and the path %s", r.code, r.stdout, f.FindingsPath("check", 1))
	}
}

func TestAnAdapterJobExits1AndRecordsTheAdapterFindingWithKindAdapter(t *testing.T) {
	t.Parallel()
	f := adapterFix(t, adapterScript(`{"findings": [`+finding+`]}`, ""))
	r := runJob(t, f, "fake")
	rec := f.Record("fake", 1)
	want := []any{map[string]any{"fingerprint": "f1", "title": "t", "detail": "", "url": nil}}
	if r.code != 1 || rec["kind"] != "adapter" || rec["job"] != "fake" || rec["commit"] != f.Tip() {
		t.Errorf("exit %d, record %v", r.code, rec)
	}
	if got, _ := json.Marshal(rec["findings"]); string(got) != mustJSON(want) {
		t.Errorf("findings %s, want %s", got, mustJSON(want))
	}
	if _, err := os.Stat(filepath.Join(f.JobDir("fake"), "adapter-out.tmp")); err == nil {
		t.Error("the adapter's output file was left behind")
	}
	entries, _ := os.ReadDir(f.JobDir("fake"))
	if len(entries) != 1 {
		t.Errorf("job dir holds %d entries, want only the findings file", len(entries))
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAnAdapterThatExits1MakesTheJobExit2AndWriteNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := adapterFix(t, adapterScript(`{"findings": [`+finding+`]}`, "exit 1"))
	expectRefused(t, f, "fake", runJob(t, f, "fake"))
}

func TestAMalformedAdapterFindingMakesTheJobExit2AndWriteNoFindingsFile(t *testing.T) {
	t.Parallel()
	list := "[" + finding + "]"
	cases := map[string][2]string{
		"no fingerprint":              {`"fingerprint": "f1", `, ""},
		"non-string fingerprint":      {`"fingerprint": "f1"`, `"fingerprint": null`},
		"empty fingerprint":           {`"fingerprint": "f1"`, `"fingerprint": ""`},
		"non-string title":            {`"title": "t"`, `"title": 5`},
		"non-string detail":           {`"detail": ""`, `"detail": 5`},
		"url neither string nor null": {`"url": null`, `"url": 5`},
		"findings not a list":         {list, "{}"},
		"finding not an object":       {finding, "5"},
		"no findings key":             {`"findings": ` + list, `"other": 1`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := strings.Replace(`{"findings": `+list+`}`, c[0], c[1], 1)
			f := adapterFix(t, adapterScript(doc, ""))
			expectRefused(t, f, "fake", runJob(t, f, "fake"))
		})
	}
}

func TestAnAdapterThatPrintsWithoutATrailingNewlineStillLeavesThePathOnTheLastStdoutLine(t *testing.T) {
	t.Parallel()
	f := adapterFix(t, adapterScript(`{"findings": [`+finding+`]}`, "printf noise"))
	r := runJob(t, f, "fake")
	if lastLine(r.stdout) != f.FindingsPath("fake", 1) || !strings.HasPrefix(r.stdout, "noise\n") {
		t.Errorf("stdout = %q", r.stdout)
	}
}

func TestAnUnknownJobNameExits2AndListsTheProfileJobNames(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("check", "true"), map[string]any{"name": "fake", "adapter": "fake"}}})
	r := runJob(t, f, "nope")
	out := r.stdout + r.stderr
	if r.code != 2 || !strings.Contains(out, "check") || !strings.Contains(out, "fake") {
		t.Errorf("exit %d, output %q", r.code, out)
	}
}

func TestAnUnknownJobNameCreatesNoJobDirectory(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("check", "true")}})
	r := runJob(t, f, "nope")
	if _, err := os.Stat(f.JobDir("nope")); r.code != 2 || err == nil {
		t.Errorf("exit %d, job dir stat error %v, want exit 2 and no directory", r.code, err)
	}
}

func TestAnAdapterGivenAsAnAbsolutePathIsNotRunAndExits2WithNoFindingsFile(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "ran")
	writeExe(t, filepath.Join(tmp, "evil"), adapterScript(`{"findings": []}`, "touch '"+marker+"'"))
	f := jobfix.New(t, map[string]any{"jobs": []any{map[string]any{"name": "fake", "adapter": filepath.Join(tmp, "evil")}}})
	r := runJob(t, f, "fake")
	expectRefused(t, f, "fake", r)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the adapter named by an absolute path was run")
	}
}

func TestAnAdapterGivenAsARelativeTraversalIsNotRunAndExits2WithNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"jobs": []any{map[string]any{"name": "fake", "adapter": "../../project/evil"}}})
	marker := filepath.Join(f.Tmp, "ran")
	writeExe(t, filepath.Join(f.Repo, "evil"), adapterScript(`{"findings": []}`, "touch '"+marker+"'"))
	if err := os.MkdirAll(filepath.Join(f.Home, "adapters"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := runJob(t, f, "fake")
	expectRefused(t, f, "fake", r)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the adapter named by a relative traversal was run")
	}
}

func TestAnAdapterValueThatIsNotAStringExits2WithNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"jobs": []any{map[string]any{"name": "fake", "adapter": 5}}})
	expectRefused(t, f, "fake", runJob(t, f, "fake"))
}

func TestAProfileJobTheProfileParserRejectsExits2RunsNothingAndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "ran")
	f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("c", "sh", "-c", "touch '"+marker+"'", "--dangerously-skip-permissions")}})
	r := runJob(t, f, "c")
	expectRefused(t, f, "c", r)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the rejected job was run")
	}
	if !strings.Contains(r.stdout+r.stderr, "permission bypass flag") {
		t.Errorf("output %q does not name the refusal", r.stdout+r.stderr)
	}
}

func TestACommandJobReadsEndOfInputFromStdinNotTheRunnersStdin(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "check", "sh", "-c", `test -z "$(cat)"`)
	r := job{stdin: "runner stdin"}.run(t, f, "check")
	if r.code != 0 || len(f.Fingerprints("check", 1)) != 0 {
		t.Errorf("exit %d, findings %v", r.code, f.Fingerprints("check", 1))
	}
}

func TestAHomeConfigTheJobCannotUseExits2NotOneAndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	setDoc := func(f *jobfix.Fix, doc string) {
		f.T.Helper()
		if _, err := f.H.DB.ExecIdem(context.Background(), `UPDATE documents SET doc = $1::jsonb WHERE kind = $2 AND key = ''`, doc, record.ConfigKind); err != nil {
			f.T.Fatal(err)
		}
	}
	cases := map[string]func(f *jobfix.Fix){
		"trunk branch missing": func(f *jobfix.Fix) {
			f.WriteConfig(map[string]any{"version": 4, "repo": f.Repo, "trunk": "no-such-branch"})
		},
		"no config": func(f *jobfix.Fix) {
			if _, err := f.H.DB.ExecIdem(context.Background(), `DELETE FROM documents WHERE kind = $1`, record.ConfigKind); err != nil {
				f.T.Fatal(err)
			}
		},
		"not a json object": func(f *jobfix.Fix) { setDoc(f, `null`) },
		"a json string":     func(f *jobfix.Fix) { setDoc(f, `"{not json"`) },
		"no repo key": func(f *jobfix.Fix) {
			f.WriteConfig(map[string]any{"version": 4, "trunk": "main"})
		},
		"repo not a string": func(f *jobfix.Fix) {
			f.WriteConfig(map[string]any{"version": 4, "repo": 5, "trunk": "main"})
		},
		"trunk not a string": func(f *jobfix.Fix) {
			f.WriteConfig(map[string]any{"version": 4, "repo": f.Repo, "trunk": 5})
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := jobfix.New(t, map[string]any{"jobs": []any{jobfix.Job("check", "true")}})
			spoil(f)
			expectRefused(t, f, "check", runJob(t, f, "check"))
		})
	}
}

// fakeDocker is a docker on PATH that logs each call (one argument per line, calls ended by
// a line of `--`) and answers `info`, `image inspect` and `run` from the environment.
const fakeDocker = `#!/bin/sh
printf '%s\n' "$@" >> "$FAKE_DOCKER_LOG"
echo -- >> "$FAKE_DOCKER_LOG"
case "$1" in
info) [ "${FAKE_DOCKER_INFO_OK:-1}" = 1 ]; exit $? ;;
image) [ "$3" != "${FAKE_DOCKER_IMAGE_MISSING:-}" ]; exit $? ;;
run) exit 0 ;;
esac
exit 1
`

// dockerFix is a profile that asks for docker with image img:1 and a bin dir holding the fake docker.
func dockerFix(t testing.TB, command ...string) (f *jobfix.Fix, env []string, log string) {
	f = jobfix.New(t, map[string]any{"sandbox_adapter": "docker", "sandbox_image": "img:1",
		"jobs": []any{jobfix.Job("check", command...)}})
	bin := filepath.Join(f.Tmp, "bin")
	writeExe(t, filepath.Join(bin, "docker"), fakeDocker)
	log = filepath.Join(f.Tmp, "docker.log")
	return f, []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "FAKE_DOCKER_LOG=" + log}, log
}

func dockerCalls(t testing.TB, log string) [][]string {
	data, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	var calls [][]string
	var cur []string
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "--" {
			calls = append(calls, cur)
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	return calls
}

func TestACommandJobRunsThroughDockerRunWithTheProfileImageAndNoNetwork(t *testing.T) {
	t.Parallel()
	f, env, log := dockerFix(t, "python3", "-c", "pass")
	r := job{env: env}.run(t, f, "check")
	var runs [][2][]string
	for _, call := range dockerCalls(t, log) {
		if call[0] == "run" {
			runs = append(runs, [2][]string{call[1:4], call[len(call)-4:]})
		}
	}
	if len(runs) != 1 || !slices.Equal(runs[0][0], []string{"--rm", "--network", "none"}) ||
		!slices.Equal(runs[0][1], []string{"img:1", "python3", "-c", "pass"}) {
		t.Errorf("docker runs = %v\nstderr: %s", runs, r.stderr)
	}
	if r.code != 0 || !f.Exists("check", 1) {
		t.Errorf("exit %d, findings file written %v, want 0 and a file", r.code, f.Exists("check", 1))
	}
}

func TestADockerProfileWithoutDockerOnPathExits2AndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"sandbox_adapter": "docker", "jobs": []any{jobfix.Job("check", "true")}})
	bin := filepath.Join(f.Tmp, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	r := job{path: bin}.run(t, f, "check")
	expectRefused(t, f, "check", r)
	if !strings.Contains(r.stderr, "Docker is unavailable") {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestAnUnknownSandboxAdapterExits2AndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	f := jobfix.New(t, map[string]any{"sandbox_adapter": "dokcer", "jobs": []any{jobfix.Job("check", "true")}})
	r := runJob(t, f, "check")
	expectRefused(t, f, "check", r)
	if !strings.Contains(r.stderr, "unknown sandbox_adapter") {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestADockerProfileWhoseDaemonIsDownExits2AndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	f, env, log := dockerFix(t, "sh", "-c", "exit 3")
	expectRefused(t, f, "check", job{env: append(env, "FAKE_DOCKER_INFO_OK=0")}.run(t, f, "check"))
	for _, call := range dockerCalls(t, log) {
		if call[0] == "run" {
			t.Error("the command was run although the daemon is down")
		}
	}
}

func TestADockerProfileWhoseImageIsAbsentExits2AndWritesNoFindingsFile(t *testing.T) {
	t.Parallel()
	f, env, log := dockerFix(t, "sh", "-c", "exit 3")
	r := job{env: append(env, "FAKE_DOCKER_IMAGE_MISSING=img:1")}.run(t, f, "check")
	expectRefused(t, f, "check", r)
	if !strings.Contains(r.stderr, "docker pull img:1") {
		t.Errorf("stderr = %q", r.stderr)
	}
	for _, call := range dockerCalls(t, log) {
		if call[0] == "run" {
			t.Error("the command was run although the image is absent")
		}
	}
}

// The multiplexer: an adapter the home does not supply runs as `t12-adapter <name> job ...`.
const muxAdapter = `#!/bin/sh
echo "$1 $2" >> "$MUX_LOG"
shift
out=
while [ $# -gt 0 ]; do [ "$1" = --out ] && out="$2"; shift; done
echo '{"findings": []}' > "$out"
`

// copyBinary puts t12-job in another folder, so the multiplexer found "next to it" can be
// chosen per test. A hard link, not a copy: a file open for writing makes a parallel
// test's exec fail with "text file busy".
func copyBinary(t testing.TB, dir string) string {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "t12-job")
	if err := os.Link(jobBin, dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

func muxFix(t testing.TB) (*jobfix.Fix, string) {
	f := jobfix.New(t, map[string]any{"jobs": []any{map[string]any{"name": "sentry", "adapter": "sentry"}}})
	return f, filepath.Join(f.Tmp, "mux.log")
}

func TestAnAdapterTheHomeDoesNotSupplyRunsThroughTheMultiplexerNextToTheJobProgram(t *testing.T) {
	t.Parallel()
	f, log := muxFix(t)
	bin := filepath.Join(f.Tmp, "install")
	exe := copyBinary(t, bin)
	writeExe(t, filepath.Join(bin, "t12-adapter"), muxAdapter)
	r := job{bin: exe, env: []string{"MUX_LOG=" + log}}.run(t, f, "sentry")
	got, _ := os.ReadFile(log)
	if r.code != 0 || string(got) != "sentry job\n" {
		t.Errorf("exit %d, multiplexer saw %q\nstderr: %s", r.code, got, r.stderr)
	}
}

func TestAnAdapterTheHomeDoesNotSupplyRunsThroughTheMultiplexerOnPathWhenNoneIsInstalledNextToTheJobProgram(t *testing.T) {
	t.Parallel()
	f, log := muxFix(t)
	exe := copyBinary(t, filepath.Join(f.Tmp, "install"))
	onPath := filepath.Join(f.Tmp, "pathbin")
	writeExe(t, filepath.Join(onPath, "t12-adapter"), muxAdapter)
	r := job{bin: exe, env: []string{"MUX_LOG=" + log, "PATH=" + onPath + ":" + os.Getenv("PATH")}}.run(t, f, "sentry")
	got, _ := os.ReadFile(log)
	if r.code != 0 || string(got) != "sentry job\n" {
		t.Errorf("exit %d, multiplexer saw %q\nstderr: %s", r.code, got, r.stderr)
	}
}

func TestAnAdapterTheHomeSuppliesRunsInsteadOfTheMultiplexer(t *testing.T) {
	t.Parallel()
	f, log := muxFix(t)
	bin := filepath.Join(f.Tmp, "install")
	exe := copyBinary(t, bin)
	writeExe(t, filepath.Join(bin, "t12-adapter"), muxAdapter)
	writeExe(t, filepath.Join(f.Home, "adapters", "sentry"), adapterScript(`{"findings": [`+finding+`]}`, ""))
	r := job{bin: exe, env: []string{"MUX_LOG=" + log}}.run(t, f, "sentry")
	if _, err := os.Stat(log); err == nil || r.code != 1 {
		t.Errorf("exit %d, multiplexer log exists %v, want the home's adapter to run (exit 1)", r.code, err == nil)
	}
}

func TestAnAdapterWithNoProgramToRunExits2(t *testing.T) {
	t.Parallel()
	f, _ := muxFix(t)
	exe := copyBinary(t, filepath.Join(f.Tmp, "install"))
	bin := filepath.Join(f.Tmp, "pathbin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	git, _ := exec.LookPath("git")
	os.Symlink(git, filepath.Join(bin, "git"))
	r := job{bin: exe, path: bin}.run(t, f, "sentry")
	expectRefused(t, f, "sentry", r)
}

func TestAPlantedSymlinkAsTheNextFindingsFileIsNotFollowed(t *testing.T) {
	t.Parallel()
	f := commandFix(t, "check", "true")
	victim := filepath.Join(f.Tmp, "victim")
	if err := os.MkdirAll(f.JobDir("check"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, f.FindingsPath("check", 1)); err != nil {
		t.Fatal(err)
	}
	r := runJob(t, f, "check")
	if _, err := os.Stat(victim); err == nil || r.code != 0 || !f.Exists("check", 2) {
		t.Errorf("exit %d, victim written %v, findings-2 written %v", r.code, err == nil, f.Exists("check", 2))
	}
}
