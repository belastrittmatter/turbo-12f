package intake

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// hasRun says the state home holds a run of the task. A nil home has none: intake without --home checks nothing.
func hasRun(home *record.Home, taskID string) (bool, error) {
	if home == nil {
		return false, nil
	}
	return model.RunExists(*home, taskID)
}

// render is json.dumps(task, indent=2, sort_keys=True) + "\n" of Python, byte for byte.
func render(task map[string]any) ([]byte, error) {
	data, err := common.IndentASCII(task)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// parseObject is the JSON object in text, as json.loads(text) followed by a dict check:
// ok is false for anything else, extra text after the value included.
func parseObject(text string) (obj map[string]any, ok bool) {
	if !utf8.ValidString(text) {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return obj, true
}

// sourceOf is the adapter and ref a task file names as its origin; ok is false when the
// file is not a JSON object or its source is not an object.
func sourceOf(text string) (adapter, ref any, ok bool) {
	obj, ok := parseObject(text)
	if !ok {
		return nil, nil, false
	}
	return sourceFields(obj)
}

func sourceFields(obj map[string]any) (adapter, ref any, ok bool) {
	raw := obj["source"]
	if !common.Truthy(raw) {
		return nil, nil, true
	}
	source, isObject := raw.(map[string]any)
	if !isObject {
		return nil, nil, false
	}
	return source["adapter"], source["ref"], true
}

// writeIfChanged stores the task in the queue directory and says what it did: wrote,
// unchanged, or skipped (a file intake did not write, which it never overwrites). The new
// file is made fresh next to its target and renamed over it, so a link planted at a
// guessable temp name or at the target itself is replaced, never followed.
func writeIfChanged(outDir string, task map[string]any, adapter string) (verdict, detail string, err error) {
	id := task["id"].(string)
	path := filepath.Join(outDir, id+".json")
	text, err := render(task)
	if err != nil {
		return "", "", err
	}
	if _, statErr := os.Stat(path); statErr == nil {
		current := ""
		if data, readErr := os.ReadFile(path); readErr == nil {
			// Python read the file in text mode, which turns CRLF and CR into LF.
			current = strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
		}
		ref := task["source"].(map[string]any)["ref"].(string)
		owner, ownerRef, ok := sourceOf(current)
		if !ok || owner != adapter || ownerRef != ref {
			found := "no intake source"
			if ok && common.Truthy(owner) && common.Truthy(ownerRef) {
				found = common.Text(owner) + " " + common.Text(ownerRef)
			}
			return "skipped", fmt.Sprintf("%s exists and holds %s, not %s %s", path, found, adapter, ref), nil
		}
		if current == string(text) {
			return "unchanged", path, nil
		}
	}
	if err := store.AtomicWrite(path, text, 0o644); err != nil {
		return "", "", err
	}
	return "wrote", path, nil
}

// sync writes one task file per usable issue and withdraws the tasks of issues no longer
// listed; one line each on stdout.
func sync(env common.Env, issues []issue, adapter, repo, idPrefix, outDir string, home *record.Home, dependsText bool, projects []string) error {
	if err := os.MkdirAll(outDir, 0o777); err != nil {
		return err
	}
	slices.SortStableFunc(issues, func(a, b issue) int { return cmp.Compare(a.Number, b.Number) })
	listed := map[string]bool{}
	for _, is := range issues {
		listed[fmt.Sprintf("%s#%d", repo, is.Number)] = true
		taskID, task, problem, warnings := issueToTask(is, adapter, repo, idPrefix, dependsText, projects)
		for _, w := range warnings {
			env.Printf("warning %s: %s", taskID, w)
		}
		exists, err := hasRun(home, taskID)
		if err != nil {
			return err
		}
		switch {
		case problem != "":
			env.Printf("skipped %s: %s", taskID, problem)
		case exists:
			env.Printf("has-run %s: left alone, a run exists in %s", taskID, home.Dir)
		default:
			verdict, detail, err := writeIfChanged(outDir, task, adapter)
			if err != nil {
				return err
			}
			env.Printf("%s %s: %s", verdict, taskID, detail)
		}
	}
	return withdraw(env, listed, adapter, repo, outDir, home)
}

// withdraw removes the task files this adapter wrote for this repo whose issue is no
// longer listed, unless a run exists. A link or any file it did not write is left alone.
func withdraw(env common.Env, listed map[string]bool, adapter, repo, outDir string, home *record.Home) error {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") || !entry.Type().IsRegular() {
			continue
		}
		taskID := strings.TrimSuffix(name, ".json")
		path := filepath.Join(outDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		task, ok := parseObject(string(data))
		if !ok {
			continue
		}
		owner, rawRef, ok := sourceFields(task)
		if !ok {
			continue
		}
		ref := common.Text(rawRef)
		prefix := ""
		if before, _, ok := strings.CutLast(ref, "#"); ok {
			prefix = before
		}
		if owner != adapter || task["id"] != taskID || prefix != repo || listed[ref] {
			continue
		}
		exists, err := hasRun(home, taskID)
		if err != nil {
			return err
		}
		if exists {
			env.Printf("has-run %s: no longer listed, left alone, a run exists in %s", taskID, home.Dir)
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		env.Printf("withdrawn %s: %s", taskID, path)
	}
	return nil
}
