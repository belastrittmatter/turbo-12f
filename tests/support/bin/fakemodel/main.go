// Command fakemodel is the delegate of the fake omp: a port of the Python tests/fake_model.py. It
// reads the prompt on stdin and prints one JSON tool call for the role named by T12_ROLE. The product
// is the toy Go module of tests/support/runnerfix: Greet is wrong and the roles make it right.
//
// Environment:
//
//	T12_ROLE, T12_SESSION, T12_GUARD_POLICY   set by the runner for each session
//	FAKE_LOG    file that gets one JSON record per call: role, session, cwd, retry, error, files,
//	            guard (the policy file), prompt_names_test, mode, keys (the context's), and
//	            start and end (seconds since the epoch: when the model started, when it logged)
//	FAKE_MODE   escalate | red-tautology | green-touches-tests | green-wrong | review-changes |
//	            verifier-fails (the first verifier session fails, the next passes) | verifier-blocked |
//	            engineer-nothing (the deep engineer's first call changes nothing, the retry does the work)
//	            mutant-equivalent (Greet gets a guard no test reaches, so a mutant of it survives the
//	            mutation check; red and the engineer answer that mutant with mutant_equivalent)
//	FAKE_STATE  folder that holds the reviewed-once and verified-once markers
//	FAKE_REVIEW_SLEEP_MS  a reviewer sleeps this long before it logs and answers, so two reviewers
//	            that run at the same time overlap in the log
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	greet = "package toy\n\nfunc Greet(name string) string {\n\treturn \"Hello, \" + name + \"!\"\n}\n"

	greetRefactored = "package toy\n\n// Greet is the greeting for name.\nfunc Greet(name string) string {\n" +
		"\treturn \"Hello, \" + name + \"!\"\n}\n"

	// greetCapped has a line no test reaches: the mutation check finds a mutant of it that survives.
	greetCapped = "package toy\n\nconst maxName = 1 << 20\n\nfunc Greet(name string) string {\n\tif len(name) > maxName {\n\t\treturn \"\"\n\t}\n" +
		"\treturn \"Hello, \" + name + \"!\"\n}\n"

	greetWrong = "package toy\n\nfunc Greet(name string) string {\n\treturn \"Hi, \" + name + \"!\"\n}\n"

	greetTest = `package toy

import "testing"

func TestGreetNamed(t *testing.T) {
	got := Greet("Ana")
	if got != "Hello, Ana!" {
		t.Errorf("Greet(%q) = %q, want %q", "Ana", got, "Hello, Ana!")
	}
}
`
	marker   = "--- context (JSON) ---"
	errorTag = "TOOL ERROR: "
	testFile = "greet_test.go"
	extra    = "extra_test.go"
)

var tautology = strings.Replace(greetTest, `if got != "Hello, Ana!"`, `if got != Greet("Ana")`, 1)

func die(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func say(tool string, args map[string]any) {
	out, _ := json.Marshal(map[string]any{"tool": tool, "args": args})
	fmt.Println(string(out))
}

func write(path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		die("fake model: %v", err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		die("fake model: %v", err)
	}
}

// files lists the working directory, relative and sorted, without .git. The fake omp leaves the
// worktree for "/" when a command it runs may remove the worktree (supersede mode): nothing to list there.
func files() []string {
	found := []string{}
	if wd, _ := os.Getwd(); wd == "/" {
		return found
	}
	_ = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			found = append(found, path)
		}
		return nil
	})
	slices.Sort(found)
	return found
}

func guardPolicy() any {
	path := os.Getenv("T12_GUARD_POLICY")
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		die("fake model: %v", err)
	}
	var policy any
	if err := json.Unmarshal(data, &policy); err != nil {
		die("fake model: %v", err)
	}
	return policy
}

var findingID = regexp.MustCompile(`"id":\s*"([^"]+)"`)

// findingIDs are the ids of every object that has an "id" and a "finding", anywhere in node; a text
// node is read as JSON, or, when it is not, searched for "id" pairs.
func findingIDs(node any) []string {
	var ids []string
	switch v := node.(type) {
	case map[string]any:
		if id, ok := v["id"]; ok {
			if _, ok := v["finding"]; ok {
				ids = append(ids, fmt.Sprint(id))
			}
		}
		for _, value := range v {
			ids = append(ids, findingIDs(value)...)
		}
	case []any:
		for _, value := range v {
			ids = append(ids, findingIDs(value)...)
		}
	case string:
		var inner any
		if json.Unmarshal([]byte(v), &inner) == nil {
			ids = append(ids, findingIDs(inner)...)
		} else {
			for _, m := range findingID.FindAllStringSubmatch(v, -1) {
				ids = append(ids, m[1])
			}
		}
	}
	return ids
}

