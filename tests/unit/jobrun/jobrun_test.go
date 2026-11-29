package jobrun_test

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/jobrun"
)

func TestATimeoutThatIsNotAFinitePositiveNumberIsRefused(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"a string":              "soon",
		"NaN":                   math.NaN(),
		"infinity":              math.Inf(1),
		"zero":                  json.Number("0"),
		"zero as an int":        0,
		"negative":              json.Number("-1"),
		"a boolean":             true,
		"false":                 false,
		"10**400":               json.Number("1" + strings.Repeat("0", 400)),
		"1e999":                 json.Number("1e999"),
		"underflows to zero":    json.Number("1e-400"),
		"an object":             map[string]any{},
		"a list":                []any{json.Number("1")},
		"more than a float max": json.Number("1.8e308"),
	} {
		if d, ok := jobrun.Timeout(v); ok {
			t.Errorf("%s: Timeout accepted it as %v", name, d)
		}
	}
}

func TestATimeoutThatIsAFinitePositiveNumberIsKeptAndVeryLongOnesAreCapped(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		v    any
		want time.Duration
	}{
		"absent or null":      {nil, 0},
		"one second":          {json.Number("1"), time.Second},
		"a float":             {json.Number("1.5"), 1500 * time.Millisecond},
		"a float64":           {2.5, 2500 * time.Millisecond},
		"an int":              {3, 3 * time.Second},
		"capped at 10**6 s":   {json.Number("10000000"), 1_000_000 * time.Second},
		"the largest float":   {json.Number("1.7976931348623157e308"), 1_000_000 * time.Second},
		"shorter than a tick": {json.Number("1e-12"), 1},
	} {
		if d, ok := jobrun.Timeout(c.v); !ok || d != c.want {
			t.Errorf("%s: Timeout = %v, %v; want %v", name, d, ok, c.want)
		}
	}
}

func TestAnAdapterFindingMustCarryAFingerprintAndWellTypedFields(t *testing.T) {
	t.Parallel()
	list := `[{"fingerprint": "f1", "title": "t", "detail": "", "url": null}]`
	for name, c := range map[string][2]string{
		"no fingerprint":                  {`"fingerprint": "f1", `, ""},
		"non-string fingerprint":          {`"fingerprint": "f1"`, `"fingerprint": null`},
		"empty fingerprint":               {`"fingerprint": "f1"`, `"fingerprint": ""`},
		"numeric fingerprint":             {`"fingerprint": "f1"`, `"fingerprint": 7`},
		"non-string title":                {`"title": "t"`, `"title": 5`},
		"non-string detail":               {`"detail": ""`, `"detail": 5`},
		"url neither string nor null":     {`"url": null`, `"url": 5`},
		"findings not a list":             {list, "{}"},
		"a finding that is not an object": {list, "[5]"},
	} {
		doc := `{"findings": ` + strings.Replace(list, c[0], c[1], 1) + `}`
		if c[0] == list {
			doc = `{"findings": ` + c[1] + `}`
		}
		if _, err := jobrun.AdapterFindings([]byte(doc)); err == nil {
			t.Errorf("%s: %s was accepted", name, doc)
		}
	}
	for name, doc := range map[string]string{
		"no findings key":  `{}`,
		"not an object":    `[]`,
		"not json":         `{not json`,
		"findings is null": `{"findings": null}`,
		"empty document":   ``,
	} {
		if _, err := jobrun.AdapterFindings([]byte(doc)); err == nil {
			t.Errorf("%s: %q was accepted", name, doc)
		}
	}
}

func TestAnAdapterFindingWithOnlyAFingerprintOrAStringURLIsAccepted(t *testing.T) {
	t.Parallel()
	findings, err := jobrun.AdapterFindings([]byte(`{"findings": [{"fingerprint": "a"}, {"fingerprint": "b", "url": "https://x", "title": "t", "detail": "d", "extra": 1.50}]}`))
	if err != nil || len(findings) != 2 {
		t.Fatalf("findings %v, error %v", findings, err)
	}
	if got := findings[1].(map[string]any)["extra"].(json.Number).String(); got != "1.50" {
		t.Errorf("a number was rewritten as %s", got)
	}
}

