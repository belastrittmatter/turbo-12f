package drive

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

const Superseded = "was superseded; its output is not accepted"

var Deterministic = []string{"tdd-step", "check", "qc"}

var Forges = map[string]struct{ Verb, TokenVar string }{
	"github":    {"create-pr", "GITHUB_TOKEN"},
	"gitlab":    {"create-mr", "GITLAB_TOKEN"},
	"bitbucket": {"create-pr", "BITBUCKET_TOKEN"},
}

type OmpConfig struct {
	Cmd          []string
	Profile      string
	Model        string
	MaxCost      *float64
	SkillsCache  string
	RoleModels   map[string]string
	RoleThinking map[string]string
}

func (o OmpConfig) ModelFor(role string) string {
	if m, ok := o.RoleModels[role]; ok {
		return m
	}
	return o.Model
}

func (o OmpConfig) ThinkingFor(role string) string { return o.RoleThinking[role] }

type Worktrees interface {
	Blind(worktree, dest string, hidden []string) (base string, err error)
	Export(dest, base string, hidden []string) (patch string, err error)
	ExportFolders(dest, base string, folders []string) (patch string, err error)
	Remove(dest string) error
}

type osWorktrees struct{}

func (osWorktrees) Blind(worktree, dest string, hidden []string) (string, error) {
	return workspace.BlindWorktree(worktree, dest, hidden)
}

func (osWorktrees) Export(dest, base string, hidden []string) (string, error) {
	return workspace.ExportPatch(dest, base, hidden)
}

func (osWorktrees) ExportFolders(dest, base string, folders []string) (string, error) {
	return workspace.ExportFolders(dest, base, folders)
}

func (osWorktrees) Remove(dest string) error { return workspace.Remove(dest) }

type Driver struct {
	Home                    record.Home
	Queue                   string
	MaxActive               int
	NotifyCmd               []string
	Omp                     OmpConfig
	Harness                 string
	AgyCmd                  []string
	BunBin                  string
	RealHome                string
	RunsDir                 string
	BinDir                  string
	Scratch, Guard, Prompt  string
	AgyGuardHook, AgyPrompt string

	LaneCap                 int
	BackoffBase, BackoffMax float64

	Cmd          Commander
	Worktrees    Worktrees
	Session      func(omprpc.Spec) omprpc.Outcome
	Getenv       func(string) string
	Environ      []string
	Sleep        func(time.Duration)
	Now          func() time.Time
	NewSessionID func() string
	Stdout       io.Writer
	Stderr       io.Writer

	// worktrees serialises blind worktree creation and removal: concurrent `git worktree add`
	// and `prune` in one repository race.
	worktrees sync.Mutex
	runs      runsLogger
}

func New(home record.Home, omp OmpConfig, binDir, scratch string) *Driver {
	return &Driver{
		Home: home, Harness: "omp", AgyCmd: []string{"agy"}, Omp: omp, BinDir: binDir, Scratch: scratch,
		MaxActive: 1, LaneCap: LaneCap, BackoffBase: BackoffBaseS, BackoffMax: BackoffMaxS,
		Cmd: OSCommander{}, Worktrees: osWorktrees{}, Session: omprpc.RunWorker,
		Getenv: os.Getenv, Environ: os.Environ(), Sleep: time.Sleep, Now: time.Now,
		NewSessionID: randomHex, Stdout: os.Stdout, Stderr: os.Stderr,
	}
}

func randomHex() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func (d *Driver) bin(name string) string { return filepath.Join(d.BinDir, name) }

func (d *Driver) record(taskID string) (model.Run, error) { return model.ReadRun(d.Home, taskID) }

func (d *Driver) t12(args ...string) Result {
	res, err := d.Cmd.Run(append([]string{d.bin("t12")}, args...), "", 0)
	if err != nil {
		res.Code, res.Stderr = -1, err.Error()
	}
	return res
}

func (d *Driver) Rows() ([]Row, error) {
	res := d.t12("board", "--home", d.Home.Dir, "--json")
	if res.Code != 0 {
		return nil, fmt.Errorf("board failed: %s", strings.TrimSpace(res.Stderr))
	}
	var rows []Row
	if err := store.Decode([]byte(res.Stdout), &rows); err != nil {
		return nil, fmt.Errorf("board failed: %w", err)
	}
	return rows, nil
}

func (d *Driver) Step(row Row) StepResult {
	head, _, _ := strings.Cut(row.Action(), ": ")
	for _, name := range Deterministic {
		if head == name {
			res := d.t12(append([]string{head, "--home", d.Home.Dir, "--task-id", row.TaskID}, row.UnitArgs()...)...)
			if res.Stdout != "" {
				return StepResult{Line: strings.TrimSpace(res.Stdout)}
			}
			return StepResult{Line: strings.TrimSpace(res.Stderr)}
		}
	}
	return d.workerStep(row, head)
}
