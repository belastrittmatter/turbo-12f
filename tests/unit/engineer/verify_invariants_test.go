package engineer_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestFeatureFilesAndFactoryGeneratedFilesDoNotCountTowardTheDiffCap(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"e2e/features/fix/CB-SC-001.feature": strings.Repeat("Scenario: x\n", 300),
		"e2e/t12/capture.ts":                 strings.Repeat("export {}\n", 300),
		"Cargo.lock":                         strings.Repeat("[[package]]\nname = \"x\"\n", 200),
		"uv.lock":                            strings.Repeat("[[package]]\nname = \"y\"\n", 200),
		"poetry.lock":                        strings.Repeat("[[package]]\nname = \"z\"\n", 200),
		"pdm.lock":                           strings.Repeat("[[package]]\nname = \"w\"\n", 200),
		"Pipfile.lock":                       strings.Repeat("{}\n", 200)}, "src/slug.test.ts"))
	in.DiffCapLines = 20
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass || res.DiffLines != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestDiffCapCountsAddedSourceLinesOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, "src/existing.ts", strings.Repeat("export const old = 1;\n", 100))
	write(t, w.Worktree, "src/old.ts", strings.Repeat("export const moved = 1;\n", 80))
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "seed files")
	w.Base = git(t, w.Worktree, "rev-parse", "HEAD")

	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		write(t, spec.Dir, "src/existing.ts", strings.Repeat("export const nextLine = 2;\n", 5))
		git(t, spec.Dir, "mv", "src/old.ts", "src/moved.ts")
		write(t, spec.Dir, "src/feature.ts", strings.Repeat("export const added = 1;\n", 10))
		write(t, spec.Dir, "src/big.test.ts", "REQUIRES src/feature.ts\n"+strings.Repeat("it('x', () => {});\n", 99))
		write(t, spec.Dir, "e2e/steps/flow.ts", strings.Repeat("export const step = 1;\n", 100))
		write(t, spec.Dir, "src/gen/api.ts", strings.Repeat("export const gen = 1;\n", 100))
		write(t, spec.Dir, "public/logo.png", "\x00\x01\x02\x03")
		write(t, spec.Dir, "src/feature.test.ts", "REQUIRES src/feature.ts\n")
		return accepted(spec, done("src/feature.test.ts"))
	})
	in.SourceGlobs = []string{"src/**", "public/**"}
	in.ExcludePaths = []string{"src/gen/**"}
	in.DiffCapLines = 20
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass || res.DiffLines != 15 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestATestThatTimesOutOnBaseIsRefusedNotTakenForAFailureThere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts"))
	in.FixAttempts = -1
	in.Exec = func(spec runner.Spec) (runner.Observation, error) {
		obs, err := w.exec(spec)
		if spec.Argv[0] == "unit" && len(spec.Argv) == 2 && strings.Contains(spec.Dir, "base-") {
			obs.ExitCode, obs.TimedOut = -1, true
		}
		return obs, err
	}
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckFailsOnBase}) || !strings.Contains(res.Findings[0].Message, "timed out") {
		t.Fatalf("%+v", res.Findings)
	}
}

func TestABaseE2ERunThatWritesNoReportShowsNoScenarioPassingOnBase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"e2e/features/fix/CB-SC-001.feature": "Feature: fix\n"}, "src/slug.test.ts"))
	in.Commands.E2E = []string{"e2e"}
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass || len(res.Findings) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestTheEngineerRunsE2EOnlyOnTheBaseWithTheScenariosCopiedIn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"e2e/features/fix/CB-SC-001.feature": "Feature: fix\n"}, "src/slug.test.ts"))
	in.Commands.E2E = []string{"e2e"}
	var mu sync.Mutex
	var runs []string
	in.Exec = func(spec runner.Spec) (runner.Observation, error) {
		if spec.Argv[0] == "e2e" {
			_, candidateCode := os.Stat(filepath.Join(spec.Dir, "src", "slug.ts"))
			_, scenario := os.Stat(filepath.Join(spec.Dir, "e2e", "features", "fix", "CB-SC-001.feature"))
			mu.Lock()
			runs = append(runs, spec.Dir)
			if candidateCode == nil || scenario != nil || spec.Dir == w.Worktree {
				t.Errorf("E2E ran in %s: candidate code present %t, scenario copied in %t", spec.Dir, candidateCode == nil, scenario == nil)
			}
			mu.Unlock()
		}
		return w.exec(spec)
	}
	if res, err := engineer.Run(in); err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	if len(runs) != 1 {
		t.Fatalf("E2E ran %d times, want once on the base", len(runs))
	}
}

