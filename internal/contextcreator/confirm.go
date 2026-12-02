package contextcreator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const SourceAdapter = "context"

const maxCriteria = 10

type TaskFile struct {
	ID                 string     `json:"id"`
	Title              string     `json:"title"`
	Project            string     `json:"project,omitempty"`
	Base               string     `json:"base"`
	DependsOn          []string   `json:"depends_on,omitempty"`
	AcceptanceCriteria []string   `json:"acceptance_criteria"`
	Source             TaskSource `json:"source"`
}

type TaskSource struct {
	Adapter string `json:"adapter"`
	Ref     string `json:"ref"`
}

var unsafeID = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func BranchOf(id string) string { return "changes/" + id }

func Tasks(id, projectName string, named bool, folder *change.Folder) (tasks []TaskFile, notes []string, err error) {
	proposal := folder.Files["proposal.md"]
	byCap := map[string][]change.Requirement{}
	var specCaps []string
	for _, r := range folder.Requirements() {
		if _, seen := byCap[r.Capability]; !seen {
			specCaps = append(specCaps, r.Capability)
		}
		byCap[r.Capability] = append(byCap[r.Capability], r)
	}
	order := change.Capabilities(proposal)
	for _, c := range order {
		if _, ok := byCap[c]; !ok {
			notes = append(notes, fmt.Sprintf("capability %s is in proposal.md but has no spec delta: no task for it", c))
		}
	}
	for _, c := range specCaps {
		listed := false
		for _, o := range order {
			listed = listed || o == c
		}
		if !listed {
			order = append(order, c)
			notes = append(notes, fmt.Sprintf("capability %s has a spec delta but is not listed in proposal.md: its task comes last", c))
		}
	}
	used := map[string]bool{}
	add := func(capability, summary string, criteria []string) error {
		name := strings.Trim(unsafeID.ReplaceAllString(capability, "-"), "-")
		if name == "" {
			name = "change"
		}
		taskID := id + "-" + name
		for n := 2; used[taskID]; n++ {
			taskID = fmt.Sprintf("%s-%s-%d", id, name, n)
		}
		used[taskID] = true
		if err := model.CheckID("task", taskID); err != nil {
			return err
		}
		t := TaskFile{ID: taskID, Title: title(capability, summary), Base: BranchOf(id), AcceptanceCriteria: criteria,
			Source: TaskSource{Adapter: SourceAdapter, Ref: id}}
		if len(tasks) > 0 {
			t.DependsOn = []string{tasks[len(tasks)-1].ID}
		}
		if named {
			t.Project = projectName
		}
		if len(criteria) > maxCriteria {
			notes = append(notes, fmt.Sprintf("task %s has %d acceptance criteria; docs/spec-standard.md asks for at most %d per task", taskID, len(criteria), maxCriteria))
		}
		tasks = append(tasks, t)
		return nil
	}
	for _, c := range order {
		reqs := byCap[c]
		criteria := change.Criteria(reqs)
		if len(criteria) == 0 {
			if len(reqs) > 0 {
				notes = append(notes, fmt.Sprintf("capability %s has no scenario to test: no task for it", c))
			}
			continue
		}
		summary := change.CapabilityLine(proposal, c)
		if summary == "" {
			summary = reqs[0].Name
		}
		if err := add(c, summary, criteria); err != nil {
			return nil, nil, err
		}
	}
	if len(tasks) == 0 {
		if !folder.SkipSpecs() {
			return nil, nil, errors.New("the change folder has no requirement with a scenario and is not marked skip_specs: there is nothing to build")
		}
		wc := change.WhatChanges(folder.Files["proposal.md"])
		summary := "no behaviour changes"
		if len(wc) > 0 {
			summary = wc[0]
		}
		if err := add("change", summary, change.SkipSpecsCriteria(id, proposal)); err != nil {
			return nil, nil, err
		}
	}
	return tasks, notes, nil
}

func title(capability, summary string) string {
	t := capability + ": " + summary
	if utf8.RuneCountInString(t) > 120 {
		t = string([]rune(t)[:117]) + "..."
	}
	return t
}