func keys(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func unique(ids []string) []string {
	slices.Sort(ids)
	out := ids[:0]
	for i, id := range ids {
		if i == 0 || id != ids[i-1] {
			out = append(out, id)
		}
	}
	return out
}

func lastAssertionLine(text string) int {
	last := 0
	for n, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "t.Errorf(") {
			last = n + 1
		}
	}
	return last
}

func stayHiddenFromTests() {
	for _, f := range files() {
		if strings.HasSuffix(f, "_test.go") {
			die("fake model: a test path is visible to a blind role")
		}
	}
}

func seconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func main() {
	started := time.Now()
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		die("fake model: %v", err)
	}
	prompt := string(raw)
	role, mode := os.Getenv("T12_ROLE"), os.Getenv("FAKE_MODE")
	retry := strings.HasPrefix(prompt, errorTag)
	context := map[string]any{}
	if i := strings.LastIndex(prompt, marker+"\n"); !retry && i >= 0 {
		if err := json.Unmarshal([]byte(prompt[i+len(marker)+1:]), &context); err != nil {
			die("fake model: the context is not JSON: %v", err)
		}
	}
	if ms, _ := strconv.Atoi(os.Getenv("FAKE_REVIEW_SLEEP_MS")); ms > 0 && strings.HasPrefix(role, "reviewer") {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	cwd, _ := os.Getwd()
	var errText any
	if retry {
		errText = prompt[len(errorTag):]
	}
	record, _ := json.Marshal(map[string]any{
		"role": role, "session": os.Getenv("T12_SESSION"), "cwd": cwd, "retry": retry, "error": errText,
		"files": files(), "guard": guardPolicy(),
		"prompt_names_test": strings.Contains(prompt, "greet_test") || strings.Contains(prompt, "TestGreet"),
		"mode":              context["mode"], "keys": keys(context),
		"start": seconds(started), "end": seconds(time.Now()),
	})
	log, err := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		die("fake model: %v", err)
	}
	// One write per record, so concurrent sessions never interleave.
	if _, err := log.Write(append(record, '\n')); err != nil {
		die("fake model: %v", err)
	}
	log.Close()

	switch {
	case mode == "escalate" && (role == "analyzer" || role == "engineer"):
		say("escalate", map[string]any{"question": "Which greeting does the product want?"})
	case role == "analyzer":
		analyzer(context)
	case role == "engineer":
		engineer(context, mode, retry)
	case role == "red":
		red(context, mode, retry)
	case role == "green":
		green(context, mode, retry)
	case role == "refactor":
		if !retry {
			stayHiddenFromTests()
		}
		if directives, _ := context["directives"].([]any); len(directives) > 0 {
			write("greet.go", greetRefactored)
			say("refactor_done", map[string]any{"summary": "documented Greet()", "changed": true})
		} else {
			say("refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false})
		}
	case role == "verifier":
		verifier(mode)
	default:
		review(role, mode)
	}
}

func analyzer(context map[string]any) {
	if context["mode"] == "review-fix" {
		ids := unique(findingIDs(context["findings"]))
		if len(ids) == 0 {
			ids = []string{"F1"}
		}
		directives := []any{}
		for _, id := range ids {
			directives = append(directives, id+": document Greet() with a doc comment")
		}
		say("test_list_ready", map[string]any{"items": []any{}, "gaps": []any{}, "directives": directives})
		return
	}
	criteria, _ := context["acceptance_criteria"].([]any)
	if len(criteria) == 0 {
		criteria, _ = context["criteria"].([]any)
	}
	if len(criteria) == 0 {
		criteria = []any{"c0"}
	}
	covered := make([]any, len(criteria))
	for i := range criteria {
		covered[i] = i
	}
	say("test_list_ready", map[string]any{"gaps": []any{}, "directives": []any{}, "items": []any{map[string]any{
		"text": "Greet(name) greets the name", "kind": "behavior", "source": "criterion 0",
		"needed": "Greet(\"Ana\") returns \"Hello, Ana!\"", "criteria": covered, "tier": "unit"}}})
}

