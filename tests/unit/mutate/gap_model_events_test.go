package mutate_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// gapModelBLog writes a hand-made event log under a fresh state home and returns its path.
func gapModelBLog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runs", "t.events.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func gapModelBRun() model.Run {
	return model.Run{"task_id": "t", "phase": "tdd"}
}

func TestReadRunReportsARecordThatIsNotJSONAndNoRun(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model.RunPath(home, "t"), []byte(`{"task_id":`), 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := model.ReadRun(home, "t")
	if err == nil {
		t.Fatalf("a truncated run record was read as %v", run)
	}
	if run != nil || strings.Contains(err.Error(), "no run for task") {
		t.Errorf("got run %v, err %q; want no run and a decode error", run, err)
	}
}

func TestReadEventsReportsALogThatCannotBeReadAsAFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "log")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	events, err := model.ReadEvents(path, "t")
	if err == nil {
		t.Fatalf("a directory was read as a log: %v", events)
	}
	if events != nil || strings.Contains(err.Error(), "no event log") {
		t.Errorf("got %v, %q; want no events and the read error", events, err)
	}
}

func TestReadEventsReadsALineLongerThanTheScannersDefault(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run := gapModelBRun()
	big := strings.Repeat("x", 200<<10)
	if _, err := model.AppendEvent(home, run, "big", map[string]any{"blob": big}); err != nil {
		t.Fatal(err)
	}
	events, err := model.ReadEvents(model.EventsPath(home, "t"), "t")
	if err != nil {
		t.Fatalf("a 200 KiB event line was refused: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if blob := events[0]["detail"].(map[string]any)["blob"]; blob != big {
		t.Errorf("the blob came back as %d bytes, want %d", len(blob.(string)), len(big))
	}
}

func TestReadEventsNumbersTheBadLineFromOne(t *testing.T) {
	t.Parallel()
	_, err := model.ReadEvents(gapModelBLog(t, "garbage\n"), "t")
	if err == nil || err.Error() != "event log line 1 is not a JSON object" {
		t.Errorf("got %v, want the error for line 1", err)
	}
}

func TestReadEventsCountsBlankLinesInTheBadLineNumber(t *testing.T) {
	t.Parallel()
	_, err := model.ReadEvents(gapModelBLog(t, "{\"seq\":1}\n\n   \n[1]\n"), "t")
	if err == nil || err.Error() != "event log line 4 is not a JSON object" {
		t.Errorf("got %v, want the error for line 4", err)
	}
}

func TestReadEventsSkipsBlankLinesAndKeepsOneCharacterLinesAsErrors(t *testing.T) {
	t.Parallel()
	events, err := model.ReadEvents(gapModelBLog(t, "\n{\"seq\":1}\n\n\n{\"seq\":2}\n   \n"), "t")
	if err != nil {
		t.Fatalf("blank lines broke the log: %v", err)
	}
	if len(events) != 2 || fmt.Sprint(events[0]["seq"]) != "1" || fmt.Sprint(events[1]["seq"]) != "2" {
		t.Errorf("got %v, want the two events", events)
	}
	_, err = model.ReadEvents(gapModelBLog(t, "{\"seq\":1}\nx\n"), "t")
	if err == nil || err.Error() != "event log line 2 is not a JSON object" {
		t.Errorf("a one-character line: got %v, want the error for line 2", err)
	}
}

func TestReadEventsRefusesALineThatIsJSONNull(t *testing.T) {
	t.Parallel()
	events, err := model.ReadEvents(gapModelBLog(t, "{\"seq\":1}\nnull\n"), "t")
	if err == nil || err.Error() != "event log line 2 is not a JSON object" {
		t.Errorf("got %v and %v, want the error for line 2", events, err)
	}
}

func TestAppendEventRefusesALogItCannotRead(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := model.EventsPath(home, "t")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	event, err := model.AppendEvent(home, gapModelBRun(), "x", nil)
	if err == nil || event != nil {
		t.Fatalf("an unreadable log took an event: %v, %v", event, err)
	}
	if err.Error() != "event log line 1 is not a JSON object" {
		t.Errorf("got %q", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "garbage\n" {
		t.Errorf("the log was changed: %q", data)
	}
}

func TestAppendEventOnAnEmptyLogStartsFromTheGenesisLink(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := model.EventsPath(home, "t")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	run := gapModelBRun()
	event, err := model.AppendEvent(home, run, "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	if event["prev"] != model.GenesisPrev("t") || event["seq"] != 1 {
		t.Errorf("got prev %v seq %v, want genesis and 1", event["prev"], event["seq"])
	}
	if problems := model.VerifyChain(home, run); len(problems) != 0 {
		t.Errorf("chain: %v", problems)
	}
}

func TestAppendEventReturnsTheEventItWrote(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run := gapModelBRun()
	event, err := model.AppendEvent(home, run, "first", map[string]any{"k": "v"})
	if err != nil || event == nil {
		t.Fatalf("got %v, %v", event, err)
	}
	logged, err := model.ReadEvents(model.EventsPath(home, "t"), "t")
	if err != nil || len(logged) != 1 {
		t.Fatalf("got %v, %v", logged, err)
	}
	if event["type"] != "first" || event["hash"] != logged[0]["hash"] || event["phase"] != "tdd" {
		t.Errorf("returned %v, logged %v", event, logged[0])
	}
}

func TestAppendEventRefusesARunRecordThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run := gapModelBRun()
	run["c"] = make(chan int)
	event, err := model.AppendEvent(home, run, "x", nil)
	if err == nil || event != nil {
		t.Errorf("an unencodable run took an event: %v, %v", event, err)
	}
	if _, statErr := os.Stat(model.EventsPath(home, "t")); statErr == nil {
		t.Error("a log was created for it")
	}
}

func TestAppendEventRefusesADetailThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	event, err := model.AppendEvent(home, gapModelBRun(), "x", map[string]any{"c": make(chan int)})
	if err == nil || event != nil {
		t.Errorf("an unencodable detail was logged: %v, %v", event, err)
	}
	if _, statErr := os.Stat(model.EventsPath(home, "t")); statErr == nil {
		t.Error("a log was created for it")
	}
}

func TestAppendEventToRefusesALogWhoseDirectoryIsAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "runs")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	event, err := model.AppendEventTo(filepath.Join(blocker, "sub", "t.events.jsonl"), gapModelBRun(), "x", nil)
	if err == nil || event != nil {
		t.Errorf("got %v, %v, want an error", event, err)
	}
}

