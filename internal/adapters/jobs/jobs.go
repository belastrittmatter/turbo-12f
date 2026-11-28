// Package jobs holds the job adapters `t12-job` runs: cubic, sentry and sonarqube. Each
// one is called as `<adapter> job --job JSON --repo R --commit C --home H --out F`, writes
// `{"findings": [...]}` to F and exits 0, or exits 1 and writes nothing: a job that cannot
// establish the remote state must not look like a job that found nothing.
package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Main runs one job adapter (cubic, sentry or sonarqube) and returns its exit status.
func Main(adapter string, args []string, env common.Env) int {
	switch adapter {
	case "cubic":
		return Cubic(args, env, ExecRunner)
	case "sentry":
		return sentry(args, env)
	case "sonarqube":
		return sonarqube(args, env)
	}
	return env.Exit(common.Fatal{Code: 2, Msg: fmt.Sprintf("jobs: unknown adapter %q", adapter)})
}

// options are the flags t12-job passes. Every adapter takes them all; each reads what it needs.
type options struct {
	job, repo, commit, home, out string
}

// readArgs parses `job --job JSON ...` and the job definition. A flag the adapter does not
// understand is a usage error (2); a missing --job or --out, or a job that is not a JSON
// object, is a failure (1), as the Python adapters crashed on them.
func readArgs(adapter string, args []string) (options, map[string]any, error) {
	var o options
	if len(args) == 0 || args[0] != "job" {
		return o, nil, common.Fatal{Code: 2, Msg: fmt.Sprintf("usage: %s job --job JSON --repo R --commit C --home H --out F", adapter)}
	}
	set := flag.NewFlagSet(adapter, flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.StringVar(&o.job, "job", "", "")
	set.StringVar(&o.repo, "repo", "", "")
	set.StringVar(&o.commit, "commit", "", "")
	set.StringVar(&o.home, "home", "", "")
	set.StringVar(&o.out, "out", "", "")
	if err := set.Parse(args[1:]); err != nil {
		return o, nil, common.Fatal{Code: 2, Msg: fmt.Sprintf("%s: %v", adapter, err)}
	}
	if o.job == "" {
		return o, nil, common.Die("%s: --job is required", adapter)
	}
	if o.out == "" {
		return o, nil, common.Die("%s: --out is required", adapter)
	}
	value, err := decode([]byte(o.job))
	job, isObject := value.(map[string]any)
	if err != nil || !isObject {
		return o, nil, common.Die("%s: --job is not a JSON object", adapter)
	}
	return o, job, nil
}

// decode is one JSON value with nothing after it, numbers kept as written.
func decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return v, nil
}

// finding is one entry of the findings file. Title and URL stay as the source gave them.
type finding struct {
	Fingerprint string `json:"fingerprint"`
	Title       any    `json:"title"`
	Detail      string `json:"detail"`
	URL         any    `json:"url"`
}

// writeFindings stores the findings file through a temp file made fresh next to it, so a
// file planted at a guessable name cannot redirect the write.
func writeFindings(path string, findings []finding) error {
	if findings == nil {
		findings = []finding{}
	}
	data, err := store.Canonical(map[string]any{"findings": findings})
	if err != nil {
		return err
	}
	return store.AtomicWrite(path, data, 0o644)
}

// field is a required key of a decoded object (Python's `obj["key"]`).
func field(obj any, key string) (any, error) {
	m, isObject := obj.(map[string]any)
	if !isObject {
		return nil, fmt.Errorf("%v is not an object", common.Text(obj))
	}
	v, present := m[key]
	if !present {
		return nil, fmt.Errorf("missing %q", key)
	}
	return v, nil
}

// getOr is Python's `obj.get(key, def)`: def only when the key is absent, a null stays null.
func getOr(obj any, key string, def any) any {
	if m, isObject := obj.(map[string]any); isObject {
		if v, present := m[key]; present {
			return v
		}
	}
	return def
}

// jobNameRe is what the profile accepts as a job name; the cubic adapter keeps state in a
// folder of that name, so nothing else may reach it.
var jobNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
