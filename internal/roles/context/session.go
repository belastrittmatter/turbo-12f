package rolecontext

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

func (o Options) harness() string {
	if o.Harness == "" {
		return project.HostRoleModel().Harness
	}
	return o.Harness
}

func (o Options) files() fs.FS {
	if o.Files != nil {
		return o.Files
	}
	return factory.Files
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func (o Options) environ() []string {
	if o.Environ != nil {
		return o.Environ
	}
	return os.Environ()
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return DefaultTimeout
}

func (o Options) modelTurns() int {
	if o.ModelTurns > 0 {
		return o.ModelTurns
	}
	return DefaultModelTurns
}

func (o Options) resolvedRole() project.RoleModel {
	host := project.HostRoleModel()
	h := o.Harness
	if h == "" {
		h = host.Harness
	}
	rm := project.SplitAgyRoleModel(project.RoleModel{Harness: h, Model: o.Model, Thinking: o.Thinking})
	if host.Harness == rm.Harness {
		if rm.Model == "" {
			rm.Model = host.Model
		}
		if rm.Thinking == "" {
			rm.Thinking = host.Thinking
		}
	}
	return project.NormalizeRoleModel(rm)
}

func (o Options) validate() error {
	switch o.harness() {
	case HarnessAgy, HarnessOmp, HarnessClaude:
		return nil
	}
	return fmt.Errorf("unknown harness %q: use agy, omp or claude", o.Harness)
}

func readFile(fsys fs.FS, name string) ([]byte, error) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("embedded file %s: %v", name, err)
	}
	return b, nil
}

type logAt struct {
	home      record.Home
	req, step string
}

// sessionFilesPrefix is where a session's transcript is kept, as a file of the request, under the session's id.
const sessionFilesPrefix = "context/sessions"

// runSession runs one agent session in a scratch folder that is removed afterwards. id names the session
// ("001-turn", "spec-judge-2/judge"); its transcript is kept as the request's file context/sessions/<id>/transcript.jsonl.
func runSession(o Options, at logAt, k sessionKind, id, prompt string, images []omprpc.Image, onCall omprpc.OnCall) (omprpc.Outcome, error) {
	dir, err := os.MkdirTemp("", "t12-context-")
	if err != nil {
		return omprpc.Outcome{}, err
	}
	defer os.RemoveAll(dir)
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		return omprpc.Outcome{}, err
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return omprpc.Outcome{}, err
	}
	system, err := readFile(o.files(), k.prompt)
	if err != nil {
		return omprpc.Outcome{}, err
	}
	if k.skills != "" {
		text, _, err := skillmap.For(k.skills)
		if err != nil {
			return omprpc.Outcome{}, err
		}
		system = append(system, text...)
	}
	transcript := filepath.Join(dir, "transcript.jsonl")
	spec := omprpc.Spec{
		Dir: work, Prompt: prompt, Images: images, OnCall: onCall, MaxTurns: o.modelTurns(), Timeout: o.timeout(),
		Transcript: transcript, MaxRejections: max(k.rejections, omprpc.DefaultMaxRejections), MaxCost: o.MaxCost,
		Progress: o.Progress,
	}
	rm := o.resolvedRole()
	harness := rm.Harness
	if harness == "" {
		harness = HarnessOmp
	}
	started := o.now()
	var outcome omprpc.Outcome
	if o.DirectSession && o.Session != nil {
		spec.SystemPrompt = string(system)
		spec.HostTools = []map[string]any{k.hostTool()}
		outcome = o.Session(spec)
	} else {
		profile := o.Profile
		if profile == "" {
			profile = omprpc.HostProfile()
		}
		prep, err := workersession.Prepare(&spec, workersession.Config{
			Role:          Role,
			Harness:       harness,
			Model:         rm.Model,
			Thinking:      rm.Thinking,
			ScratchDir:    dir,
			Files:         o.files(),
			WorkerPrompt:  string(system),
			AgyFinishNote: fmt.Sprintf(agyFinish, k.tool),
			AgySchema:     k.agySchema(),
			HostTools:     []map[string]any{k.hostTool()},
			Env:           map[string]string{"T12_ROLE_KIND": Role, "T12_WORKTREE": work},
			Environ:       o.environ(),
			Cmd:           o.Cmd,
			OmpProfile:    profile,
			Timeout:       o.timeout(),
			BunBin:        o.BunBin,
			RealHome:      o.RealHome,
		})
		if err != nil {
			return omprpc.Outcome{}, err
		}
		defer prep.Finish()
		session := o.Session
		if session == nil {
			session = prep.Run
		}
		outcome = session(spec)
	}
	if data, err := os.ReadFile(transcript); err == nil && len(data) > 0 {
		if _, err := at.home.WriteFile(record.RequestScope(at.req), sessionFilesPrefix+"/"+id+"/transcript.jsonl", data); err != nil {
			return outcome, err
		}
	}
	return outcome, at.home.SessionDone(at.req, "", Role, at.step,
		omprpc.SessionOf(Role+"-"+strings.ReplaceAll(id, "/", "-"), rm.Harness, rm.Model, started, o.now(), outcome))
}

const agyFinish = "\n\n## How you answer\n\nFinish by calling the `finish` tool with `{\"tool\": \"%s\", \"args\": {...}}`. " +
	"That call is your whole answer; text you write outside it is not read. If the factory refuses your call, " +
	"you get a follow-up message saying why: fix only that and call `finish` again.\n"
