package contextcreator

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/inputs"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// Defaults of the flags.
const (
	DefaultMaxTurns = 30
	DefaultBuilders = 2
	DefaultProfile  = "t12-worker"
)

// Limits of one omp session: the model's own turns (a refused call and its retry take some) and the wall clock.
const (
	creatorModelTurns = 20
	builderModelTurns = 12
	sessionTimeout    = 20 * time.Minute
)

// Options are the flags every command shares.
type Options struct {
	// Home is the state home's scratch folder; the conversations live in the database (DB).
	Home string
	// DB is the database that holds the state home's config (the trunk `t12 init` bound).
	DB *db.Client
	// OmpCmd is the omp command, as words (`omp`, or `bunx omp`).
	OmpCmd                   []string
	Profile, Model, Thinking string
	// MaxCost is the most one omp session may spend, in USD; nil means no cap.
	MaxCost *float64
	// MaxTurns is the Context creator's turns per conversation: set on start, and on a later command it
	// replaces the stored number when it is greater than 0.
	MaxTurns int
	// Builders is how many builder sessions gate 4 runs; at least 2.
	Builders int
	// RetryTokens is the retries a conversation may spend on refused hand-overs and send-backs (default 3);
	// set on start, and on a later command it replaces the stored number when it is greater than 0.
	RetryTokens int
	// RecentTurns is how many of the last turns each turn's input shows in full (default 6); older turns are
	// read with the read_file tool as transcript.md.
	RecentTurns int
	// GitHubAPI is the GitHub API base URL; "" is the github-issues intake adapter's default. The token is
	// $GITHUB_TOKEN, as for that adapter.
	GitHubAPI string
}

// Env is everything a command reads from or writes to outside itself, so a test can pass fakes.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Environ is the environment omp and git run with.
	Environ []string
	// Now is the clock; it may be called from several goroutines at once, like Session.
	Now func() time.Time
	// Session runs one omp session; nil is omprpc.RunWorker. It may be called from several goroutines at once
	// (the builders run side by side).
	Session func(omprpc.Spec) omprpc.Outcome
	Inputs  inputs.Options
}

// Engine runs the conversations of one state home.
type Engine struct {
	Options
	Env
	store Store
	// hints is true when a command prints the next command to run (a script reading `reply`), false inside `chat`.
	hints bool
}

// NewEngine fills in the defaults of the options and the environment.
func NewEngine(o Options, env Env) *Engine {
	if len(o.OmpCmd) == 0 {
		o.OmpCmd = []string{"omp"}
	}
	if o.Profile == "" {
		o.Profile = DefaultProfile
	}
	if o.Builders == 0 {
		o.Builders = DefaultBuilders
	}
	if env.Now == nil {
		env.Now = time.Now
	}
	if env.Stdout == nil {
		env.Stdout = io.Discard
	}
	if env.Stderr == nil {
		env.Stderr = io.Discard
	}
	if env.Environ == nil {
		env.Environ = os.Environ()
	}
	if env.Session == nil {
		env.Session = omprpc.RunWorker
	}
	return &Engine{Options: o, Env: env, store: Store{DB: o.DB, Home: o.Home}, hints: true}
}

func (e *Engine) getenv(key string) string {
	prefix := key + "="
	for _, v := range slices.Backward(e.Environ) {
		if strings.HasPrefix(v, prefix) {
			return v[len(prefix):]
		}
	}
	return ""
}

func (e *Engine) git(repo string) git { return git{dir: repo, environ: e.Environ} }

func (e *Engine) printf(format string, args ...any) { fmt.Fprintf(e.Stdout, format, args...) }

// DefaultRecentTurns is how many of the last turns each turn's input shows in full.
const DefaultRecentTurns = 6

func (e *Engine) recentTurns() int {
	if e.RecentTurns > 0 {
		return e.RecentTurns
	}
	return DefaultRecentTurns
}

func (e *Engine) checkOptions() error {
	if e.RetryTokens < 0 {
		return fmt.Errorf("--retry-tokens must not be negative")
	}
	if e.RecentTurns < 0 {
		return fmt.Errorf("--recent-turns must not be negative")
	}
	if e.Home == "" {
		return fmt.Errorf("--home is required")
	}
	if e.Builders < 2 {
		return fmt.Errorf("--builders must be at least 2: gate 4 compares the work of several builders")
	}
	if e.MaxTurns < 0 {
		return fmt.Errorf("--max-turns must not be negative")
	}
	return nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slug is the part of a conversation id that comes from the request: lower case letters, digits and `-`, up to
// 40 characters, cut at a word.
func Slug(request string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(request), "-"), "-")
	if len(s) > 40 {
		s = s[:40]
		if i := strings.LastIndex(s, "-"); i > 10 {
			s = s[:i]
		}
		s = strings.Trim(s, "-")
	}
	if s == "" {
		s = "request"
	}
	return s
}