func TestAppendEventToRefusesALogItCannotOpenForAppending(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := filepath.Join(t.TempDir(), "runs")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	event, err := model.AppendEventTo(filepath.Join(dir, "t.events.jsonl"), gapModelBRun(), "x", nil)
	if err == nil || event != nil {
		t.Errorf("got %v, %v, want a permission error", event, err)
	}
}

func TestVerifyChainReportsAMissingLogAsTheOnlyProblem(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	problems := model.VerifyChain(home, gapModelBRun())
	if len(problems) != 1 || problems[0] != `no event log for task "t"` {
		t.Errorf("got %q", problems)
	}
}

func TestVerifyChainAcceptsAnIntactLog(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run := gapModelBRun()
	for _, kind := range []string{"a", "b"} {
		if _, err := model.AppendEvent(home, run, kind, nil); err != nil {
			t.Fatal(err)
		}
	}
	if problems := model.VerifyChain(home, run); len(problems) != 0 {
		t.Errorf("got %q for an intact log", problems)
	}
}

func TestWithRunLockNamesAStateHomeThatIsMissing(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "nowhere")
	ran := false
	err := model.WithRunLock(home, "t", func() error { ran = true; return nil })
	want := "no turbo-12f state home at " + home + "; run `init` first"
	if err == nil || err.Error() != want || ran {
		t.Errorf("got %v (ran=%v), want %q", err, ran, want)
	}
}

func TestWithRunLockNamesAStateHomeWhoseRunsIsAFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "runs"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran := false
	err := model.WithRunLock(home, "t", func() error { ran = true; return nil })
	want := "no turbo-12f state home at " + home + "; run `init` first"
	if err == nil || err.Error() != want || ran {
		t.Errorf("got %v (ran=%v), want %q", err, ran, want)
	}
}

func TestWithRunLockReturnsTheErrorWhenTheLockFileCannotBeOpened(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(model.LockPath(home, "t"), 0o700); err != nil {
		t.Fatal(err)
	}
	ran := false
	err := model.WithRunLock(home, "t", func() error { ran = true; return nil })
	if err == nil || ran {
		t.Errorf("got %v (ran=%v), want the open error without running fn", err, ran)
	}
	if err != nil && strings.Contains(err.Error(), "busy") {
		t.Errorf("a lock path that is a directory was reported as busy: %v", err)
	}
}
