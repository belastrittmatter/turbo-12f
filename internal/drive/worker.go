package drive

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Pin is one skill a profile pins, as `t12 context` lists it.
type Pin struct {
	Name   string `json:"name"`
	Rev    string `json:"rev"`
	SHA256 string `json:"sha256"`
}

const legacyAgySettings = `{"permissions":{"allow":["command(*)","unsandboxed(*)"]}}`

func pinsOf(ctx Context) []Pin {
	var pins []Pin
	list, _ := ctx["skills"].([]any)
	for _, item := range list {
		m, _ := item.(map[string]any)
		pins = append(pins, Pin{model.Str(m["name"]), model.Str(m["rev"]), model.Str(m["sha256"])})
	}
	return pins
}

// MountSkills verifies each pin against the cache and returns the skills the session's overlay
// loads, or the first pin that is missing or does not hash to its pin.
func MountSkills(pins []Pin, cache string) (*omprpc.Skills, error) {
	skillSet := &omprpc.Skills{Dirs: []string{}, Names: []string{}}
	for _, pin := range pins {
		mount, err := skills.Verify(cache, pin.Name, pin.Rev, pin.SHA256)
		if err != nil {
			return nil, err
		}
		skillSet.Dirs, skillSet.Names = append(skillSet.Dirs, mount), append(skillSet.Names, pin.Name)
	}
	return skillSet, nil
}

// RoleKind is the kind of role: from the run's frozen role map, else the context's role entry,
// else the role's own name.
func RoleKind(record model.Run, ctx Context, role string) string {
	entry := model.Obj(model.Obj(record["role_map"])[role])
	if len(entry) == 0 {
		entry = model.Obj(model.Obj(ctx["roles"])[role])
	}
	if kind, ok := entry["kind"].(string); ok {
		return kind
	}
	return role
}

// nullable is a JSON null for "" and the text otherwise.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// metaLine opens every transcript: the skills mounted and the model and thinking level omp got.
func metaLine(pins []Pin, modelName, thinking string) ([]byte, error) {
	if pins == nil {
		pins = []Pin{}
	}
	line, err := store.Canonical(map[string]any{"dir": "meta", "skills": pins, "model": nullable(modelName),
		"thinking": nullable(thinking)})
	return append(line, '\n'), err
}

func failed(format string, args ...any) StepResult {
	return StepResult{Line: fmt.Sprintf(format, args...)}
}