func TestVerificationCheckoutsLiveUnderStateHomeAndCleanUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	evalHome, err := filepath.EvalSymlinks(w.Home.Dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := engineer.Run(w.input(session(w, map[string]string{
		"src/slug.ts":      "export const slugify = (s: string) => s.toLowerCase();\n",
		"src/slug.test.ts": slugTestNoComment,
	}, "src/slug.test.ts")))
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res.Findings)
	}
	wantPrefix := filepath.Join(evalHome, "checkouts") + string(filepath.Separator)
	if len(w.execs) == 0 {
		t.Fatal("expected verification commands to run")
	}
	for _, spec := range w.execs {
		if !strings.HasPrefix(spec.Dir, wantPrefix) {
			t.Errorf("verification checkout %q is not under state home checkouts %q", spec.Dir, wantPrefix)
		}
	}
	leftovers, err := filepath.Glob(filepath.Join(w.Home.Dir, "checkouts", "engineer-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("engineer checkout directories left behind: %v", leftovers)
	}
}

func TestMountProbeFailsFastBeforeStartingAnySession(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "docker.log")
	dockerScript := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + logPath + "'\n" +
		"case \"$1\" in\n" +
		"  info|image) exit 0 ;;\n" +
		"  run) exit 41 ;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_SANDBOX_ADAPTER", "docker")

	w := newWorld(t)
	evalHome, evalErr := filepath.EvalSymlinks(w.Home.Dir)
	if evalErr != nil {
		t.Fatal(evalErr)
	}
	in := w.input(func(omprpc.Spec) omprpc.Outcome {
		t.Fatal("session must not start when container cannot see checkout mount")
		return omprpc.Outcome{}
	})
	in.Sandbox = "docker"
	in.Image = "node:test"
	in.Exec = nil

	_, err := engineer.Run(in)
	if err == nil {
		t.Fatal("expected mount probe error, got nil")
	}
	if !strings.Contains(err.Error(), "T12_HOME") || !strings.Contains(err.Error(), filepath.Join(evalHome, "checkouts")) {
		t.Fatalf("error %q should name checkout directory under %s and T12_HOME", err.Error(), evalHome)
	}
	logData, rerr := os.ReadFile(logPath)
	if rerr != nil || !strings.Contains(string(logData), "run ") {
		t.Fatalf("expected docker run mount probe, got %q (%v)", logData, rerr)
	}
	leftovers, gerr := filepath.Glob(filepath.Join(w.Home.Dir, "checkouts", "engineer-*"))
	if gerr != nil {
		t.Fatal(gerr)
	}
	if len(leftovers) != 0 {
		t.Fatalf("engineer checkout directories left behind after probe failure: %v", leftovers)
	}
}

