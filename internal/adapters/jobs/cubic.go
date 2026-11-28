package jobs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const detailLimit = 4000

// Runner runs one command in dir with the given environment and reports its exit status
// and output. A command that cannot start reports status -1 and says why on stderr.
type Runner func(argv []string, dir string, env []string) (code int, stdout, stderr string)

// ExecRunner is the Runner that starts real processes. Stdin is /dev/null.
func ExecRunner(argv []string, dir string, env []string) (int, string, string) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, stdout.String(), stderr.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), stdout.String(), stderr.String()
	}
	return -1, stdout.String(), err.Error()
}

// Cubic reviews the commits since the last reviewed one (or config.since the first time)
// with `cubic review --base BASE --json`, in a throwaway detached checkout, and turns
// each issue into a finding. The commit is recorded only after the findings are written, so
// a failed review is run again, never skipped.
func Cubic(args []string, env common.Env, run Runner) int {
	o, job, err := readArgs("cubic", args)
	if err == nil && (o.repo == "" || o.commit == "" || o.home == "") {
		err = common.Die("cubic: --repo, --commit and --home are required")
	}
	if err != nil {
		return env.Exit(err)
	}
	name := common.Str(job["name"])
	if !jobNameRe.MatchString(name) {
		return env.Exit(common.Die("cubic: job name %q is not a valid name", name))
	}
	last := filepath.Join(o.home, "jobs", name, "cubic-last.json")
	recorded, err := recordedCommit(last)
	if err != nil {
		return env.Exit(err)
	}
	if recorded == o.commit {
		return env.Exit(writeFindings(o.out, nil))
	}
	config := map[string]any{}
	if v, present := job["config"]; present {
		if config, _ = v.(map[string]any); config == nil {
			return env.Exit(common.Die("cubic: config must be an object"))
		}
	}
	base := recorded
	if base == "" && common.Truthy(config["since"]) {
		base = common.Text(config["since"])
	}
	if base == "" {
		return env.Exit(common.Die("cubic: no commit recorded for this job and config.since is not set"))
	}
	cubic := "cubic"
	if v, present := config["cubic"]; present {
		if cubic = common.Str(v); cubic == "" {
			return env.Exit(common.Die("cubic: config.cubic must be a command name"))
		}
	}

	// The checkout is of worker-merged content: its hooks and nested repos' fsmonitor must not run on the host.
	procEnv := append(os.Environ(), "CUBIC_DISABLE_AUTOUPDATE=1", "CUBIC_DISABLE_LSP_DOWNLOAD=1")
	for k, v := range gitio.HardenedEnv {
		procEnv = append(procEnv, k+"="+v)
	}
	checkout, err := os.MkdirTemp("", "t12-cubic-")
	if err != nil {
		return env.Exit(err)
	}
	defer os.RemoveAll(checkout)
	// A killed run leaves its worktree record and branch behind: prune the records, and name the branch
	// after this run's checkout so a leftover cannot block, or be taken by, another run.
	run([]string{"git", "worktree", "prune"}, o.repo, procEnv)
	if code, _, stderr := run([]string{"git", "worktree", "add", "--detach", checkout, o.commit}, o.repo, procEnv); code != 0 {
		return env.Exit(common.Die("cubic: git worktree add failed: %s", stderr))
	}
	branch := "t12-job/" + filepath.Base(checkout)
	if code, _, stderr := run([]string{"git", "branch", "-f", branch, base}, checkout, procEnv); code != 0 {
		run([]string{"git", "worktree", "remove", "--force", checkout}, o.repo, procEnv)
		return env.Exit(common.Die("cubic: git branch %s %s failed: %s", branch, base, stderr))
	}
	code, stdout, stderr := run([]string{cubic, "review", "--base", branch, "--json"}, checkout, procEnv)
	run([]string{"git", "branch", "-D", branch}, checkout, procEnv)
	run([]string{"git", "worktree", "remove", "--force", checkout}, o.repo, procEnv)
	if code != 0 && code != 1 {
		return env.Exit(common.Die("cubic: review exited %d: %s", code, stderr))
	}

	findings, err := cubicFindings(stdout)
	if err != nil {
		return env.Exit(common.Die("cubic: %v", err))
	}
	if err := writeFindings(o.out, findings); err != nil {
		return env.Exit(err)
	}
	record, err := store.Canonical(map[string]any{"commit": o.commit})
	if err != nil {
		return env.Exit(err)
	}
	return env.Exit(store.AtomicWrite(last, record, 0o644))
}

// recordedCommit is the commit the last successful run recorded, "" when there is none.
func recordedCommit(last string) (string, error) {
	data, err := os.ReadFile(last)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", common.Die("cubic: cannot read %s: %v", last, err)
	}
	value, err := decode(data)
	record, isObject := value.(map[string]any)
	if err != nil || !isObject {
		return "", common.Die("cubic: %s is not a record", last)
	}
	switch commit := record["commit"].(type) {
	case nil:
		return "", nil
	case string:
		return commit, nil
	}
	return "", common.Die("cubic: %s has a commit that is not text", last)
}

// cubicFindings reads `cubic review --json`: an object with an issues list and no error field.
func cubicFindings(stdout string) ([]finding, error) {
	value, err := decode([]byte(stdout))
	if err != nil {
		return nil, fmt.Errorf("review output is not JSON: %v", err)
	}
	data, isObject := value.(map[string]any)
	if !isObject {
		return nil, errors.New("review output is not an object")
	}
	if _, failed := data["error"]; failed {
		return nil, fmt.Errorf("review reported an error: %s", common.Text(data["error"]))
	}
	issues, isList := data["issues"].([]any)
	if !isList {
		return nil, errors.New("review output has no issues list")
	}
	findings := make([]finding, 0, len(issues))
	for _, issue := range issues {
		f, err := cubicFinding(issue)
		if err != nil {
			return nil, fmt.Errorf("issue is malformed: %v", err)
		}
		findings = append(findings, f)
	}
	return findings, nil
}

// cubicFinding is one issue. The fingerprint is the file and title, so the same problem
// at another line stays one finding.
func cubicFinding(issue any) (finding, error) {
	var parts [4]any
	for i, key := range []string{"file", "title", "priority", "description"} {
		v, err := field(issue, key)
		if err != nil {
			return finding{}, err
		}
		parts[i] = v
	}
	file, title, priority := common.Text(parts[0]), common.Text(parts[1]), common.Text(parts[2])
	description, isText := parts[3].(string)
	if !isText {
		return finding{}, errors.New(`"description" is not text`)
	}
	if runes := []rune(description); len(runes) > detailLimit {
		description = string(runes[:detailLimit])
	}
	location := file
	if line := common.Dig(issue, "line"); line != nil {
		location = fmt.Sprintf("%s:%s", file, common.Text(line))
	}
	return finding{
		Fingerprint: "cubic:" + store.SHA256([]byte(file + "\n" + title))[:16],
		Title:       fmt.Sprintf("[%s] %s", priority, title),
		Detail:      location + "\n\n" + description,
	}, nil
}
