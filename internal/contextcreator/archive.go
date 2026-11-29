package contextcreator

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
)

// ArchiveBranchOf is the branch that folds a merged change into the living specs.
func ArchiveBranchOf(id string) string { return "archive/" + id }

// Archive folds a merged change into the living specs: each spec delta of `<root>/changes/<id>` as it is on
// trunk is applied to `<root>/specs/<capability>/spec.md` (created when new), and the folder moves to
// `<root>/changes/archive/<UTC date>-<id>`. The result is one commit on the new branch archive/<id> from
// trunk; it is merged like any change. It refuses a change whose change folder commit is not in the history of
// trunk yet, and a delta whose MODIFIED or REMOVED requirement the living spec does not have.
func (e *Engine) Archive(id, repo, trunk string) error {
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
	if st.Status != StatusConfirmed || st.Confirmation == nil || !st.Confirmation.Done {
		return fmt.Errorf("conversation %s is %s: only a confirmed change can be archived", id, st.Status)
	}
	if repo == "" {
		repo = st.Repo
	}
	g, err := resolveRepo(e.git(""), repo)
	if err != nil {
		return err
	}
	if trunk == "" {
		trunk = st.Trunk
	}
	trunkCommit, err := g.revParse("refs/heads/" + trunk)
	if err != nil {
		return err
	}
	if !g.isAncestor(st.Confirmation.Commit, trunkCommit) {
		return fmt.Errorf("the change folder commit %s (branch %s) is not in the history of %s yet: merge %s into %s first, "+
			"with a merge commit, not a squash or rebase", short(st.Confirmation.Commit), st.Confirmation.Branch, trunk,
			st.Confirmation.Branch, trunk)
	}
	branch := ArchiveBranchOf(id)
	subject := "docs(specs): archive change " + id
	// commit is set when an earlier archive made the branch and could not save the state: it is reused.
	var commit string
	if g.branchExists(branch) {
		if commit, err = g.revParse("refs/heads/" + branch); err != nil {
			return err
		}
		if !g.holds(commit, subject, nil) {
			return fmt.Errorf("branch %s already exists in %s: nothing was changed", branch, g.dir)
		}
	}
	p := project{Name: st.Project, Root: st.Root, Named: st.Named}
	folderPath := p.rel("changes", id)
	entries, err := g.filesUnder(trunkCommit, folderPath)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("%s has no %s: the change folder is not there to archive", trunk, folderPath)
	}
	folder := change.New()
	for _, en := range entries {
		text, _, err := g.fileAt(trunkCommit, en.path)
		if err != nil {
			return err
		}
		folder.Set(strings.TrimPrefix(en.path, folderPath+"/"), text)
	}

	byCap := map[string][]change.Requirement{}
	var caps []string
	for _, r := range folder.Requirements() {
		if _, ok := byCap[r.Capability]; !ok {
			caps = append(caps, r.Capability)
		}
		byCap[r.Capability] = append(byCap[r.Capability], r)
	}
	put := map[string]string{}
	var problems []string
	for _, c := range caps {
		specPath := p.rel("specs", c, "spec.md")
		living, _, err := g.fileAt(trunkCommit, specPath)
		if err != nil {
			return err
		}
		folded, err := change.Fold(living, c, byCap[c])
		if err != nil {
			problems = append(problems, fmt.Sprintf("capability %s: %v", c, err))
			continue
		}
		put[specPath] = folded
	}
	if len(problems) > 0 {
		return fmt.Errorf("the change does not fold into the living specs, nothing was changed:\n- %s", strings.Join(problems, "\n- "))
	}

	now := e.Now()
	archived := p.rel("changes", "archive", now.UTC().Format("2006-01-02")+"-"+id)
	if commit != "" {
		if archived, err = archivedAt(g, commit, p.rel("changes", "archive"), id); err != nil {
			return err
		}
	} else {
		edit := tree{put: put, move: map[string]entry{}}
		for _, en := range entries {
			edit.remove = append(edit.remove, en.path)
			edit.move[path.Join(archived, strings.TrimPrefix(en.path, folderPath+"/"))] = en
		}
		message := fmt.Sprintf("%s\n\nFolds %s into the living specs of %s: %s.\n", subject, folderPath, st.Project, strings.Join(caps, ", "))
		if commit, err = g.commit(trunkCommit, edit, message); err != nil {
			return err
		}
		if err := g.createBranch(branch, commit); err != nil {
			return err
		}
	}
	st.Status = StatusArchived
	st.Archival = &Archival{Branch: branch, Commit: commit, Path: archived, At: now.UTC().Format(time.RFC3339)}
	if err := e.store.Save(st, now); err != nil {
		return err
	}
	e.printf("Archived %s on branch %s (%s, from %s).\n", id, branch, short(commit), trunk)
	for _, c := range caps {
		e.printf("  folded into %s\n", p.rel("specs", c, "spec.md"))
	}
	e.printf("  moved %s to %s\n", folderPath, archived)
	e.printf("Merge %s into %s like any change.\n", branch, trunk)
	return nil
}

// archivedAt is the folder an archive commit moved the change folder of conversation id to, under dir.
func archivedAt(g git, commit, dir, id string) (string, error) {
	entries, err := g.filesUnder(commit, dir)
	if err != nil {
		return "", err
	}
	for _, en := range entries {
		name, _, _ := strings.Cut(strings.TrimPrefix(en.path, dir+"/"), "/")
		if strings.HasSuffix(name, "-"+id) {
			return path.Join(dir, name), nil
		}
	}
	return "", fmt.Errorf("the archive branch holds no folder of %s under %s", id, dir)
}
