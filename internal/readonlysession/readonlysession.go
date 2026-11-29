package readonlysession

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

const (
	DefaultHarness    = project.DefaultHarness
	DefaultModel      = project.DefaultModel
	DefaultThinking   = project.DefaultThinking
	DefaultMaxTurns   = 30
	DefaultMaxCostUSD = 0.25
	DefaultTimeout    = 10 * time.Minute
)

type Options struct {
	Harness                  string
	AgyCmd, OmpCmd           []string
	Model, Thinking, Profile string
	MaxTurns                 int
	MaxCostUSD               float64
	MaxTokens                int
	Timeout                  time.Duration
	Environ                  []string
	RealHome                 string
	BunBin                   string
	Cage                     *sandbox.Lane
	Session                  func(omprpc.Spec) omprpc.Outcome
	NoCommands               bool
}

func (o Options) WithDefaults() Options {
	if o.Harness == "" {
		o.Harness = DefaultHarness
	}
	if len(o.AgyCmd) == 0 {
		o.AgyCmd = []string{"agy"}
	}
	if len(o.OmpCmd) == 0 {
		o.OmpCmd = []string{"omp"}
	}
	rm := project.NormalizeRoleModel(project.RoleModel{Harness: o.Harness, Model: o.Model, Thinking: o.Thinking})
	o.Model, o.Thinking = rm.Model, rm.Thinking
	if o.Profile == "" {
		o.Profile = omprpc.HostProfile()
	}
	if o.MaxTurns == 0 {
		o.MaxTurns = DefaultMaxTurns
	}
	if o.MaxCostUSD == 0 {
		o.MaxCostUSD = DefaultMaxCostUSD
	}
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Environ == nil {
		o.Environ = os.Environ()
	}
	return o
}

type Spec struct {
	Home              record.Home
	Request, Lane     string
	Worktree          string
	Role, ID          string
	ReportRole, Step  string
	Prompt            string
	Tool, Description string
	Args              schema.S
	Check             func(args map[string]any) (problem string)
	TestCommands      [][]string
	Skills            string
	Docs              bool
	AllowRead         []string
}

type Info struct {
	Harness       string               `json:"harness"`
	Model         string               `json:"model"`
	Transcript    string               `json:"transcript"`
	TranscriptRef *record.Ref          `json:"transcript_ref,omitempty"`
	Context       []record.ContextItem `json:"context"`
	Docs          []string             `json:"docs,omitempty"`
}