func (e *Engine) Confirm(id, queue, base string, override bool) error {
	if e.Home == "" {
		return errors.New("--home is required")
	}
	unlock, err := e.store.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	if st.Status != StatusReady {
		return fmt.Errorf("conversation %s is %s: only a ready conversation can be confirmed", id, st.Status)
	}
	g := e.git(st.Repo)
	if st.Source != nil && st.Source.Kind == SourceGitHub {
		if st.AcceptedBy != st.Opener && !override {
			return fmt.Errorf("only the person who opened conversation %s (%s) can confirm it, and the hand-over was accepted by %q; "+
				"to confirm for them anyway, pass --as-opener-override", id, st.Opener, st.AcceptedBy)
		}
	} else if who := g.identity(e.getenv); who != st.Opener && !override {
		return fmt.Errorf("only the person who opened conversation %s (%s) can confirm it; you are %s; "+
			"to confirm for them anyway, pass --as-opener-override", id, st.Opener, who)
	}
	if c := st.Confirmation; c != nil {
		base = c.Base
	} else if base == "" {
		base = st.Trunk
	}
	baseCommit, err := g.revParse(base)
	if err != nil {
		return err
	}
	folder, err := e.readDraft(st)
	if err != nil {
		return err
	}
	if g := change.Check(folder, st.FirstRun); !g.Passed() {
		return fmt.Errorf("the draft no longer passes gates 1 to 3: %s", strings.Join(g.Failures, "; "))
	}
	tasks, notes, err := Tasks(st.ID, st.Project, st.Named, folder)
	if err != nil {
		return err
	}
	if queue == "" {
		queue = filepath.Join(e.Home, "queue")
	}
	if queue, err = filepath.Abs(queue); err != nil {
		return err
	}
	p := project{Name: st.Project, Root: st.Root, Named: st.Named}
	branch := BranchOf(id)
	now := e.Now()
	paths, commit, err := e.makeChangeBranch(st, g, p, folder, branch, base, baseCommit, now)
	if err != nil {
		return err
	}
	var written []string
	for _, t := range tasks {
		file := filepath.Join(queue, t.ID+".json")
		if err := writeTaskFile(file, t); err != nil {
			return err
		}
		written = append(written, file)
	}
	st.Status, st.PausedFor, st.Next = StatusConfirmed, "", ""
	st.Confirmation = &Confirmation{Branch: branch, Commit: commit, Base: base, Queue: queue, Tasks: written, Done: true,
		At: now.UTC().Format(time.RFC3339)}
	if err := e.store.Save(st, now); err != nil {
		return err
	}
	e.printf("Confirmed %s.\nBranch %s (%s, from %s) holds:\n", id, branch, short(commit), base)
	for _, p := range paths {
		e.printf("  %s\n", p)
	}
	e.printf("Task files in %s:\n", queue)
	for i, f := range written {
		e.printf("  %s (%d acceptance criteria)\n", f, len(tasks[i].AcceptanceCriteria))
	}
	for _, n := range notes {
		e.printf("Note: %s\n", n)
	}
	e.printf("Next: t12-queue --home %s --queue %s\n", e.Home, queue)
	e.printf("Merge %s like any change; after it is in %s: t12-cc archive --home %s --id %s --repo %s\n", branch, st.Trunk, e.Home, id, st.Repo)
	return nil
}

func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func (e *Engine) makeChangeBranch(st *State, g git, p project, folder *change.Folder, branch, base, baseCommit string, now time.Time) ([]string, string, error) {
	var paths []string
	put := map[string]string{}
	for _, f := range folder.Paths() {
		switch {
		case f == "project.md" && st.FirstRun:
			put[p.rel("specs", "project.md")] = folder.Files[f]
			paths = append(paths, p.rel("specs", "project.md"))
		case f == "project.md":
			e.printf("Note: project.md in the folder is left out: the project frame already exists\n")
		default:
			put[p.rel("changes", st.ID, f)] = folder.Files[f]
			paths = append(paths, p.rel("changes", st.ID, f))
		}
	}
	subject := "feat(context): change folder " + st.ID
	if g.branchExists(branch) {
		tip, err := g.revParse("refs/heads/" + branch)
		if err != nil {
			return nil, "", err
		}
		switch c := st.Confirmation; {
		case c != nil && tip != c.Commit:
			return nil, "", fmt.Errorf("branch %s moved since this conversation made it (it was %s, it is %s): "+
				"nothing was changed; check the branch by hand", branch, short(c.Commit), short(tip))
		case c == nil && !g.holds(tip, subject, put):
			return nil, "", fmt.Errorf("branch %s already exists in %s: nothing was changed", branch, st.Repo)
		case c == nil:
			st.Confirmation = &Confirmation{Branch: branch, Commit: tip, Base: base, At: now.UTC().Format(time.RFC3339)}
			if err := e.store.Save(st, now); err != nil {
				return nil, "", err
			}
		}
		return paths, tip, nil
	}
	if st.FirstRun {
		fr, err := frameAt(g, baseCommit, p)
		if err != nil {
			return nil, "", err
		}
		if fr.Has {
			return nil, "", fmt.Errorf("%s now exists on %s, so this first-run conversation's project frame would overwrite it: "+
				"start a new conversation", p.rel("specs", "project.md"), base)
		}
	}
	message := fmt.Sprintf("%s\n\nConversation %s of project %s, opened by %s.\n", subject, st.ID, st.Project, st.Opener)
	commit, err := g.commit(baseCommit, tree{put: put}, message)
	if err != nil {
		return nil, "", err
	}
	if err := g.createBranch(branch, commit); err != nil {
		return nil, "", err
	}
	st.Confirmation = &Confirmation{Branch: branch, Commit: commit, Base: base, At: now.UTC().Format(time.RFC3339)}
	if err := e.store.Save(st, now); err != nil {
		return nil, "", err
	}
	return paths, commit, nil
}

func writeTaskFile(file string, t TaskFile) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if old, err := os.ReadFile(file); err == nil {
		if bytes.Equal(old, data) {
			return nil
		}
		return fmt.Errorf("the queue already has a different %s: remove it or use another --queue", file)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return store.AtomicWrite(file, data, 0o644)
}
