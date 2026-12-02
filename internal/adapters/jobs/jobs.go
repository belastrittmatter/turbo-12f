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

type options struct {
	job, repo, commit, home, out string
}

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

func getOr(obj any, key string, def any) any {
	if m, isObject := obj.(map[string]any); isObject {
		if v, present := m[key]; present {
			return v
		}
	}
	return def
}

var jobNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
