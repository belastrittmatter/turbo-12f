package jobrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var Host sandbox.Host = sandbox.OSHost

type Config struct{ Repo, Trunk string }

func ParseConfig(home string, obj map[string]any) (Config, error) {
	repo, ok := obj["repo"].(string)
	if !ok {
		return Config{}, fmt.Errorf("the config of %s has no repo", home)
	}
	trunk := "main"
	if v, present := obj["trunk"]; present {
		if trunk, ok = v.(string); !ok {
			return Config{}, fmt.Errorf("the config of %s has a trunk that is not a string", home)
		}
	}
	return Config{Repo: repo, Trunk: trunk}, nil
}

func FindJob(jobs []map[string]any, name string) map[string]any {
	for _, job := range jobs {
		if job["name"] == name {
			return job
		}
	}
	return nil
}

func JobNames(jobs []map[string]any) string {
	names := make([]string, len(jobs))
	for i, job := range jobs {
		names[i], _ = job["name"].(string)
	}
	return strings.Join(names, ", ")
}

func CheckFinding(finding any) error {
	f, ok := finding.(map[string]any)
	if !ok {
		return errors.New("finding is not an object")
	}
	if fp, ok := f["fingerprint"].(string); !ok || fp == "" {
		return errors.New("finding without fingerprint")
	}
	if v, ok := f["title"]; ok {
		if _, isString := v.(string); !isString {
			return errors.New("finding title is not a string")
		}
	}
	if v, ok := f["detail"]; ok {
		if _, isString := v.(string); !isString {
			return errors.New("finding detail is not a string")
		}
	}
	if v := f["url"]; v != nil {
		if _, isString := v.(string); !isString {
			return errors.New("finding url is not a string or null")
		}
	}
	return nil
}

func AdapterFindings(data []byte) ([]any, error) {
	var doc map[string]any
	if err := store.Decode(data, &doc); err != nil {
		return nil, err
	}
	raw, ok := doc["findings"]
	if !ok {
		return nil, errors.New("no findings key")
	}
	findings, ok := raw.([]any)
	if !ok {
		return nil, errors.New("findings is not a list")
	}
	for _, f := range findings {
		if err := CheckFinding(f); err != nil {
			return nil, err
		}
	}
	return findings, nil
}

func AdapterName(v any) (string, bool) {
	name, ok := v.(string)
	if !ok || name == "" || strings.ContainsAny(name, "/\x00") || strings.Contains(name, "..") {
		return "", false
	}
	return name, true
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func AdapterArgv(home, name, exeDir string, lookPath func(string) (string, error)) ([]string, error) {
	if own := filepath.Join(home, "adapters", name); executable(own) {
		return []string{own}, nil
	}
	if mux := filepath.Join(exeDir, "t12-adapter"); executable(mux) {
		return []string{mux, name}, nil
	}
	if mux, err := lookPath("t12-adapter"); err == nil {
		return []string{mux, name}, nil
	}
	return nil, fmt.Errorf("no adapter %q: no executable %s and no t12-adapter next to t12-job or on PATH",
		name, filepath.Join(home, "adapters", name))
}

func CommandFailure(name, detail string) map[string]any {
	return map[string]any{"fingerprint": name + ":command", "title": "command failed", "detail": detail, "url": nil}
}

func Timeout(v any) (time.Duration, bool) {
	var text string
	switch t := v.(type) {
	case nil:
		return 0, true
	case json.Number:
		text = t.String()
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return 0, false
		}
		text = strconv.FormatFloat(t, 'g', -1, 64)
	case int:
		text = strconv.Itoa(t)
	default:
		return 0, false
	}
	n, ok := new(big.Float).SetString(text)
	if !ok || n.Sign() <= 0 || n.Cmp(big.NewFloat(math.MaxFloat64)) > 0 {
		return 0, false
	}
	seconds, _ := n.Float64()
	if seconds == 0 {
		return 0, false
	}
	d := time.Duration(math.Min(seconds, 1e6) * float64(time.Second))
	return max(d, 1), true
}

func WriteFindings(dir string, record map[string]any) (string, error) {
	data, err := store.Canonical(record)
	if err != nil {
		return "", err
	}
	for seq := 1; ; seq++ {
		path := filepath.Join(dir, fmt.Sprintf("findings-%d.json", seq))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return path, err
	}
}

func Main(args []string, env common.Env) int {
	set := flag.NewFlagSet("t12-job", flag.ContinueOnError)
	homeFlag := set.String("home", "", "state home")
	name := set.String("name", "", "profile job name")
	if code, done := common.ParseFlags("t12-job", set, args, env.Stderr, "home", "name"); done {
		return code
	}
	findings, kind, commit, jobDir, code := runJob(env, *homeFlag, *name)
	if code != 0 {
		return code
	}
	now := env.Now
	if now == nil {
		now = time.Now
	}
	record := map[string]any{"commit": commit, "findings": findings, "job": *name, "kind": kind, "at": now().Unix()}
	path, err := WriteFindings(jobDir, record)
	if err != nil {
		fmt.Fprintf(env.Stderr, "job %s: cannot write the findings file: %v\n", common.PyRepr(*name), err)
		return 2
	}
	fmt.Fprintln(env.Stdout, path)
	if len(findings) > 0 {
		return 1
	}
	return 0
}