func TestMountProbeDetectsEmptyGhostWorktreeDepAndStopsBeforeSession(t *testing.T) {
	w := newWorld(t)
	write(t, w.Worktree, "node_modules/vitest/index.js", "export {};\n")
	evalDeps, evalErr := filepath.EvalSymlinks(filepath.Join(w.Worktree, "node_modules"))
	if evalErr != nil {
		t.Fatal(evalErr)
	}
	ghostDeps := t.TempDir()

	dir := t.TempDir()
	dockerScript := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  info|image) exit 0 ;;\n" +
		"esac\n" +
		"if [ \"$1\" != run ]; then exit 0; fi\n" +
		"n=$#\n" +
		"i=0\n" +
		"skip=0\n" +
		"found=0\n" +
		"while [ \"$i\" -lt \"$n\" ]; do\n" +
		"  arg=$1; shift\n" +
		"  i=$((i + 1))\n" +
		"  if [ \"$skip\" = 1 ]; then skip=0; continue; fi\n" +
		"  case \"$arg\" in\n" +
		"    run|--rm|-i) continue ;;\n" +
		"    -e|-v|-w|--name|--cap-drop|--security-opt|--pids-limit|--user|--network) skip=1; continue ;;\n" +
		"  esac\n" +
		"  if [ \"$found\" = 0 ]; then found=1; continue; fi\n" +
		"  case \"$arg\" in\n" +
		"    '" + evalDeps + "'*) arg='" + ghostDeps + "'\"${arg#'" + evalDeps + "'}\" ;;\n" +
		"  esac\n" +
		"  set -- \"$@\" \"$arg\"\n" +
		"done\n" +
		"exec \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_SANDBOX_ADAPTER", "docker")

	in := w.input(func(omprpc.Spec) omprpc.Outcome {
		t.Fatal("session must not start when container sees an empty ghost dependency mount")
		return omprpc.Outcome{}
	})
	in.Sandbox = "docker"
	in.Image = "node:test"
	in.Exec = nil

	_, err := engineer.Run(in)
	if err == nil {
		t.Fatal("expected mount probe error for empty ghost mount, got nil")
	}
	if !strings.Contains(err.Error(), "mounted read-only") || !strings.Contains(err.Error(), w.Worktree) {
		t.Fatalf("error %q should name mounted read-only path and worktree %s", err.Error(), w.Worktree)
	}
	leftovers, gerr := filepath.Glob(filepath.Join(w.Home.Dir, "checkouts", "engineer-*"))
	if gerr != nil {
		t.Fatal(gerr)
	}
	if len(leftovers) != 0 {
		t.Fatalf("engineer checkout directories left behind after ghost dep failure: %v", leftovers)
	}
}

func TestMountProbeSurfacesDockerStderrOnUnexpectedExit(t *testing.T) {
	dir := t.TempDir()
	dockerScript := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  info|image) exit 0 ;;\n" +
		"  run) echo 'daemon denied socket' >&2; exit 125 ;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(dockerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_SANDBOX_ADAPTER", "docker")

	w := newWorld(t)
	in := w.input(func(omprpc.Spec) omprpc.Outcome {
		t.Fatal("session must not start on docker daemon failure")
		return omprpc.Outcome{}
	})
	in.Sandbox = "docker"
	in.Image = "node:test"
	in.Exec = nil

	_, err := engineer.Run(in)
	if err == nil {
		t.Fatal("expected mount probe error, got nil")
	}
	if !strings.Contains(err.Error(), "exit 125") || !strings.Contains(err.Error(), "daemon denied socket") || strings.Contains(err.Error(), "T12_HOME") {
		t.Fatalf("unexpected error %q: want exit 125 and daemon stderr without T12_HOME blame", err.Error())
	}
	leftovers, gerr := filepath.Glob(filepath.Join(w.Home.Dir, "checkouts", "engineer-*"))
	if gerr != nil {
		t.Fatal(gerr)
	}
	if len(leftovers) != 0 {
		t.Fatalf("engineer checkout directories left behind: %v", leftovers)
	}
}

func TestPrepareCleansUpWhenInstructionsOrProjectFail(t *testing.T) {
	t.Parallel()
	w1 := newWorld(t)
	in1 := w1.input(func(omprpc.Spec) omprpc.Outcome {
		t.Fatal("session must not start when prepare validation fails")
		return omprpc.Outcome{}
	})
	in1.BaseCommit = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	if _, err := engineer.Run(in1); err == nil {
		t.Fatal("expected prepare error, got nil")
	}

	w2 := newWorld(t)
	in2 := w2.input(func(omprpc.Spec) omprpc.Outcome {
		t.Fatal("session must not start when dependency is missing")
		return omprpc.Outcome{}
	})
	in2.Deps = []string{"missing_deps"}
	if _, err := engineer.Run(in2); err == nil {
		t.Fatal("expected missing dependency error, got nil")
	}

	for _, homeDir := range []string{w1.Home.Dir, w2.Home.Dir} {
		leftovers, err := filepath.Glob(filepath.Join(homeDir, "checkouts", "engineer-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(leftovers) != 0 {
			t.Fatalf("engineer checkout directories leaked under %s: %v", homeDir, leftovers)
		}
	}
}
