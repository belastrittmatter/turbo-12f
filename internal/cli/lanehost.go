package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

var _ tdd.LaneHost = stepHost{}

// integration is what an integrating host started from: the run record as it loaded it, the phase
// it was in and the lane records it was given. saveWith carries only what the merge changed since
// onto the records other commands may have changed under it (model.ApplyChanges).
type integration struct {
	phase string
	run   model.Run
	lanes map[string]map[string]any
}

// integratingHost is the host of the one merging lanes into run, which it has just loaded.
func integratingHost(e env, home record.Home, run model.Run) stepHost {
	return stepHost{env: e, home: home, run: run,
		base: &integration{phase: model.Str(run["phase"]), run: model.Clone(run), lanes: map[string]map[string]any{}}}
}

// runMoved is why a command that read the run earlier may not record into it now: the run was
// superseded, or halted or finished. phase is the one an integrator started in, "" for a lane command.
func runMoved(fresh, loaded model.Run, phase string) error {
	now := model.Str(fresh["phase"])
	switch {
	case fresh["run_id"] != loaded["run_id"]:
		return fmt.Errorf("run %s was superseded by %s; nothing was recorded", profile.Repr(model.Str(loaded["run_id"])), profile.Repr(model.Str(fresh["run_id"])))
	case phase != "" && now != phase:
		return fmt.Errorf("run moved to %s while integrating; nothing was recorded", profile.Repr(now))
	case phase == "" && (now == "paused" || now == "stopped" || now == "local-verified"):
		return fmt.Errorf("run moved to %s while the lane worked; nothing was recorded", profile.Repr(now))
	}
	return nil
}

func (h stepHost) Home() string { return h.home.Dir }

// SaveLanes persists the run, the lane records and one event. A lane host takes no other lane than
// its own: it saves its record, and the run only gets the event and the lane's row.
func (h stepHost) SaveLanes(event string, detail map[string]any, lanes ...map[string]any) error {
	return h.saveWith(nil, event, detail, lanes...)
}

// saveWith is SaveLanes, with mutate applied to the run first (a session bound by an act).
func (h stepHost) saveWith(mutate func(model.Run) error, event string, detail map[string]any, lanes ...map[string]any) error {
	taskID := model.TaskID(h.run)
	switch {
	case h.lane != nil:
		return model.WithRunLock(h.home, taskID, func() error {
			fresh, err := model.LoadRun(h.home, taskID)
			if err != nil {
				return err
			}
			if err := runMoved(fresh, h.run, ""); err != nil {
				return err
			}
			if mutate != nil {
				if err := mutate(fresh); err != nil {
					return err
				}
			}
			model.SyncLaneRow(fresh, h.lane)
			if err := model.SaveRun(h.home, fresh); err != nil {
				return err
			}
			if err := model.SaveLane(h.home, taskID, h.lane); err != nil {
				return err
			}
			_, err = model.AppendEvent(h.home, fresh, event, withUnit(detail, model.Str(h.lane["unit"])))
			return err
		})
	case h.base != nil:
		return model.WithRunLock(h.home, taskID, func() error {
			fresh, err := model.LoadRun(h.home, taskID)
			if err != nil {
				return err
			}
			if err := runMoved(fresh, h.run, h.base.phase); err != nil {
				return err
			}
			if mutate != nil {
				if err := mutate(fresh); err != nil {
					return err
				}
			}
			model.ApplyChanges(fresh, h.base.run, h.run)
			// shortcut: a grant to a lane a human raised meanwhile keeps the human's limit and the pool stays debited; upgrade when pool accounting must be exact
			for _, lane := range lanes {
				unit := model.Str(lane["unit"])
				if was, ok := h.base.lanes[unit]; ok {
					cur, err := model.LoadLane(h.home, taskID, unit)
					if err != nil {
						return err
					}
					model.ApplyChanges(cur, was, lane)
					clear(lane)
					maps.Copy(lane, cur)
				}
				model.SyncLaneRow(fresh, lane)
				if err := model.SaveLane(h.home, taskID, lane); err != nil {
					return err
				}
			}
			if err := model.SaveRun(h.home, fresh); err != nil {
				return err
			}
			if _, err := model.AppendEvent(h.home, fresh, event, detail); err != nil {
				return err
			}
			clear(h.run)
			maps.Copy(h.run, fresh)
			h.base.phase, h.base.run = model.Str(h.run["phase"]), model.Clone(h.run)
			for _, lane := range lanes {
				h.base.lanes[model.Str(lane["unit"])] = model.Clone(lane)
			}
			return nil
		})
	}
	if mutate != nil {
		if err := mutate(h.run); err != nil {
			return err
		}
	}
	for _, lane := range lanes {
		model.SyncLaneRow(h.run, lane)
		if err := model.SaveLane(h.home, taskID, lane); err != nil {
			return err
		}
	}
	if err := model.SaveRun(h.home, h.run); err != nil {
		return err
	}
	_, err := model.AppendEvent(h.home, h.run, event, detail)
	return err
}