// workerStep is a worker step as one omp RPC session: the role's tools are mounted as host tools
// and the model finishes by calling one. A call `act` refuses goes back to the model in the same
// session. For a blind role the session runs in a worktree without the test files, and its patch
// rides along with the call that says it is done.
func (d *Driver) workerStep(row Row, role string) StepResult {
	taskID, unitArgs := row.TaskID, row.UnitArgs()
	ctxRes := d.t12(append([]string{"context", "--home", d.Home.Dir, "--task-id", taskID, "--role", role,
		"--phase", row.Phase}, unitArgs...)...)
	if ctxRes.Code != 0 {
		return failed("context failed: %s", strings.TrimSpace(ctxRes.Stderr))
	}
	context, err := ContextJSON(ctxRes.Stdout)
	if err != nil {
		return failed("context failed: %v", err)
	}
	worktree, _ := context["worktree"].(string)
	if worktree == "" {
		return failed("context failed: the context names no worktree")
	}
	record, err := d.record(taskID)
	if err != nil {
		return failed("%s step failed: %v", role, err)
	}
	runID := model.Str(record["run_id"])
	kind := RoleKind(record, context, role)
	policy, ok := RolePolicy[kind]
	if !ok {
		return failed("%s step failed: no omp tool policy for role kind %s", role, common.PyRepr(kind))
	}
	testGlobs := stringList(context["test_globs"])
	if policy.Blind && len(testGlobs) == 0 {
		return failed("%s step failed: the context names no test_globs to hide", role)
	}
	isAgy := d.Harness == "agy"
	var hostTools []map[string]any
	schemaArgs := []string{"tool-schema", "--home", d.Home.Dir, "--task-id", taskID, "--role", role}
	if !isAgy {
		schemaArgs = append(schemaArgs, "--host-tools")
	}
	schema := d.t12(append(schemaArgs, unitArgs...)...)
	if schema.Code != 0 {
		return failed("tool-schema failed: %s", strings.TrimSpace(schema.Stderr))
	}
	if !isAgy {
		if err := store.Decode([]byte(schema.Stdout), &hostTools); err != nil {
			return failed("tool-schema failed: %v", err)
		}
	}
	session := role + "-" + d.NewSessionID()
	name := taskID
	if row.Unit != "" {
		name += "@" + row.Unit
	}
	base := filepath.Join(d.Scratch, name+"-"+session)
	guardPath, transcript, overlay := base+".guard.json", base+".transcript.jsonl", base+".omp.yml"
	schemaPath := base + ".schema.json"
	if isAgy {
		var schemaCheck map[string]any
		if err := store.Decode([]byte(schema.Stdout), &schemaCheck); err != nil {
			return failed("tool-schema failed: %v", err)
		}
		if err := os.WriteFile(schemaPath, []byte(schema.Stdout), 0o600); err != nil {
			return failed("tool-schema failed: %v", err)
		}
	}
	pins := pinsOf(context)
	var mounts []string
	var mounted *omprpc.Skills
	cache := d.Omp.SkillsCache
	if cache == "" {
		cache = filepath.Join(d.Home.Dir, "skills")
	}
	if len(pins) > 0 {
		if mounted, err = MountSkills(pins, cache); err != nil {
			profileJSON := filepath.Join(model.Str(record["repo"]), ".t12", "project.json")
			return failed("%s step refused: %v; run t12-adapter skills sync --profile-json %s --cache %s",
				role, err, profileJSON, cache)
		}
		mounts = mounted.Dirs
	}
	if !isAgy {
		if err := omprpc.WriteOverlay(overlay, mounted); err != nil {
			return failed("%s step failed: omp config overlay: %v", role, err)
		}
	}
	timeLeft := 1
	if row.TimeLeftS != nil {
		timeLeft = max(1, int(*row.TimeLeftS))
	}
	ask, err := approvals.GuardFor(d.Home, "", name, role, time.Now().Add(time.Duration(timeLeft)*time.Second))
	if err != nil {
		return failed("%s step failed: approvals: %v", role, err)
	}
	defer approvals.EndSession(d.Home, ask)
	guardJSON, err := policy.GuardJSON(context, mounts, ask, omprpc.ToolNames(hostTools)...)
	if err == nil {
		err = os.WriteFile(guardPath, guardJSON, 0o600)
	}
	if err != nil {
		return failed("%s step failed: guard policy: %v", role, err)
	}

	var hidden []string
	if policy.Blind {
		hidden = testGlobs
	}
	cwd, dest, blindBase := worktree, "", ""
	if policy.PatchTool != "" {
		prefix := "scratch-"
		if policy.Blind {
			prefix = "blind-"
		}
		dest = filepath.Join(d.Scratch, prefix+session)
		d.worktrees.Lock()
		blindBase, err = d.Worktrees.Blind(worktree, dest, hidden)
		d.worktrees.Unlock()
		if err != nil {
			return failed("%s step failed: no blind worktree: %v", role, err)
		}
		cwd = dest
		defer d.removeBlind(dest)
	}
	if isAgy {
		if err := agyrpc.CheckWorkspace(cwd); err != nil {
			return failed("%s step refused: %v", role, err)
		}
	}
	env := map[string]string{"T12_TASK_ID": taskID, "T12_ROLE": role, "T12_SESSION": session,
		"T12_WORKTREE": cwd, "T12_GUARD_POLICY": guardPath}
	attempt := d.attempts.begin(d, taskID)
	modelName, thinking := d.Omp.ModelFor(role), d.Omp.ThinkingFor(role)
	var argv []string
	var sessionEnv []string
	var label string
	var startup time.Duration
	parsedHow := "host-tool"
	if isAgy {
		parsedHow = "schema"
		agyHome, err := os.MkdirTemp("", "t12-drive-agy-")
		if err != nil {
			return failed("%s step failed: agy session: %v", role, err)
		}
		defer os.RemoveAll(agyHome)
		var agySkills []agyrpc.SkillMount
		for i, pin := range pins {
			if i < len(mounts) {
				agySkills = append(agySkills, agyrpc.SkillMount{Name: pin.Name, Dir: mounts[i]})
			}
		}
		realHome := d.RealHome
		if realHome == "" {
			realHome = cmp.Or(d.Getenv(connections.HomeEnv), d.Getenv("HOME"))
		}
		if dockerCtx, err := agyrpc.BuildDockerContext(filepath.Join(d.Scratch, "agy-docker-"+session), realHome); err == nil && dockerCtx != "" {
			defer os.RemoveAll(dockerCtx)
			env["DOCKER_CONFIG"] = dockerCtx
		}
		env["T12_ROLE_KIND"] = kind
		sessionEnv, err = agyrpc.PrepareSession(agyrpc.HomeSpec{
			ScratchHome: agyHome, RealHome: realHome, WorkerPrompt: d.AgyPrompt,
			BunBin: d.BunBin, GuardHookPath: d.AgyGuardHook, Skills: agySkills, Warn: d.Stderr,
		}, d.Environ, env)
		if err != nil {
			return failed("%s step failed: agy session: %v", role, err)
		}
		logFile := filepath.Join(agyHome, "agy.log")
		argv = agyrpc.Argv(d.AgyCmd, agyrpc.Options{Model: modelName, Thinking: thinking, SchemaPath: schemaPath, Settings: legacyAgySettings, LogFile: logFile})
		label = agyrpc.AuthLabel(sessionEnv, agyHome)
		startup = omprpc.DefaultStartupTimeout
	} else {
		opts := omprpc.Options{
			Profile: d.Omp.Profile, Model: modelName, Thinking: thinking, Tools: policy.Tools,
			SystemPrompt: d.Prompt, Extensions: []string{d.Guard},
			SessionDir: filepath.Join(d.Scratch, "sessions", session), MaxTime: strconv.Itoa(timeLeft),
			SkillsEnabled: len(mounts) > 0, Overlay: overlay,
		}
		argv = omprpc.Argv(d.Omp.Cmd, opts)
		sessionEnv = sandbox.WithEnv(d.Environ, env)
		startup = omprpc.DefaultStartupTimeout
	}
	meta, err := metaLine(pins, modelName, thinking)
	if err == nil {
		err = os.WriteFile(transcript, meta, 0o600)
	}
	if err != nil {
		return failed("%s step failed: transcript: %v", role, err)
	}

	laneName := role
	if row.Unit != "" {
		laneName = row.Unit
	}
	pid, workerLog := d.runs.dispatchStart(d.RunsDir, d.Now(), laneName, issueNumberFromRun(record, taskID))

	var accepted []string
	calls := 0
	onCall := func(tool string, arguments map[string]any) (bool, string, bool) {
		if now, moved := d.reviewGone(taskID, row); moved {
			return false, fmt.Sprintf("the run moved on while you worked (next: %s); %s was not recorded and this session ends", now, tool), true
		}
		left, err := d.opsLeft(taskID)
		if err != nil {
			return false, err.Error(), false
		}
		if left < 1 {
			return false, fmt.Sprintf("no operations left in this run's budget; %s was not recorded", tool), false
		}
		var extra []string
		if tool == policy.PatchTool {
			var patch string
			var err error
			if policy.Blind {
				patch, err = d.Worktrees.Export(dest, blindBase, testGlobs)
			} else {
				patch, err = d.Worktrees.ExportFolders(dest, blindBase, stringList(context["skill_folders"]))
			}
			if err != nil {
				return false, err.Error(), false
			}
			patchPath := fmt.Sprintf("%s-call%d.patch", base, calls+1)
			if err := os.WriteFile(patchPath, []byte(patch), 0o600); err != nil {
				return false, err.Error(), false
			}
			extra = []string{"--patch", patchPath}
		}
		calls++
		callPath := fmt.Sprintf("%s-call%d.json", base, calls)
		call, err := store.Canonical(map[string]any{"tool": tool, "args": arguments})
		if err == nil {
			err = os.WriteFile(callPath, call, 0o600)
		}
		if err != nil {
			return false, err.Error(), false
		}
		args := []string{"act", "--home", d.Home.Dir, "--task-id", taskID, "--role", role, "--session", session,
			"--input", callPath, "--parsed-by", parsedHow, "--raw", transcript}
		args = append(append(args, extra...), unitArgs...)
		if runID != "" {
			args = append(args, "--run-id", runID)
		}
		act := d.t12(args...)
		if act.Code == 0 {
			accepted = append(accepted, strings.TrimSpace(act.Stdout))
			return true, accepted[len(accepted)-1], true
		}
		refusal := strings.TrimSpace(act.Stderr)
		if _, moved := d.reviewGone(taskID, row); moved {
			return false, refusal, true
		}
		return false, refusal, strings.Contains(refusal, Superseded)
	}
	prompt := ctxRes.Stdout
	if policy.Blind {
		if prompt, err = BlindPrompt(ctxRes.Stdout, context); err != nil {
			return failed("%s step failed: prompt: %v", role, err)
		}
	}
	began := d.Now()
	outcome := d.Session(omprpc.Spec{
		Argv: argv, Dir: cwd, Env: sessionEnv, Prompt: prompt, HostTools: hostTools,
		OnCall: onCall, MaxTurns: policy.MaxTurns, Timeout: time.Duration(timeLeft) * time.Second,
		Transcript: transcript, MaxRejections: omprpc.DefaultMaxRejections, MaxCost: d.Omp.MaxCost,
		Label: label, StartupTimeout: startup,
	})
	d.runs.dispatchEnd(d.RunsDir, d.Now(), pid, workerLog, transcript, outcome.Status, outcome.Detail)
	reportUsage(attempt, session, kind, d.Now().Sub(began), outcome.Usage)
	metrics.RecordSpan(d.sessionSpan(record, taskID, laneName, kind, session, modelName, began, d.Now(), outcome))
	if outcome.Status == omprpc.StatusAccepted && len(accepted) > 0 {
		return StepResult{Line: accepted[len(accepted)-1]}
	}
	return StepResult{Line: fmt.Sprintf("%s %s: %s", role, outcome.Status, outcome.Detail),
		RateLimited: outcome.Status == omprpc.StatusRateLimited}
}

