package adapterprofile_test

import (
	"encoding/json"
	"strings"
	"testing"
)

var jobs = []any{
	obj{"name": "fuzz", "command": []any{"python3", "fuzz.py"}, "timeout_s": 600},
	obj{"name": "errors", "adapter": "sentry", "config": obj{"org": "acme"}, "label": "production"},
}

func TestParseReturnsTheGivenJobs(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"jobs": jobs})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(p.Jobs)
	want, _ := json.Marshal(jobs)
	if string(got) != string(want) {
		t.Errorf("jobs = %s, want %s", got, want)
	}
}

func TestApplyRefusesATaskFileThatSetsJobs(t *testing.T) {
	t.Parallel()
	base, err := parse(t, obj{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := profileApply(base, obj{"jobs": jobs}); err == nil || !strings.Contains(err.Error(), "jobs belongs in") {
		t.Errorf("Apply = %v, want a refusal that says jobs belongs in the profile", err)
	}
}

func cmd(name string, command any) []any { return []any{obj{"name": name, "command": command}} }

func TestABadJobsEntryIsRefusedNamingWhatIsWrong(t *testing.T) {
	t.Parallel()
	argv := func(a ...string) []any {
		out := make([]any, len(a))
		for i, s := range a {
			out[i] = s
		}
		return out
	}
	cases := []struct {
		name  string
		jobs  any
		named string
	}{
		{"both command and adapter", []any{obj{"name": "mixed", "command": argv("python3", "x.py"), "adapter": "sentry"}}, "mixed"},
		{"neither", []any{obj{"name": "hollow", "timeout_s": 5}}, "hollow"},
		{"a name used twice", append(cmd("fuzz", argv("python3", "a.py")), cmd("fuzz", argv("python3", "b.py"))...), "fuzz"},
		{"an upper case name", cmd("Fuzz_1", argv("python3", "a.py")), "Fuzz_1"},
		{"a name with a newline", cmd("fuzz\n", argv("python3", "a.py")), "fuzz"},
		{"an adapter job with a timeout", []any{obj{"name": "errors", "adapter": "sentry", "timeout_s": 30}}, "timeout_s"},
		{"a command job with config", []any{obj{"name": "fuzz", "command": argv("python3", "a.py"), "config": obj{"org": "acme"}}}, "config"},
		{"an unknown key", []any{obj{"name": "fuzz", "command": argv("python3", "a.py"), "schedule": "0 * * * *"}}, "schedule"},
		{"another unknown key", []any{obj{"name": "fuzz", "command": argv("python3", "a.py"), "retries": 3}}, "retries"},
		{"a bypass flag", cmd("risky", argv("python3", "x.py", "--no-sandbox")), "risky"},
		{"a bypass flag in a string", cmd("risky", "python3 x.py --no-sandbox"), "risky"},
		{"a quoted bypass flag in a string", cmd("sneaky", "python3 x.py '--no-sandbox'"), "sneaky"},
		{"a string command", cmd("plain", "python3 x.py"), "plain"},
		{"an empty argv", cmd("noargv", argv()), "noargv"},
		{"a number in argv", cmd("numeric", []any{5}), "numeric"},
		{"a blank argv item", cmd("blank", argv("")), "blank"},
		{"jobs an object", obj{}, "jobs"},
		{"a job that is a string", []any{"fuzz"}, ""},
		{"a broken string command", cmd("broken", "python3 'x.py"), ""},
		{"a command that is a number", cmd("odd", 5), ""},
		{"a blank label", []any{obj{"name": "errors", "adapter": "sentry", "label": " "}}, "label"},
	}
	for _, c := range cases {
		_, err := parse(t, obj{"jobs": c.jobs})
		if err == nil {
			t.Errorf("%s: accepted", c.name)
		} else if !strings.Contains(err.Error(), c.named) {
			t.Errorf("%s: %q does not name %q", c.name, err, c.named)
		}
	}
}