func withUnit(detail map[string]any, unit string) map[string]any {
	out := map[string]any{"unit": unit}
	maps.Copy(out, detail)
	return out
}

// Lanes lists the lane records. An integrating host remembers each as it read it: the base of
// the changes saveWith later carries onto the lane's current record.
func (h stepHost) Lanes() ([]map[string]any, error) {
	lanes, err := model.ListLanes(h.home, model.TaskID(h.run))
	out := make([]map[string]any, len(lanes))
	for i, l := range lanes {
		out[i] = l
		if h.base != nil {
			h.base.lanes[model.Str(l["unit"])] = model.Clone(map[string]any(l))
		}
	}
	return out, err
}

func (h stepHost) LaneRepo(lane map[string]any) tdd.Repo { return h.Trees(model.Str(lane["worktree"])) }

func (h stepHost) WriteEvidence(name string, data []byte) (map[string]any, error) {
	return evidence.Write(h.home, model.TaskID(h.run), name, data)
}

// StartLane forks the lane's branch and worktree from the integration tip. A stale branch or
// worktree a crashed analyzer step left is replaced: nothing has used it. The declared
// dependencies are linked in without showing in git.
func (h stepHost) StartLane(lane map[string]any, fork string) error {
	repo := model.Str(h.run["worktree"])
	worktree, branch := model.Str(lane["worktree"]), model.Str(lane["branch"])
	if err := h.Git.RemoveWorktreeForce(repo, worktree); err != nil {
		return err
	}
	if h.Git.BranchExists(repo, branch) {
		if err := h.Git.DeleteBranch(repo, branch); err != nil {
			return err
		}
	}
	if err := h.Git.AddWorktree(repo, worktree, branch, fork); err != nil {
		return err
	}
	return h.linkLaneDeps(repo, worktree, fork)
}

func (h stepHost) linkLaneDeps(repo, worktree, fork string) error {
	tree := h.Trees(repo)
	for _, dep := range model.StringList(h.run["verify_deps"]) {
		source, target := filepath.Join(repo, dep), filepath.Join(worktree, dep)
		if _, err := os.Stat(source); err != nil {
			continue
		}
		if _, err := os.Lstat(target); err == nil || tree.ExistsAt(fork, dep) {
			return fmt.Errorf("declared dependency %s is tracked in the commit; verify_deps must name untracked paths", dep)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		resolved, err := filepath.EvalSymlinks(source)
		if err != nil {
			return err
		}
		if err := os.Symlink(resolved, target); err != nil {
			return err
		}
		if err := excludeFromGit(repo, dep); err != nil {
			return err
		}
	}
	return nil
}

// excludeFromGit hides a path from git status in every worktree of the repository.
func excludeFromGit(repo, dep string) error {
	common, err := gitio.Run(repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	exclude := filepath.Join(common, "info", "exclude")
	entry := "/" + strings.Trim(dep, "/")
	text, err := os.ReadFile(exclude)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if slices.Contains(strings.Split(string(text), "\n"), entry) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	lead := ""
	if len(text) > 0 && !strings.HasSuffix(string(text), "\n") {
		lead = "\n"
	}
	_, err = f.WriteString(lead + entry + "\n")
	return err
}
