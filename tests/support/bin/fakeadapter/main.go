// Command fakeadapter stands in for `t12-adapter` in the delivery tests: a port of FAKE_ADAPTER in
// the Python tests/test_runner_delivery.py. It is called `NAME create-pr|create-mr --home H
// --task-id T --out FILE`, logs the call and writes the delivery report the real adapters write.
//
// Environment:
//
//	FAKE_ADAPTER_LOG  file that gets one JSON line per call: adapter, argv (after the adapter
//	                  name), task_id, branch_was_pushed (a push of the run's branch is in FAKE_PUSH_LOG)
//	FAKE_PUSH_LOG     the fake git's log
//	FAKE_OUTCOME      the report's outcome (default confirmed)
//	FAKE_FAIL         adapter: exit 1 for demo-1; deliver: report a head that is not the candidate
//	GITHUB_TOKEN, GITLAB_TOKEN, BITBUCKET_TOKEN   the adapter refuses with exit 2 without its own
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var forges = map[string][2]string{
	"github":    {"create-pr", "GITHUB_TOKEN"},
	"gitlab":    {"create-mr", "GITLAB_TOKEN"},
	"bitbucket": {"create-pr", "BITBUCKET_TOKEN"},
}

func fail(code int, format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(code)
}

// readRun is the task's run record, from the database the process reaches through its environment; nil when the
// task has no run.
func readRun(h record.Home, taskID string) map[string]any {
	exists, err := model.RunExists(h, taskID)
	if err != nil {
		fail(1, "error: %v", err)
	}
	if !exists {
		return nil
	}
	run, err := model.LoadRun(h, taskID)
	if err != nil {
		fail(1, "error: %v", err)
	}
	return run
}

func main() {
	argv := os.Args[1:]
	if len(argv) < 2 {
		fail(2, "usage: t12-adapter NAME VERB ...")
	}
	name, rest := argv[0], argv[1:]
	forge, known := forges[name]
	if !known {
		fail(2, "error: unknown adapter %q", name)
	}
	opts := map[string]string{}
	for i := 1; i+1 < len(rest); i += 2 {
		opts[rest[i]] = rest[i+1]
	}
	taskID := opts["--task-id"]
	var pushed []string
	if f, err := os.Open(os.Getenv("FAKE_PUSH_LOG")); err == nil {
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			pushed = append(pushed, scan.Text())
		}
		f.Close()
	}
	client, err := db.FromEnv()
	if err != nil {
		fail(1, "error: %v", err)
	}
	home, err := record.Open(client, opts["--home"])
	if err != nil {
		fail(1, "error: %v", err)
	}
	run := readRun(home, taskID)
	branch, _ := run["branch"].(string)
	wasPushed := false
	for _, p := range pushed {
		var rec struct {
			Argv []string `json:"argv"`
		}
		if json.Unmarshal([]byte(p), &rec) == nil && slices.Contains(rec.Argv, branch) {
			wasPushed = true
		}
	}
	line, _ := json.Marshal(map[string]any{"adapter": name, "argv": rest, "task_id": taskID, "branch_was_pushed": wasPushed})
	log, err := os.OpenFile(os.Getenv("FAKE_ADAPTER_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fail(1, "error: %v", err)
	}
	log.Write(append(line, '\n'))
	log.Close()
	if rest[0] != forge[0] {
		fail(2, "error: invalid choice: %q", rest[0])
	}
	if os.Getenv(forge[1]) == "" {
		fail(2, "error: %s is not set", forge[1])
	}
	mode := os.Getenv("FAKE_FAIL")
	if mode == "adapter" && taskID == "demo-1" {
		fail(1, "error: forge unreachable")
	}
	candidate, _ := run["candidate"].(map[string]any)
	head, _ := candidate["commit"].(string)
	if mode == "deliver" && taskID == "demo-1" {
		head = strings.Repeat("0", 40)
	}
	outcome := os.Getenv("FAKE_OUTCOME")
	if outcome == "" {
		outcome = "confirmed"
	}
	report, _ := json.Marshal(map[string]any{"adapter": name, "task_id": taskID, "outcome": outcome, "head": head,
		"ref": fmt.Sprintf("https://%s.example.invalid/%s/pull/1", name, taskID), "detail": ""})
	if err := os.WriteFile(opts["--out"], report, 0o644); err != nil {
		fail(1, "error: %v", err)
	}
	fmt.Printf("%s report: %s\n", name, opts["--out"])
}
