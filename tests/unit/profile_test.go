package unit

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

const fullProfile = `{
  "version": 3,
  "name": "ConvoRelay",
  "test_build_command": ["go", "-C", "factory", "test", "-run", "^$", "./..."],
  "build_timeout_s": 600,
  "qc_timeout_s": 900,
  "test_report": "go-json",
  "tiers": {
    "unit": {"command": ["go", "-C", "factory", "test", "./tests/unit/..."], "globs": ["factory/tests/unit/**"]},
    "e2e": {"command": ["go", "-C", "factory", "test", "./tests/e2e/..."], "globs": ["factory/tests/e2e/**"]}
  },
  "static": [{"name": "vet", "command": ["go", "-C", "factory", "vet", "./..."]}],
  "assertion_pattern": "^\\s+\\S+_test\\.go:\\d+: ",
  "failure_count_pattern": "(\\d+) failed",
  "not_red_pattern": "\\[build failed\\]|^panic:"
}`

func TestAFullProfileParses(t *testing.T) {
	t.Parallel()
	p, err := profile.Parse([]byte(fullProfile))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Static) != 1 || p.Static[0]["name"] != "vet" || len(p.Static[0]) != 2 {
		t.Errorf("static = %v", p.Static)
	}
	if got := p.Tiers["e2e"].Command; !slices.Equal(got, []string{"go", "-C", "factory", "test", "./tests/e2e/..."}) {
		t.Errorf("e2e command = %q", got)
	}
	if p.BuildTimeoutS != 600 || p.QCTimeoutS != 900 || p.TestReport != "go-json" {
		t.Errorf("settings = %d %d %q", p.BuildTimeoutS, p.QCTimeoutS, p.TestReport)
	}
}

func TestARepoWithoutAProfileGetsTheDefaults(t *testing.T) {
	t.Parallel()
	for _, text := range [][]byte{nil, []byte(`{"version": 3}`)} {
		p, err := profile.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		if p.BuildTimeoutS != 300 || p.QCTimeoutS != 1800 || p.TestReport != "text" || p.AssertionPattern != "AssertionError" || p.Tiers != nil {
			t.Errorf("defaults for %s = %+v", text, p)
		}
	}
}

func TestABadProfileIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	unit := `"unit": {"command": ["go", "test"], "globs": ["tests/unit/**"]}`
	cases := map[string]struct{ text, want string }{
		"not json":                  {`[1]`, "not a valid JSON object"},
		"unknown key":               {`{"version": 3, "gatez": []}`, "unknown keys [gatez]"},
		"the replaced test_command": {`{"version": 3, "test_command": ["pytest"]}`, "unknown keys [test_command]"},
		"python profile version":    {`{"version": 1}`, "version must be 3"},
		"a version 2 profile":       {`{"version": 2, "tiers": {"unit": {"command": ["x"], "globs": ["u/**"]}}}`, "version 2 is no longer read; set \"version\" to 3"},
		"no unit tier":              {`{"version": 3, "tiers": {"e2e": {"command": ["x"], "globs": ["e/**"]}}}`, "needs a unit tier"},
		"unknown tier":              {`{"version": 3, "tiers": {` + unit + `, "smoke": {"command": ["x"], "globs": ["s/**"]}}}`, `not "smoke"`},
		"unknown key in a tier":     {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": ["u/**"], "select_comand": ["y"]}}}`, "tiers must be"},
		"select_command refused":    {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": ["u/**"], "select_command": ["y"]}}}`, "tiers must be"},
		"map_command refused":       {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": ["u/**"], "map_command": ["y"]}}}`, "tiers must be"},
		"integration tier refused":  {`{"version": 3, "tiers": {` + unit + `, "integration": {"command": ["x"], "globs": ["i/**"]}}}`, `not "integration"`},
		"gates renamed":             {`{"version": 3, "gates": []}`, "`gates` was renamed `static`"},
		"empty argv":                {`{"version": 3, "tiers": {"unit": {"command": [], "globs": ["u/**"]}}}`, "tiers.unit.command must be a non-empty argv"},
		"blank argv entry":          {`{"version": 3, "tiers": {"unit": {"command": ["go", " "], "globs": ["u/**"]}}}`, "non-empty strings"},
		"glob leaving the repo":     {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": ["../u/**"]}}}`, "relative globs"},
		"absolute glob":             {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": ["/u/**"]}}}`, "relative globs"},
		"no globs":                  {`{"version": 3, "tiers": {"unit": {"command": ["x"], "globs": []}}}`, "relative globs"},
		"zero build timeout":        {`{"version": 3, "build_timeout_s": 0}`, "must be > 0"},
		"negative qc timeout":       {`{"version": 3, "qc_timeout_s": -1}`, "must be > 0"},
		"fractional timeout":        {`{"version": 3, "qc_timeout_s": 1.5}`, "qc_timeout_s must be an integer"},
		"unknown test report":       {`{"version": 3, "test_report": "junit"}`, "test_report must be one of"},
		"broken pattern":            {`{"version": 3, "assertion_pattern": "("}`, "assertion_pattern is not a valid regular expression"},
		"count without a group":     {`{"version": 3, "failure_count_pattern": "failed"}`, "needs a capture group"},
		"empty build command":       {`{"version": 3, "test_build_command": []}`, "test_build_command must be a non-empty argv"},
		"name with a space":         {`{"version": 3, "name": "Convo Relay"}`, "name must match"},
	}
	for name, c := range cases {
		_, err := profile.Parse([]byte(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}