func (d *Driver) removeBlind(dest string) {
	d.worktrees.Lock()
	defer d.worktrees.Unlock()
	if err := d.Worktrees.Remove(dest); err != nil {
		fmt.Fprintf(d.Stderr, "warning: blind worktree %s not removed: %v\n", dest, err)
	}
}

// reviewGone says a review session's step is no longer pending, and what is next instead. The
// reviewers run at once, so one reviewer's change request can take the run out of QC while the
// other still works; that one's calls are then about a step that is gone. Other steps never run
// beside their own run, so only reviews can go stale this way.
func (d *Driver) reviewGone(taskID string, row Row) (string, bool) {
	step := row.Next
	if row.Step != "" {
		step = row.Step
	}
	if row.Unit != "" || !strings.HasSuffix(step, ": review") {
		return "", false
	}
	record, err := d.record(taskID)
	if err != nil || slices.Contains(model.PendingReviews(record), step) {
		return "", false
	}
	return model.NextStep(record), true
}

// opsLeft is what is left of the run's operation budget.
func (d *Driver) opsLeft(taskID string) (int, error) {
	record, err := d.record(taskID)
	if err != nil {
		return 0, err
	}
	budgets := model.Obj(record["budgets"])
	return model.Int(budgets["op_limit"]) - model.Int(budgets["ops_used"]), nil
}