func red(context map[string]any, mode string, retry bool) {
	if mode == "mutant-equivalent" && context["mode"] == "mutant" {
		equivalent()
		return
	}
	item, _ := context["current_item"].(map[string]any)
	if item == nil && !retry {
		say("no_cheat_left", map[string]any{"reason": "Greet() answers for any name"})
		return
	}
	body := greetTest
	if mode == "red-tautology" && !retry {
		body = tautology
	}
	write(testFile, body)
	id := "T1"
	if s, ok := item["id"].(string); ok {
		id = s
	}
	say("red_test_ready", map[string]any{"item_id": id, "test_file": testFile, "test_name": "TestGreetNamed",
		"last_assertion_line": lastAssertionLine(body), "defeats": "a Greet() that ignores its argument",
		"add_items": []any{}})
}

// equivalent answers the surviving mutant: no name this long reaches the guard, so the two cannot be told apart.
func equivalent() {
	say("mutant_equivalent", map[string]any{"reason": "the mutated comparison guards a name over a mebibyte; " +
		"no caller of Greet passes one, so no input tells the two apart"})
}

// engineer is the deep Engineer: one session that makes Greet right and writes its test. When the run
// comes back with findings (a failed verification, a review's change request) the toy has nothing left
// to fix, so it documents Greet: a change the commit can carry.
func engineer(context map[string]any, mode string, retry bool) {
	if mode == "mutant-equivalent" && context["mode"] == "mutant" {
		equivalent()
		return
	}
	switch {
	case mode == "mutant-equivalent" && context["findings"] == nil:
		write("greet.go", greetCapped)
		write(testFile, greetTest)
	case mode == "engineer-nothing" && !retry:
		// no file changes: the core refuses the call
	case context["findings"] != nil:
		write("greet.go", greetRefactored)
	default:
		write("greet.go", greet)
		write(testFile, greetTest)
	}
	say("engineer_done", map[string]any{"summary": "Greet() takes a name", "tests": []any{"TestGreetNamed"}})
}

// green makes Greet right. When a failed verification sent the run back to green (its context then
// carries findings) there is nothing left to fix in the toy, so the repair documents Greet: a change
// the patch can carry.
func green(context map[string]any, mode string, retry bool) {
	if !retry {
		stayHiddenFromTests()
	}
	switch {
	case mode == "verifier-fails" && context["findings"] != nil:
		write("greet.go", greetRefactored)
	case mode == "green-touches-tests" && retry:
		os.Remove(extra)
		write("greet.go", greet)
	case mode == "green-touches-tests":
		write(extra, "package toy\n")
		write("greet.go", greet)
	case mode == "green-wrong" && !retry:
		write("greet.go", greetWrong)
	case mode == "mutant-equivalent":
		write("greet.go", greetCapped)
	default:
		write("greet.go", greet)
	}
	say("green_ready", map[string]any{"summary": "Greet() takes a name"})
}

// review approves, but in review-changes mode the bugs reviewer blocks once: the two reviewers run at
// the same time, and a marker both could race for would let both block.
func review(role, mode string) {
	marked := filepath.Join(os.Getenv("FAKE_STATE"), "reviewed-once")
	if _, err := os.Stat(marked); mode == "review-changes" && role == "reviewer-bugs" && err != nil {
		write(marked, "")
		say("review", map[string]any{"verdict": "blocked", "verification": "read greet.go",
			"findings": []any{map[string]any{"id": "F1", "class": "structure", "severity": "minor",
				"where": "greet.go", "finding": "Greet() has no doc comment", "owner": "refactor"}}})
		return
	}
	say("review", map[string]any{"verdict": "merge-ready", "findings": []any{},
		"verification": "read the diff and the static results"})
}

// verifier drives nothing: it reports one passing feature, or what the mode makes it report.
func verifier(mode string) {
	formal := map[string]any{"ran": false, "result": "the product has no formal skill"}
	marked := filepath.Join(os.Getenv("FAKE_STATE"), "verified-once")
	if _, err := os.Stat(marked); mode == "verifier-fails" && err != nil {
		write(marked, "")
		say("verification_done", map[string]any{"outcome": "fail", "formal": formal,
			"features": []any{map[string]any{"name": "smoke", "result": "fail", "evidence": "Greet(\"Ana\") printed Hi, Ana!"}},
			"summary":  "smoke failed: Greet(\"Ana\") does not greet with Hello"})
		return
	}
	if mode == "verifier-blocked" {
		say("verification_done", map[string]any{"outcome": "blocked", "formal": formal, "features": []any{},
			"summary": "the product cannot be launched here"})
		return
	}
	say("verification_done", map[string]any{"outcome": "pass", "formal": formal,
		"features": []any{map[string]any{"name": "smoke", "result": "pass", "evidence": "Greet(\"Ana\") printed Hello, Ana!"}},
		"summary":  "smoke passes"})
}
