// Command faket12 stands in for `t12 prepare` in the t12-queue tests: it records a run for
// the task the way the real prepare would leave it, in the database DATABASE_URL names (id, phase `prepared`, base `main`,
// touches normalized or null), and refuses a task whose file says "refuse": true.
//
//	faket12 prepare --home H --task FILE
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func main() {
	if len(os.Args) != 6 || os.Args[1] != "prepare" || os.Args[2] != "--home" || os.Args[4] != "--task" {
		fmt.Fprintln(os.Stderr, "faket12: usage: prepare --home H --task FILE")
		os.Exit(2)
	}
	home, taskFile := os.Args[3], os.Args[5]
	data, err := os.ReadFile(taskFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var task map[string]any
	if err := json.Unmarshal(data, &task); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	id, _ := task["id"].(string)
	if refuse, _ := task["refuse"].(bool); refuse {
		fmt.Fprintf(os.Stderr, "  prepare refused %s  \n", id)
		os.Exit(1)
	}
	run := map[string]any{"version": 4, "task_id": id, "phase": "prepared", "base": "main", "candidate": nil, "touches": nil}
	if list, ok := task["touches"].([]any); ok {
		seen := map[string]bool{}
		for _, t := range list {
			seen[filepath.Clean(t.(string))] = true
		}
		touches := []string{}
		for t := range seen {
			touches = append(touches, t)
		}
		slices.Sort(touches)
		run["touches"] = touches
	}
	client, err := schema.Open(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	h, err := record.Open(client, home)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := model.SaveRun(h, run); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("prepared", id)
}