func createTranscriptFile(dir, id string) (string, error) {
	base := "transcript-" + id
	for n := 1; ; n++ {
		name := base + ".jsonl"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.jsonl", base, n)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return p, f.Close()
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
}

func Run(s Spec, o Options) (omprpc.Outcome, bool, Info, error) {
	o = o.WithDefaults()
	var skillItems []record.ContextItem
	if s.Skills != "" {
		text, items, err := skillmap.For(s.Skills)
		if err != nil {
			return omprpc.Outcome{}, false, Info{}, err
		}
		s.Prompt, skillItems = s.Prompt+text, items
	}
	scratch, err := os.MkdirTemp("", "t12-ro-")
	if err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	defer os.RemoveAll(scratch)
	laneDir := filepath.Join(s.Home.LaneDir(s.Request, s.Lane), s.Role)
	if err := os.MkdirAll(laneDir, 0o700); err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	transcript, err := createTranscriptFile(laneDir, s.ID)
	if err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	cmds := s.TestCommands
	if cmds == nil {
		cmds = [][]string{}
	}
	policy := map[string]any{"writable": []string{}, "no_tests": true, "test_commands": cmds, "confine": true}
	if s.Tool != "" {
		policy["allowed_tools"] = []string{s.Tool}
	}
	if len(s.AllowRead) > 0 {
		policy["allow_read"] = s.AllowRead
	}
	if o.NoCommands {
		policy["bash"] = "deny"
	} else {
		ask, err := approvals.GuardFor(s.Home, s.Request, s.Lane, s.Role, time.Now().Add(o.Timeout))
		if err != nil {
			return omprpc.Outcome{}, false, Info{}, err
		}
		defer approvals.EndSession(s.Home, ask)
		policy["approvals"] = ask
	}
	guard, err := json.Marshal(policy)
	if err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	guardPath := filepath.Join(scratch, "guard.json")
	if err := os.WriteFile(guardPath, guard, 0o600); err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	sessionID := s.Role + "-" + s.ID
	env := map[string]string{"T12_TASK_ID": s.Request, "T12_ROLE": s.Role, "T12_SESSION": sessionID, "T12_WORKTREE": s.Worktree,
		"T12_GUARD_POLICY": guardPath}
	spec := omprpc.Spec{Dir: s.Worktree, Prompt: s.Prompt, MaxTurns: o.MaxTurns, Timeout: o.Timeout, Transcript: transcript,
		MaxRejections: omprpc.DefaultMaxRejections}
	settings := ""
	switch {
	case o.Session != nil:
	case o.NoCommands:
		settings = agyrpc.Settings(nil, nil)
	default:
		if o.Cage == nil {
			return omprpc.Outcome{}, false, Info{}, fmt.Errorf("%s: no lane cage; the session's commands never run uncaged", s.Role)
		}
		cageEnv, st, err := agyrpc.CageSession(o.Cage.Exec(), s.Worktree, s.Home.Dir)
		if err != nil {
			return omprpc.Outcome{}, false, Info{}, fmt.Errorf("%s: %w", s.Role, err)
		}
		maps.Copy(env, cageEnv)
		settings = st
	}
	accepted := false
	spec.OnCall = func(tool string, args map[string]any) (bool, string, bool) {
		if tool != s.Tool {
			return false, fmt.Sprintf("the only answer is %s, not %q", s.Tool, tool), false
		}
		if vs := schema.Validate(s.Args, args); len(vs) > 0 {
			return false, "the call does not match the schema:\n" + schema.Message(vs), false
		}
		if problem := s.Check(args); problem != "" {
			return false, problem, false
		}
		accepted = true
		return true, "recorded", true
	}
	tools := []string{"read", "grep", "glob", "bash"}
	if o.NoCommands {
		tools = tools[:3]
	}
	hostTools := []map[string]any{{"name": s.Tool, "label": s.Tool, "description": s.Description, "parameters": s.Args}}
	maxCost := o.MaxCostUSD
	spec.MaxCost, spec.MaxTokens = &maxCost, o.MaxTokens
	env["T12_ROLE_KIND"] = s.Role
	cmd := o.OmpCmd
	if o.Harness == "agy" {
		cmd = o.AgyCmd
	}
	prep, err := workersession.Prepare(&spec, workersession.Config{
		Role:           s.Role,
		Harness:        o.Harness,
		Model:          o.Model,
		Thinking:       o.Thinking,
		ScratchDir:     scratch,
		ReadOnlyPrompt: true,
		AgyFinishNote:  fmt.Sprintf("\n\n## Answer tool\n\nCall `finish` with `{\"tool\": \"%s\", \"args\": {...}}`.\n", s.Tool),
		AgySchema:      schema.Object(map[string]any{"tool": schema.Enum(s.Tool), "args": s.Args}, "tool", "args"),
		AgySettings:    settings,
		Tools:          tools,
		HostTools:      hostTools,
		Env:            env,
		Environ:        o.Environ,
		Cmd:            cmd,
		OmpProfile:     o.Profile,
		Timeout:        o.Timeout,
		BunBin:         o.BunBin,
		RealHome:       o.RealHome,
		Docs:           s.Docs && o.Session == nil,
		DocsLog:        filepath.Join(scratch, "context7.jsonl"),
	})
	if err != nil {
		return omprpc.Outcome{}, false, Info{}, err
	}
	defer prep.Finish()
	run := o.Session
	if run == nil {
		run = prep.Run
	}
	tree := gitio.Tree{Dir: s.Worktree}
	var before []string
	watch := !o.NoCommands && tree.IsRepo()
	if watch {
		if before, err = tree.DirtyPaths(); err != nil {
			return omprpc.Outcome{}, false, Info{}, fmt.Errorf("%s: reading the worktree before the session: %w", s.Role, err)
		}
	}
	started := time.Now()
	outcome := run(spec)
	reportRole := s.ReportRole
	if reportRole == "" {
		reportRole = s.Role
	}
	schemaJSON, _ := json.Marshal(s.Args)
	info := Info{Harness: o.Harness, Model: o.Model, Transcript: transcript, Context: append([]record.ContextItem{
		record.ContextOf(s.Role+" prompt", []byte(s.Prompt)), record.ContextOf(s.Tool+" schema", schemaJSON)}, skillItems...),
		Docs: prep.Finish()}
	if s.Home.Dir != "" && s.Request != "" {
		raw, readErr := os.ReadFile(transcript)
		if readErr != nil && !os.IsNotExist(readErr) {
			return outcome, false, info, readErr
		}
		if len(raw) > 0 {
			raw = omprpc.TrimTranscript(raw, omprpc.MaxTranscriptBytes)
			ref, evErr := s.Home.Evidence(s.Request, s.Lane, reportRole, filepath.Base(transcript), raw)
			if evErr != nil {
				return outcome, false, info, evErr
			}
			info.TranscriptRef = &ref
		}
	}
	var guardErr error
	if watch {
		if err := guardTree(tree, before); err != nil {
			guardErr = fmt.Errorf("%s: %w", s.Role, err)
		}
	}
	if err := s.Home.SessionDone(s.Request, s.Lane, reportRole, s.Step,
		omprpc.SessionOf(sessionID, o.Harness, o.Model, started, time.Now(), outcome)); err != nil {
		return outcome, false, info, err
	}
	if guardErr != nil {
		return outcome, false, info, guardErr
	}
	return outcome, accepted && outcome.Status == omprpc.StatusAccepted, info, nil
}

func guardTree(tree gitio.Tree, before []string) error {
	after, err := tree.DirtyPaths()
	if err != nil {
		return fmt.Errorf("reading the worktree after the session: %w", err)
	}
	changed := slices.DeleteFunc(slices.Clone(after), func(p string) bool { return slices.Contains(before, p) })
	for _, p := range before {
		if !slices.Contains(after, p) {
			changed = append(changed, p)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	slices.Sort(changed)
	named := strings.Join(changed, ", ")
	if len(before) > 0 {
		return fmt.Errorf("a read-only session changed the worktree (%s); it was already dirty, so nothing was restored", named)
	}
	if _, err := gitio.Run(tree.Dir, "reset", "--hard"); err != nil {
		return fmt.Errorf("a read-only session changed the worktree (%s) and it could not be restored: %w", named, err)
	}
	if _, err := gitio.Run(tree.Dir, "clean", "-fd"); err != nil {
		return fmt.Errorf("a read-only session changed the worktree (%s) and it could not be restored: %w", named, err)
	}
	return fmt.Errorf("a read-only session changed the worktree (%s); the changes were undone", named)
}

func Cost(o Options, out omprpc.Outcome, started time.Time) record.Cost {
	o = o.WithDefaults()
	c := record.Cost{Harness: o.Harness, Model: o.Model, Thinking: o.Thinking, Seconds: time.Since(started).Seconds()}
	for i, u := range out.Usage {
		if i == 0 && u.Model != "" && u.Model != "unknown" {
			c.Model = u.Model
		}
		c.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		c.USD += u.CostUSD
	}
	rm := project.SplitAgyRoleModel(project.RoleModel{Harness: c.Harness, Model: c.Model, Thinking: c.Thinking})
	c.Model, c.Thinking = rm.Model, rm.Thinking
	return c
}
