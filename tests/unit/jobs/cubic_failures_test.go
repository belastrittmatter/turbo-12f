package jobs

import "testing"

func noSinceJob() map[string]any {
	return map[string]any{"name": "cubic", "adapter": "cubic", "config": map[string]any{}}
}

// failedRun checks a run that must exit 1, write no findings and leave the record as it was.
func failedRun(t *testing.T, handle func(call) (int, string, string)) {
	t.Helper()
	home := t.TempDir()
	record(t, home, "abc")
	res := runCubic(t, &fakeRunner{handle: handle}, noSinceJob(), "def", home)
	if res.code != 1 || res.wrote || recorded(t, home) != "abc" {
		t.Fatalf("code %d, wrote findings %v, record %q", res.code, res.wrote, recorded(t, home))
	}
}

func TestNoRecordedCommitAndNoSinceExits1WithoutCallingRun(t *testing.T) {
	t.Parallel()
	f := &fakeRunner{}
	res := runCubic(t, f, noSinceJob(), "def", "")
	if res.code != 1 || len(f.calls) != 0 || res.wrote || exists(lastRecord(res.home)) {
		t.Fatalf("code %d, calls %v, wrote %v", res.code, f.calls, res.wrote)
	}
}

func TestCubicExit2Exits1WithoutOutFileOrRecordUpdate(t *testing.T) {
	t.Parallel()
	failedRun(t, func(c call) (int, string, string) {
		if c.argv[0] == "cubic" {
			return 2, `{"issues": []}`, ""
		}
		return 0, "", ""
	})
}

func TestCubicNonJSONOutputExits1WithoutOutFileOrRecordUpdate(t *testing.T) {
	t.Parallel()
	failedRun(t, func(c call) (int, string, string) {
		if c.argv[0] == "cubic" {
			return 0, "Review complete, no issues", ""
		}
		return 0, "", ""
	})
}

func TestCubicErrorFieldWithEmptyIssuesExits1WithoutOutFileOrRecordUpdate(t *testing.T) {
	t.Parallel()
	failedRun(t, func(c call) (int, string, string) {
		if c.argv[0] == "cubic" {
			return 1, `{"issues": [], "error": "Review failed"}`, ""
		}
		return 0, "", ""
	})
}
