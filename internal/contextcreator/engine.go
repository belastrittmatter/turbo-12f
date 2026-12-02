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

const (
	DefaultMaxTurns = 30
	DefaultBuilders = 2
	DefaultProfile  = "t12-worker"
)

const (
	creatorModelTurns = 20
	builderModelTurns = 12
	sessionTimeout    = 20 * time.Minute
)

type Options struct {
	Home                     string
	DB                       *db.Client
	OmpCmd                   []string
	Profile, Model, Thinking string
	MaxCost                  *float64
	MaxTurns                 int
	Builders                 int
	RetryTokens              int
	RecentTurns              int
	GitHubAPI                string
}

type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Environ        []string
	Now            func() time.Time
	Session        func(omprpc.Spec) omprpc.Outcome
	Inputs         inputs.Options
}

type Engine struct {
	Options
	Env
	store Store
	hints bool
}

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

func NewID(now time.Time, request string) string {
	return "cc-" + now.UTC().Format("20060102T150405") + "-" + Slug(request)
}

type sessionFiles struct {
	system, overlay, transcript, sessionDir string
	name                                    string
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
	if data, err := os.ReadFile(files.transcript); err == nil && len(data) > 0 {
		if err := e.store.PutFile(st.ID, "sessions/"+files.name+".transcript.jsonl", data); err != nil {
			return outcome, err
		}
	}
	return outcome, nil
}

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

func (e *Engine) frameOf(st *State) (frame, project, error) {
	g := e.git(st.Repo)
	trunk, err := g.revParse("refs/heads/" + st.Trunk)
	if err != nil {
		return frame{}, project{}, err
	}
	p := project{Name: st.Project, Root: st.Root, Named: st.Named}
	fr, err := frameAt(g, trunk, p)
	return fr, p, err
}
