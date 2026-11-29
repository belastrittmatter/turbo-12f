package served

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

type App struct {
	Home     record.Home
	Worktree string
	Serve    []string
	URL      string
	Image    string
	Exec     func(runner.Spec) (runner.Observation, error)
}

// A cold wrangler start in the Colima VM takes about 90 s idle, longer when other checks share it.
func (a App) StartScript() string {
	return fmt.Sprintf(`rm -rf .wrangler/state
(%s > /tmp/serve.log 2>&1 &)
for i in $(seq 1 300); do curl -fs %s/healthz >/dev/null 2>&1 && break; sleep 1; done
curl -fs %s/healthz >/dev/null || { echo "the project did not start in 300 s"; tail -20 /tmp/serve.log; exit 3; }
`, ShellJoin(a.Serve), a.URL, a.URL)
}

const StopScript = `pkill -f wrangler >/dev/null 2>&1; rm -rf .wrangler/state`

func (a App) Fresh(task, script string) (runner.Observation, error) {
	env, err := sandbox.VerificationEnv(a.Home.Dir, task)
	if err != nil {
		return runner.Observation{}, err
	}
	defer sandbox.RemoveTempDir(a.Home.Dir, task)
	exec := a.Exec
	if exec == nil {
		exec = runner.Run
	}
	obs, err := exec(runner.Spec{Argv: []string{"sh", "-c", a.StartScript() + script}, Dir: a.Worktree, Env: env, Timeout: 10 * time.Minute,
		Sandbox: &runner.Sandbox{Worktree: a.Worktree, VerifyHome: env["HOME"], TempDir: env["TMPDIR"], Adapter: "docker", Image: a.Image}})
	if err == nil && obs.ExitCode != 0 {
		err = fmt.Errorf("exit %d: %s", obs.ExitCode, tail(obs.Stdout+obs.Stderr, 400))
	}
	return obs, err
}

type Proof struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Recipe string `json:"recipe"`
	Expect string `json:"expect"`
}

func (a App) Replay(task string, proofs []Proof) (shown []bool, output string, err error) {
	base := a.ShotsDir(task)
	var script strings.Builder
	fmt.Fprintf(&script, "export APP=%s\nrm -rf '%s'\n", a.URL, base)
	for i, p := range proofs {
		fmt.Fprintf(&script, "echo '=== t12-recipe-%d'\nmkdir -p '%s/%d'\n(\nexport SHOTS='%s/%d'\n%s\n) 2>&1\necho '=== t12-recipe-end-%d'\n",
			i, base, i, base, i, p.Recipe, i)
	}
	obs, err := a.Fresh(task, script.String())
	output = obs.Stdout + obs.Stderr
	if err != nil {
		return nil, output, err
	}
	shown = make([]bool, len(proofs))
	for i, p := range proofs {
		_, rest, ok := strings.Cut(obs.Stdout, fmt.Sprintf("=== t12-recipe-%d\n", i))
		if !ok {
			continue
		}
		body, _, _ := strings.Cut(rest, fmt.Sprintf("=== t12-recipe-end-%d", i))
		shown[i] = strings.Contains(body, p.Expect)
	}
	return shown, output, nil
}

func (a App) ShotsDir(task string) string {
	return filepath.Join(sandbox.VerifyHome(a.Home.Dir, task), "shots")
}

const ProofsSuffix = ".proofs.json"

func KeepProofs(h record.Home, req, lane, role, commit string, proofs []Proof) (record.Ref, error) {
	data, err := json.MarshalIndent(proofs, "", "  ")
	if err != nil {
		return record.Ref{}, err
	}
	return h.Evidence(req, lane, role, fmt.Sprintf("%s-%.12s%s", role, commit, ProofsSuffix), data)
}

func ProofsOf(h record.Home, rep record.RoleReport) ([]Proof, error) {
	var out []Proof
	for _, ref := range rep.Evidence {
		if !strings.HasSuffix(ref.Path, ProofsSuffix) {
			continue
		}
		data, err := h.ReadBlob(rep.Request, ref)
		if err != nil {
			return nil, err
		}
		var ps []Proof
		if err := json.Unmarshal(data, &ps); err != nil {
			return nil, fmt.Errorf("%s: %w", ref.Path, err)
		}
		out = append(out, ps...)
	}
	return out, nil
}

func ShellJoin(argv []string) string {
	var out []string
	for _, a := range argv {
		out = append(out, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	return strings.Join(out, " ")
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