func TestAnAdapterNameMustBeAPlainName(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"absolute path": "/tmp/evil",
		"traversal":     "../../project/evil",
		"dot dot":       "..",
		"inside a name": "a..b",
		"a subfolder":   "sub/adapter",
		"empty":         "",
		"a number":      5,
		"null":          nil,
		"a list":        []any{"github"},
		"a NUL":         "a\x00b",
	} {
		if got, ok := jobrun.AdapterName(v); ok {
			t.Errorf("%s: AdapterName accepted it as %q", name, got)
		}
	}
	for _, name := range []string{"github", "github-issues", "my_adapter.v2", ".hidden"} {
		if got, ok := jobrun.AdapterName(name); !ok || got != name {
			t.Errorf("AdapterName(%q) = %q, %v", name, got, ok)
		}
	}
}

func exe(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func lookNowhere(string) (string, error) { return "", errors.New("not found") }

func TestTheHomesOwnExecutableAdapterRunsBeforeTheMultiplexer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, install := filepath.Join(root, "home"), filepath.Join(root, "install")
	own := exe(t, filepath.Join(home, "adapters", "sentry"), 0o755)
	exe(t, filepath.Join(install, "t12-adapter"), 0o755)
	got, err := jobrun.AdapterArgv(home, "sentry", install, lookNowhere)
	if err != nil || !slices.Equal(got, []string{own}) {
		t.Errorf("AdapterArgv = %v, %v; want the home's adapter alone", got, err)
	}
}

func TestAHomeAdapterThatIsNotAnExecutableFileFallsThroughToTheMultiplexer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, install := filepath.Join(root, "home"), filepath.Join(root, "install")
	exe(t, filepath.Join(home, "adapters", "plain"), 0o644)
	if err := os.MkdirAll(filepath.Join(home, "adapters", "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := exe(t, filepath.Join(install, "t12-adapter"), 0o755)
	for _, name := range []string{"plain", "folder", "absent"} {
		got, err := jobrun.AdapterArgv(home, name, install, lookNowhere)
		if err != nil || !slices.Equal(got, []string{mux, name}) {
			t.Errorf("%s: AdapterArgv = %v, %v; want the multiplexer", name, got, err)
		}
	}
}

func TestTheMultiplexerOnPathIsTheLastResortAndNoProgramIsAnError(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	onPath := func(name string) (string, error) {
		if name != "t12-adapter" {
			t.Errorf("looked up %q on PATH", name)
		}
		return "/opt/bin/t12-adapter", nil
	}
	got, err := jobrun.AdapterArgv(root, "cubic", root, onPath)
	if err != nil || !slices.Equal(got, []string{"/opt/bin/t12-adapter", "cubic"}) {
		t.Errorf("AdapterArgv = %v, %v", got, err)
	}
	if got, err := jobrun.AdapterArgv(root, "cubic", root, lookNowhere); err == nil {
		t.Errorf("AdapterArgv found %v with no program anywhere", got)
	}
}

func TestAHomeConfigTheJobCannotUseIsRefusedWithAMessage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ data, want string }{
		"not valid json":     {"{not json", "is not valid JSON"},
		"empty":              {"", "is not valid JSON"},
		"not a json object":  {"null", "is not an object"},
		"a list":             {"[]", "is not an object"},
		"no repo key":        {`{"trunk": "main"}`, "has no repo"},
		"repo not a string":  {`{"repo": 5}`, "has no repo"},
		"repo null":          {`{"repo": null}`, "has no repo"},
		"trunk not a string": {`{"repo": "/r", "trunk": 5}`, "trunk that is not a string"},
		"trunk null":         {`{"repo": "/r", "trunk": null}`, "trunk that is not a string"},
	} {
		_, err := jobrun.ParseConfig("/h", []byte(c.data))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "/h") {
			t.Errorf("%s: error %v, want one saying %q", name, err, c.want)
		}
	}
}

