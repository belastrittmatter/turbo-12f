package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

var unsafeLaneChars = regexp.MustCompile(`[^\w-]`)

// runsLogger writes the --runs manifest FactoryBench's dashboard reads:
// runner.log dispatch/completion/card-move lines and per-lane worker logs.
type runsLogger struct {
	mu       sync.Mutex
	seq      int
	lastNext map[string]string
}

func sanitizeLane(name string) string {
	cleaned := unsafeLaneChars.ReplaceAllString(name, "-")
	cleaned = strings.Trim(cleaned, "-")
	if cleaned == "" {
		return "worker"
	}
	return cleaned
}

func issueNumberFromRun(record model.Run, taskID string) string {
	source := model.Obj(record["source"])
	ref := model.Str(source["ref"])
	if _, after, ok := strings.Cut(ref, "#"); ok && after != "" {
		return after
	}
	if after, ok := strings.CutPrefix(taskID, "gh-"); ok && after != "" {
		return after
	}
	return taskID
}

func (r *runsLogger) appendRunnerLine(runsDir string, now time.Time, text string) {
	if runsDir == "" {
		return
	}
	if err := os.MkdirAll(runsDir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(runsDir, "runner.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s\n", text)
	_ = now
}

func (r *runsLogger) dispatchStart(runsDir string, now time.Time, lane, issue string) (int, string) {
	if runsDir == "" {
		return 0, ""
	}
	safeLane := sanitizeLane(lane)
	r.mu.Lock()
	r.seq++
	pid := r.seq
	r.mu.Unlock()

	stamp := now.UTC().Format("15:04:05")
	r.appendRunnerLine(runsDir, now, fmt.Sprintf("[%s] dispatch lane=%s issue=#%s pid=%d", stamp, safeLane, issue, pid))

	workersDir := filepath.Join(runsDir, "t12-workers")
	_ = os.MkdirAll(workersDir, 0o755)
	workerLog := filepath.Join(workersDir, fmt.Sprintf("worker-%s-%d.log", safeLane, pid))
	header := fmt.Sprintf("=== dispatch lane=%s issue=#%s pid=%d at %s ===\n", safeLane, issue, pid, now.UTC().Format(time.RFC3339))
	_ = os.WriteFile(workerLog, []byte(header), 0o644)
	return pid, workerLog
}

func (r *runsLogger) dispatchEnd(runsDir string, now time.Time, pid int, workerLog, transcriptPath, status, detail string) {
	if runsDir == "" || pid == 0 {
		return
	}
	stamp := now.UTC().Format("15:04:05")
	r.appendRunnerLine(runsDir, now, fmt.Sprintf("[%s] pid=%d %s", stamp, pid, status))
	if workerLog != "" {
		f, err := os.OpenFile(workerLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			defer f.Close()
			if raw, err := os.ReadFile(transcriptPath); err == nil && len(raw) > 0 {
				_, _ = f.Write(raw)
			}
			_, _ = fmt.Fprintf(f, "=== status=%s detail=%s ===\n", status, detail)
		}
	}
}

func (r *runsLogger) observeBoard(d *Driver, rows []Row) {
	if d.RunsDir == "" {
		return
	}
	for _, row := range rows {
		if row.Unit != "" {
			continue
		}
		r.mu.Lock()
		if r.lastNext == nil {
			r.lastNext = map[string]string{}
		}
		prev, seen := r.lastNext[row.TaskID]
		changed := !seen || prev != row.Next
		if changed {
			r.lastNext[row.TaskID] = row.Next
		}
		r.mu.Unlock()
		if !changed {
			continue
		}
		record, err := d.record(row.TaskID)
		issue := issueNumberFromRun(record, row.TaskID)
		if err != nil {
			issue = strings.TrimPrefix(row.TaskID, "gh-")
		}
		r.appendRunnerLine(d.RunsDir, d.Now(), fmt.Sprintf("#%s card moved to '%s'", issue, row.Next))
	}
}
