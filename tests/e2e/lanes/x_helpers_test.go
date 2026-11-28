package lanes

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

func xMustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// xJSON decodes the stdout of a command that prints one JSON document.
func xJSON(t *testing.T, res toyrepo.Result) map[string]any {
	t.Helper()
	var out map[string]any
	if err := jsonDecode([]byte(res.Stdout), &out); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, res.Out())
	}
	return out
}

// xContext decodes the JSON a `context` command prints after its instructions.
func xContext(t *testing.T, res toyrepo.Result) map[string]any {
	t.Helper()
	_, doc, ok := strings.Cut(res.Stdout, "--- context (JSON) ---\n")
	if !ok {
		t.Fatalf("no context JSON in:\n%s", res.Out())
	}
	var out map[string]any
	if err := jsonDecode([]byte(doc), &out); err != nil {
		t.Fatalf("context is not JSON: %v\n%s", err, doc)
	}
	return out
}

// xLaneStatus is `status --unit`.
func xLaneStatus(f *fixture, unit string) map[string]any {
	f.t.Helper()
	return xJSON(f.t, must(f.t, f.T12(append([]string{"status"}, append(f.Flags(), "--unit", unit)...)...)))
}

// xDetails are the details of every event of one type, in order.
func xDetails(f *fixture, eventType string) []map[string]any {
	f.t.Helper()
	events, err := model.ReadEvents(model.EventsPath(f.Home, f.ID), f.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []map[string]any
	for _, e := range events {
		if e["type"] == eventType {
			out = append(out, model.Obj(e["detail"]))
		}
	}
	return out
}

// xPatch is the green patch that turns line 4 of a unit's five-line file from `from` to `to`.
func xPatch(file, name, from, to string) string {
	return "diff --git a/" + file + " b/" + file + "\n--- a/" + file + "\n+++ b/" + file +
		"\n@@ -1,5 +1,5 @@\n package toy\n \n func F" + name + "() int {\n-\t" + from + "\n+\t" + to + "\n }\n"
}