func runJob(env common.Env, homeArg, name string) (findings []any, kind, commit, jobDir string, code int) {
	refuse := func(format string, a ...any) ([]any, string, string, string, int) {
		fmt.Fprintf(env.Stderr, format+"\n", a...)
		return nil, "", "", "", 2
	}
	rec, err := env.Home(homeArg)
	if err != nil {
		return refuse("%v", err)
	}
	home := rec.Dir
	doc, ok, err := rec.Config()
	if err != nil {
		return refuse("%v", err)
	}
	if !ok {
		return refuse("no turbo-12f state home at %s; run `init` first", home)
	}
	config, err := ParseConfig(home, doc)
	if err != nil {
		return refuse("%v", err)
	}
	tip, err := env.Git(config.Repo, "rev-parse", "refs/heads/"+config.Trunk)
	if err != nil {
		return refuse("trunk branch %s does not exist", common.PyRepr(config.Trunk))
	}
	commit = strings.TrimSpace(tip)
	var raw []byte
	if shown, err := env.Git(config.Repo, "show", commit+":"+profile.Path); err == nil {
		raw = []byte(shown)
	}
	prof, err := profile.Parse(raw)
	if err != nil {
		return refuse("%v", err)
	}
	job := FindJob(prof.Jobs, name)
	if job == nil {
		return refuse("unknown job %s; available jobs: %s", common.PyRepr(name), JobNames(prof.Jobs))
	}
	jobDir = filepath.Join(home, "jobs", name)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		return refuse("job %s: %v", common.PyRepr(name), err)
	}
	findings = []any{}
	if _, ok := job["adapter"]; ok {
		kind = "adapter"
		found, err := runAdapter(env, job, config.Repo, commit, home, jobDir)
		if err != nil {
			return refuse("job %s: %v", common.PyRepr(name), err)
		}
		findings = append(findings, found...)
	}
	if _, ok := job["command"]; ok {
		kind = "command"
		failures, err := runCommand(env, job, prof, config.Repo, commit, home)
		if err != nil {
			return refuse("job %s: %v", common.PyRepr(name), err)
		}
		findings = append(findings, failures...)
	}
	return findings, kind, commit, jobDir, 0
}

func runAdapter(env common.Env, job map[string]any, repo, commit, home, jobDir string) ([]any, error) {
	name, ok := AdapterName(job["adapter"])
	if !ok {
		return nil, errors.New("adapter must be a plain name, not a path")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	argv, err := AdapterArgv(home, name, filepath.Dir(exe), exec.LookPath)
	if err != nil {
		return nil, err
	}
	out, err := os.CreateTemp(jobDir, "adapter-out-*.tmp")
	if err != nil {
		return nil, err
	}
	outPath := out.Name()
	out.Close()
	defer os.Remove(outPath)
	spec, err := store.Canonical(job)
	if err != nil {
		return nil, err
	}
	argv = append(argv, "job", "--job", string(spec), "--repo", repo, "--commit", commit, "--home", home, "--out", outPath)
	cmd := exec.Command(argv[0], argv[1:]...)
	var stdout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, env.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("adapter %s failed: %v", name, err)
	}
	env.Stdout.Write(stdout.Bytes())
	if stdout.Len() > 0 && !bytes.HasSuffix(stdout.Bytes(), []byte("\n")) {
		fmt.Fprintln(env.Stdout)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	findings, err := AdapterFindings(data)
	if err != nil {
		return nil, fmt.Errorf("adapter %s wrote bad findings: %v", name, err)
	}
	return findings, nil
}

func git(repo string, extra map[string]string, args ...string) error {
	obs, err := runner.Run(runner.Spec{Argv: append([]string{"git", "-C", repo}, args...), Env: extra})
	if err != nil {
		return err
	}
	if obs.ExitCode != 0 {
		return fmt.Errorf("git %s: exit %d: %s", args[0], obs.ExitCode, strings.TrimSpace(obs.Stderr))
	}
	return nil
}

func runCommand(env common.Env, job map[string]any, prof profile.Profile, repo, commit, home string) ([]any, error) {
	name, _ := job["name"].(string)
	timeout, ok := Timeout(job["timeout_s"])
	if !ok {
		return nil, errors.New("timeout_s must be a number")
	}
	adapter, image, err := sandbox.ResolveAdapter(Host, prof.SandboxAdapter, prof.SandboxImage)
	if err != nil {
		return nil, err
	}
	if adapter == "none" {
		return nil, errors.New("no sandbox available on this host (need Landlock or docker)")
	}
	checkout, err := sandbox.MountScratch(home, "job-checkout-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(checkout)
	indexDir, err := os.MkdirTemp("", "t12-job-index-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(indexDir)
	index := map[string]string{"GIT_INDEX_FILE": filepath.Join(indexDir, "index")}
	if git(repo, index, "read-tree", commit) != nil ||
		git(repo, index, "checkout-index", "-a", "--prefix", checkout+"/") != nil {
		return nil, fmt.Errorf("cannot check out trunk tip %s", commit)
	}
	verifyEnv, err := sandbox.VerificationEnv(home, "job-"+name)
	if err != nil {
		return nil, err
	}
	defer sandbox.RemoveTempDir(home, "job-"+name)
	argv := model.StringList(job["command"])
	obs, err := runner.Run(runner.Spec{
		Argv: argv, Dir: checkout, Timeout: timeout, Env: verifyEnv, OnlyEnv: []string{"PATH", "LANG"},
		Sandbox: &runner.Sandbox{Worktree: checkout, VerifyHome: verifyEnv["HOME"], TempDir: verifyEnv["TMPDIR"], Adapter: adapter, Image: image},
	})
	switch {
	case err != nil:
		return []any{CommandFailure(name, "command could not be run: "+err.Error())}, nil
	case obs.TimedOut:
		return []any{CommandFailure(name, fmt.Sprintf("command timed out after %ss", job["timeout_s"]))}, nil
	case obs.ExitCode != 0:
		return []any{CommandFailure(name, obs.Stdout+obs.Stderr)}, nil
	}
	return nil, nil
}