func TestAHomeConfigNamesTheRepoAndDefaultsTheTrunkToMain(t *testing.T) {
	t.Parallel()
	got, err := jobrun.ParseConfig("/h", []byte(`{"version": 4, "repo": "/r"}`))
	if err != nil || got != (jobrun.Config{Repo: "/r", Trunk: "main"}) {
		t.Errorf("ParseConfig = %+v, %v", got, err)
	}
	got, err = jobrun.ParseConfig("/h", []byte(`{"repo": "/r", "trunk": "develop"}`))
	if err != nil || got.Trunk != "develop" {
		t.Errorf("ParseConfig = %+v, %v", got, err)
	}
}

func TestAJobIsFoundByNameAndTheUnknownJobMessageListsTheNames(t *testing.T) {
	t.Parallel()
	jobs := []map[string]any{{"name": "check"}, {"name": "fake"}}
	if got := jobrun.FindJob(jobs, "fake"); got == nil || got["name"] != "fake" {
		t.Errorf("FindJob = %v", got)
	}
	if got := jobrun.FindJob(jobs, "nope"); got != nil {
		t.Errorf("FindJob(nope) = %v", got)
	}
	if got := jobrun.JobNames(jobs); got != "check, fake" {
		t.Errorf("JobNames = %q", got)
	}
	if got := jobrun.JobNames(nil); got != "" {
		t.Errorf("JobNames(nil) = %q", got)
	}
}

func TestACommandFailureIsOneFindingFingerprintedWithTheJobName(t *testing.T) {
	t.Parallel()
	got := jobrun.CommandFailure("lint", "boom")
	want := map[string]any{"fingerprint": "lint:command", "title": "command failed", "detail": "boom", "url": nil}
	if len(got) != len(want) {
		t.Fatalf("CommandFailure = %v", got)
	}
	for k, v := range want {
		if gv, ok := got[k]; !ok || gv != v {
			t.Errorf("CommandFailure[%q] = %v, want %v", k, gv, v)
		}
	}
	if err := jobrun.CheckFinding(got); err != nil {
		t.Errorf("a command failure is not a valid finding: %v", err)
	}
}

func TestFindingsFilesAreNumberedFromOneAndNeverOverwritten(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	record := map[string]any{"commit": "c1", "findings": []any{}, "job": "check", "kind": "command", "at": int64(7)}
	var got []string
	for range 3 {
		path, err := jobrun.WriteFindings(dir, record)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.Base(path))
	}
	if !slices.Equal(got, []string{"findings-1.json", "findings-2.json", "findings-3.json"}) {
		t.Errorf("files = %v", got)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "findings-1.json"))
	if string(data) != `{"at":7,"commit":"c1","findings":[],"job":"check","kind":"command"}` {
		t.Errorf("record = %s", data)
	}
}

func TestTheNextFindingsFileIsTheFirstFreeNumber(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"findings-1.json", "findings-3.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path, err := jobrun.WriteFindings(dir, map[string]any{"findings": []any{}})
	if err != nil || filepath.Base(path) != "findings-2.json" {
		t.Errorf("WriteFindings = %q, %v", path, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "findings-1.json")); string(data) != "old" {
		t.Errorf("findings-1.json was overwritten: %q", data)
	}
}

func TestAFindingsFileNameTakenBySymlinkIsSkippedNotFollowed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.Symlink(victim, filepath.Join(dir, "findings-1.json")); err != nil {
		t.Fatal(err)
	}
	path, err := jobrun.WriteFindings(dir, map[string]any{"findings": []any{}})
	if err != nil || filepath.Base(path) != "findings-2.json" {
		t.Errorf("WriteFindings = %q, %v", path, err)
	}
	if _, err := os.Lstat(victim); err == nil {
		t.Error("the symlink's target was written")
	}
}

func TestAFindingsRecordKeepsAdapterNumbersAsWritten(t *testing.T) {
	t.Parallel()
	findings, err := jobrun.AdapterFindings([]byte(`{"findings": [{"fingerprint": "a", "n": 10000000000000000001}]}`))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, err := jobrun.WriteFindings(dir, map[string]any{"findings": findings})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "10000000000000000001") {
		t.Errorf("record = %s", data)
	}
}
