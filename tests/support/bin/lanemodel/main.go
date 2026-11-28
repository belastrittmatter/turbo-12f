// Command lanemodel is the delegate of the fake omp for the lane tests: a port of MODEL in the Python
// tests/test_runner.py. The analyzer cuts the work into two units, U1 owning a.go and U2 owning
// b.go; each lane's red writes its own test, its green its own file. Every session sleeps
// FAKE_LANE_SLEEP seconds (default 0.6), so two lanes that run at the same time overlap, and logs
// one record to FAKE_LANE_LOG: role, unit, start, end (seconds), cwd and whether the working
// directory holds anything of the other lane.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const marker = "--- context (JSON) ---"

func die(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func say(tool string, args map[string]any) {
	out, _ := json.Marshal(map[string]any{"tool": tool, "args": args})
	fmt.Println(string(out))
}

func write(path, text string) {
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		die("lane model: %v", err)
	}
}

func seconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func main() {
	raw, _ := io.ReadAll(os.Stdin)
	prompt := string(raw)
	role := os.Getenv("T12_ROLE")
	context := map[string]any{}
	if i := strings.LastIndex(prompt, marker+"\n"); i >= 0 {
		if err := json.Unmarshal([]byte(prompt[i+len(marker)+1:]), &context); err != nil {
			die("lane model: the context is not JSON: %v", err)
		}
	}
	unit, _ := context["unit"].(string)
	name := map[string]string{"U1": "a", "U2": "b"}[unit]
	other := map[string]string{"a": "b", "b": "a"}[name]
	start := time.Now()
	pause := 0.6
	if s := os.Getenv("FAKE_LANE_SLEEP"); s != "" {
		pause, _ = strconv.ParseFloat(s, 64)
	}
	time.Sleep(time.Duration(pause * float64(time.Second)))

	record := func() {
		cwd, _ := os.Getwd()
		sees := false
		if other != "" {
			if _, err := os.Stat(other + "_test.go"); err == nil {
				sees = true
			} else if text, err := os.ReadFile(other + ".go"); err == nil && strings.Contains(string(text), "return 1") {
				sees = true
			}
		}
		line, _ := json.Marshal(map[string]any{"role": role, "unit": nilIfEmpty(unit), "start": seconds(start),
			"end": seconds(time.Now()), "cwd": cwd, "sees_other": sees})
		log, err := os.OpenFile(os.Getenv("FAKE_LANE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			die("lane model: %v", err)
		}
		defer log.Close()
		if _, err := log.Write(append(line, '\n')); err != nil {
			die("lane model: %v", err)
		}
	}

	switch role {
	case "analyzer":
		units, items := []any{}, []any{}
		for i, n := range []string{"a", "b"} {
			units = append(units, map[string]any{"id": fmt.Sprintf("U%d", i+1), "owns": []any{n + ".go"},
				"tests": []any{n + "_test.go"}, "after": []any{}, "needed": "owns its own file"})
			items = append(items, map[string]any{"text": "F" + n + " returns 1", "kind": "behavior", "source": "criterion",
				"needed": "a constant", "criteria": []any{i}, "tier": "unit", "unit": fmt.Sprintf("U%d", i+1)})
		}
		record()
		say("test_list_ready", map[string]any{"units": units, "items": items, "gaps": []any{}, "directives": []any{}})
	case "red":
		item, _ := context["current_item"].(map[string]any)
		record()
		if item == nil {
			say("no_cheat_left", map[string]any{"reason": "every case is covered"})
			return
		}
		file := name + "_test.go"
		body := fmt.Sprintf("package toy\n\nimport \"testing\"\n\nfunc TestF%[1]s(t *testing.T) {\n\tgot := F%[1]s()\n"+
			"\tif got != 1 {\n\t\tt.Errorf(\"F%[1]s() = %%d, want 1\", got)\n\t}\n}\n", name)
		write(file, body)
		say("red_test_ready", map[string]any{"item_id": item["id"], "test_file": file, "test_name": "TestF" + name,
			"last_assertion_line": 8, "defeats": "a constant zero", "add_items": []any{}})
	case "green":
		write(name+".go", fmt.Sprintf("package toy\n\nfunc F%s() int {\n\treturn 1\n}\n", name))
		record()
		say("green_ready", map[string]any{"summary": "return one"})
	case "refactor":
		record()
		say("refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false})
	case "verifier":
		record()
		say("verification_done", map[string]any{"outcome": "pass", "formal": map[string]any{"ran": false, "result": "the product has no formal skill"},
			"features": []any{map[string]any{"name": "smoke", "result": "pass", "evidence": "ran the lanes' functions"}},
			"summary":  "smoke passes"})
	default:
		record()
		say("review", map[string]any{"verdict": "merge-ready", "findings": []any{}, "verification": "read the diff"})
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
