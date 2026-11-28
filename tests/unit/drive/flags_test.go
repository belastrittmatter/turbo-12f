package drive_test

import (
	"errors"
	"flag"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

// The "start nothing" half of Python's test (no omp session, no call) is an end-to-end property:
// Parse fails before Main takes the lock or starts anything; the e2e tier checks the built binary.
func TestMalformedOrDuplicateFlagsAreUsageErrorsNamingTheFlag(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args    []string
		message string
	}{
		{[]string{"--role-model", "reviewer"}, "--role-model 'reviewer': expected ROLE=VALUE"},
		{[]string{"--role-model", "=big/opus"}, "expected ROLE=VALUE"},
		{[]string{"--role-model", "reviewer="}, "expected ROLE=VALUE"},
		{[]string{"--role-model", "reviewer=a", "--role-model", "reviewer=b"}, "role 'reviewer' given more than once"},
		{[]string{"--role-thinking", "reviewer=genius"}, "'genius' is not one of off, minimal"},
		{[]string{"--role-thinking", "reviewer"}, "--role-thinking 'reviewer': expected ROLE=VALUE"},
		{[]string{"--role-thinking", "reviewer=low", "--role-thinking", "reviewer=high"},
			"--role-thinking: role 'reviewer' given more than once"},
		{[]string{"--lane-cap", "0"}, "--lane-cap must be at least 1 and --backoff-max at least --backoff-base"},
		{[]string{"--backoff-base", "-1"}, "which cannot be negative"},
		{[]string{"--backoff-base", "10", "--backoff-max", "5"}, "--backoff-max at least --backoff-base"},
		{[]string{"--omp-max-cost", "lots"}, "argument --omp-max-cost: invalid float value: 'lots'"},
		{[]string{"--omp-max-cost", "0"}, "argument --omp-max-cost: must be greater than 0: '0'"},
		{[]string{"--omp-max-cost", "-1"}, "argument --omp-max-cost: must be greater than 0: '-1'"},
		{[]string{"--omp-max-cost", "NaN"}, "argument --omp-max-cost: must be greater than 0: 'NaN'"},
		{[]string{"--max", "many"}, "max"},
		{[]string{"--nonsense"}, "nonsense"},
		{[]string{"stray"}, "unrecognized arguments: stray"},
		{[]string{"--omp-cmd", "omp 'unclosed"}, "--omp-cmd: No closing quotation"},
		{[]string{"--agy-cmd", "agy 'unclosed"}, "--agy-cmd: No closing quotation"},
		{[]string{"--harness", "mystery"}, "--harness 'mystery': 'mystery' is not one of omp, agy"},
		{[]string{"--harness", "agy", "--omp-max-cost", "1.5"}, "--omp-max-cost is not supported with --harness agy"},
		{[]string{"--model", "a", "--omp-model", "b"}, "conflicting --model and --omp-model"},
		{[]string{"--notify-cmd", "say \\"}, "--notify-cmd: No escaped character"},
	}
	for _, c := range cases {
		_, err := drive.Parse(append([]string{"--home", "/h"}, c.args...))
		var usage *drive.UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), c.message) {
			t.Errorf("Parse(%v) = %v, want a usage error containing %q", c.args, err, c.message)
		}
	}
	if _, err := drive.Parse(nil); err == nil || !strings.Contains(err.Error(), "--home") {
		t.Errorf("Parse() without --home = %v", err)
	}
	if _, err := drive.Parse([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("Parse(-h) = %v", err)
	}
}

func TestTheCommandLineIsReadAsPythonsRunnerReadsIt(t *testing.T) {
	t.Parallel()
	cfg, err := drive.Parse([]string{"--home", "state", "--omp-cmd", "bunx 'omp x'", "--omp-profile", "p", "--omp-model", "base/m",
		"--role-model", "reviewer=big/opus", "--role-model", "red=r/m", "--role-thinking", "reviewer=xhigh",
		"--omp-max-cost", "2.5", "--skills-cache", "cache", "--queue", "q", "--max", "3", "--lane-cap", "2",
		"--backoff-base", "1.5", "--backoff-max", "9", "--notify-cmd", "notify -x"})
	if err != nil {
		t.Fatal(err)
	}
	abs := func(p string) string { a, _ := filepath.Abs(p); return a }
	if cfg.Home != abs("state") || cfg.Queue != abs("q") || cfg.Omp.SkillsCache != abs("cache") {
		t.Errorf("paths are not absolute: %q %q %q", cfg.Home, cfg.Queue, cfg.Omp.SkillsCache)
	}
	if !reflect.DeepEqual(cfg.Omp.Cmd, []string{"bunx", "omp x"}) || !reflect.DeepEqual(cfg.NotifyCmd, []string{"notify", "-x"}) {
		t.Errorf("commands: %q %q", cfg.Omp.Cmd, cfg.NotifyCmd)
	}
	o := cfg.Omp
	if o.Profile != "p" || o.Model != "base/m" || o.MaxCost == nil || *o.MaxCost != 2.5 ||
		!reflect.DeepEqual(o.RoleModels, map[string]string{"reviewer": "big/opus", "red": "r/m"}) ||
		!reflect.DeepEqual(o.RoleThinking, map[string]string{"reviewer": "xhigh"}) {
		t.Errorf("omp config: %+v", o)
	}
	if cfg.MaxActive != 3 || cfg.LaneCap != 2 || cfg.BackoffBase != 1.5 || cfg.BackoffMax != 9 {
		t.Errorf("limits: %+v", cfg)
	}
	if got := o.ModelFor("red"); got != "r/m" {
		t.Errorf("ModelFor(red) = %q", got)
	}
	if got := o.ModelFor("green"); got != "base/m" {
		t.Errorf("ModelFor(green) = %q", got)
	}
	if got := o.ThinkingFor("green"); got != "" {
		t.Errorf("ThinkingFor(green) = %q", got)
	}
}