// NewID is `cc-<UTC yyyymmddThhmmss>-<slug of the request>`.
func NewID(now time.Time, request string) string {
	return "cc-" + now.UTC().Format("20060102T150405") + "-" + Slug(request)
}

// sessionFiles are the files of one omp session under the conversation's folder.
type sessionFiles struct {
	system, overlay, transcript, sessionDir string
	// name is the session's name, under which its transcript is kept with the conversation.
	name string
}

func (e *Engine) sessionFiles(st *State, kind string) (sessionFiles, error) {
	st.Sessions++
	dir := filepath.Join(e.store.Dir(st.ID), "sessions")
	base := filepath.Join(dir, fmt.Sprintf("%03d-%s", st.Sessions, kind))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return sessionFiles{}, err
	}
	return sessionFiles{system: base + ".system.md", overlay: base + ".omp.yml", transcript: base + ".transcript.jsonl",
		sessionDir: base + ".omp", name: filepath.Base(base)}, nil
}

// run starts one omp session: no built-in tools, the system prompt of the role, one host tool, and the given
// judge of its calls. The session's usage is added to the state by the caller.
func (e *Engine) run(st *State, files sessionFiles, systemFile, prompt string, tools []map[string]any, onCall omprpc.OnCall,
	modelTurns int) (omprpc.Outcome, error) {
	system, err := embedded(systemFile)
	if err != nil {
		return omprpc.Outcome{}, err
	}
	work := filepath.Join(e.store.Dir(st.ID), "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		return omprpc.Outcome{}, err
	}
	if err := os.WriteFile(files.system, []byte(system), 0o600); err != nil {
		return omprpc.Outcome{}, err
	}
	if err := omprpc.WriteOverlay(files.overlay, nil); err != nil {
		return omprpc.Outcome{}, err
	}
	argv := omprpc.Argv(e.OmpCmd, omprpc.Options{Profile: e.Profile, Model: e.Model, Thinking: e.Thinking,
		SystemPrompt: files.system, SessionDir: files.sessionDir, Overlay: files.overlay,
		MaxTime: fmt.Sprint(int(sessionTimeout.Seconds()))})
	outcome := e.Session(omprpc.Spec{
		Argv: argv, Dir: work, Env: e.Environ, Prompt: prompt, HostTools: tools, OnCall: onCall,
		MaxTurns: modelTurns, Timeout: sessionTimeout, Transcript: files.transcript,
		MaxRejections: omprpc.DefaultMaxRejections, MaxCost: e.MaxCost,
	})
	// The session's folder is scratch; its transcript is kept with the conversation.
	if data, err := os.ReadFile(files.transcript); err == nil && len(data) > 0 {
		if err := e.store.PutFile(st.ID, "sessions/"+files.name+".transcript.jsonl", data); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

// attachments are the converted input files as the prompts show them.
func (e *Engine) attachments(st *State) ([]namedText, error) {
	var out []namedText
	for _, in := range st.Inputs {
		if in.Binary {
			continue
		}
		b, ok, err := e.store.File(st.ID, "inputs/"+in.Stored)
		if err == nil && !ok {
			err = errors.New("the stored input is missing")
		}
		if err != nil {
			return nil, fmt.Errorf("conversation %s: input %s: %v", st.ID, in.Name, err)
		}
		out = append(out, namedText{name: in.Name, text: string(b)})
	}
	return out, nil
}

// frameOf reads the project frame and the living specs of the conversation's project at its trunk.
func (e *Engine) frameOf(st *State) (frame, project, error) {
	if st.Source != nil && st.Source.Kind == SourceBench {
		return e.benchFrame(st)
	}
	g := e.git(st.Repo)
	trunk, err := g.revParse("refs/heads/" + st.Trunk)
	if err != nil {
		return frame{}, project{}, err
	}
	p := project{Name: st.Project, Root: st.Root, Named: st.Named}
	fr, err := frameAt(g, trunk, p)
	return fr, p, err
}