func TestTheDefaultsAreOmpAnd30To600SecondsBackoffAndSkillsUnderTheHome(t *testing.T) {
	t.Parallel()
	cfg, err := drive.Parse([]string{"--home", "/h"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Harness != "omp" || !reflect.DeepEqual(cfg.AgyCmd, []string{"agy"}) || cfg.RunsDir != "" ||
		!reflect.DeepEqual(cfg.Omp.Cmd, []string{"omp"}) || cfg.Omp.Profile != "t12-worker" || cfg.Omp.Model != "" ||
		cfg.Omp.MaxCost != nil || cfg.Omp.SkillsCache != "/h/skills" || cfg.Queue != "" || cfg.MaxActive != 1 ||
		cfg.LaneCap != 4 || cfg.BackoffBase != 30 || cfg.BackoffMax != 600 || cfg.NotifyCmd != nil {
		t.Errorf("defaults: %+v", cfg)
	}
	agyCfg, err := drive.Parse([]string{"--home", "/h", "--harness", "agy", "--agy-cmd", "/opt/bin/agy",
		"--model", "gemini-4-carbon-medium", "--runs", "runs-out"})
	if err != nil {
		t.Fatal(err)
	}
	absRuns, _ := filepath.Abs("runs-out")
	if agyCfg.Harness != "agy" || !reflect.DeepEqual(agyCfg.AgyCmd, []string{"/opt/bin/agy"}) ||
		agyCfg.Omp.ModelFor("engineer") != "gemini-4-carbon-medium" || agyCfg.RunsDir != absRuns {
		t.Errorf("agy config: %+v", agyCfg)
	}
	if got := agyCfg.Settings(); !reflect.DeepEqual(got, []string{"models:gemini-4-carbon-medium"}) {
		t.Errorf("agy Settings() = %v, want [models:gemini-4-carbon-medium] (no omp profile)", got)
	}
}

func TestShlexSplitReadsQuotesAndEscapesLikePython(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		``:                      nil,
		`  a   b `:              {"a", "b"},
		`a 'b c' "d e"`:         {"a", "b c", "d e"},
		`a\ b`:                  {"a b"},
		`"a\"b" 'c\d'`:          {`a"b`, `c\d`},
		`"a\nb"`:                {`a\nb`},
		`x'y'"z"`:               {"xyz"},
		`'' a`:                  {"", "a"},
		"a\tb\nc":               {"a", "b", "c"},
		`python3 -c 'print(1)'`: {"python3", "-c", "print(1)"},
	}
	for line, want := range cases {
		got, err := drive.Split(line)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Split(%q) = %q, %v, want %q", line, got, err, want)
		}
	}
	for _, line := range []string{`'a`, `"a`, `a\`} {
		if got, err := drive.Split(line); err == nil {
			t.Errorf("Split(%q) = %q, want an error", line, got)
		}
	}
}

func TestShlexQuoteAndJoinMatchPython(t *testing.T) {
	t.Parallel()
	cases := map[string]string{"": "''", "abc": "abc", "a-b_c/d.e:f=g,h@i%j+k": "a-b_c/d.e:f=g,h@i%j+k",
		"a b": "'a b'", "it's": `'it'"'"'s'`, "$x": "'$x'", "é": "'é'"}
	for in, want := range cases {
		if got := drive.Quote(in); got != want {
			t.Errorf("Quote(%q) = %q, want %q", in, got, want)
		}
	}
	if got := drive.Join([]string{"git", "push", "origin", "task/x y"}); got != "git push origin 'task/x y'" {
		t.Errorf("Join = %q", got)
	}
}
