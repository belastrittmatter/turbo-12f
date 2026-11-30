package rolecontext

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const StagingBranch = project.DefaultStagingBranch

func Confirm(home record.Home, req, acceptor, repoDir string) (ConfirmResult, error) {
	var res ConfirmResult
	err := home.LockRequest(record.LockContext, req, func() error {
		var err error
		res, err = confirm(home, req, acceptor, repoDir)
		return err
	})
	return res, err
}

func confirm(home record.Home, req, acceptor, repoDir string) (ConfirmResult, error) {
	acceptor = strings.TrimSpace(acceptor)
	if acceptor == "" {
		return ConfirmResult{}, fmt.Errorf("confirm needs the name of the person who confirms")
	}
	st, err := loadState(home, req)
	if err != nil {
		return ConfirmResult{}, err
	}
	if st == nil {
		return ConfirmResult{}, fmt.Errorf("request %s has no conversation", req)
	}
	// A confirmation stands only while its spec is on the project's staging branch. One confirmed into a repo that
	// was lost (the cloud runner's scratch disk) is committed again into the new repo instead of reported as done.
	if c := st.Confirmed; c != nil && (st.Draft == nil || onStaging(repoDir, *st.Draft)) {
		return ConfirmResult{Request: req, ChangeID: c.ChangeID, Commit: c.Commit, Decision: c.Decision, CatalogueVersion: c.CatalogueVersion, Already: true}, nil
	}
	if st.Pending {
		return ConfirmResult{}, fmt.Errorf("the last answer has not been worked into the draft yet; run the turn again first")
	}
	if g := gateOf(st); g.Open {
		return ConfirmResult{}, fmt.Errorf("cannot confirm request %s: %s", req, g.Reason)
	}
	change := *st.Draft
	if len(change.Attachments) == 0 {
		change.Attachments = allAttachments(st)
	}
	files := spec.Files(change)
	var digest bytes.Buffer
	for _, f := range files {
		digest.WriteString(f.Path + "\x00" + f.Content + "\x00")
	}
	sum := sha256.Sum256(digest.Bytes())
	specHash := hex.EncodeToString(sum[:])

	if st.Project != nil && !onStaging(repoDir, change) {
		pc, err := loadProject(repoDir)
		if err != nil {
			return ConfirmResult{}, err
		}
		if err := reusedID(pc, change); err != nil {
			return ConfirmResult{}, fmt.Errorf("cannot confirm request %s: %v. Answer again so the plan gets new ids", req, err)
		}
	}

	decisionName := "confirm-" + change.ID
	existing, err := home.Decisions(req)
	if err != nil {
		return ConfirmResult{}, err
	}
	recorded := false
	for _, d := range existing {
		recorded = recorded || d.ID == decisionName
	}
	if !recorded {
		if _, err := home.WriteDecision(record.Decision{
			ID: decisionName, Request: req, Kind: "confirm",
			Question: "Start building change " + change.ID + " as the plain view describes it?",
			Options:  []string{"confirm", "not yet"}, Choice: "confirm",
			Reason: fmt.Sprintf("%s read the plain view and confirmed. Spec hash %s; catalogue %s version %d (sha256 %s).", acceptor, specHash[:16], st.ProjectType, st.CatalogueVersion, short16(st.CatalogueSHA256)),
			By:     "person:" + acceptor,
		}); err != nil {
			return ConfirmResult{}, err
		}
	}

	started := time.Now()
	staging := project.StagingBranchOf(repoDir)
	written, commit, err := commitSpec(repoDir, staging, change, fmt.Sprintf("spec(%s): %s", req, oneLineText(change.Title)),
		fmt.Sprintf("Change: %s\nConfirmed by: %s\nCatalogue: %s version %d, sha256 %s\nSpec hash: %s", change.ID, acceptor, st.ProjectType, st.CatalogueVersion, st.CatalogueSHA256, specHash))
	if err != nil {
		return ConfirmResult{}, fmt.Errorf("the spec files were not committed: %v", err)
	}

	specDetail := map[string]any{
		"change": change.ID, "draft": false, "commit": commit, "branch": staging, "files": written, "spec_hash": specHash,
	}
	if len(change.Attachments) > 0 {
		specDetail["attachments"] = change.Attachments
	}
	if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvSpecWritten, Detail: specDetail}); err != nil {
		return ConfirmResult{}, err
	}
	prefs, err := gitio.Exec.FileAt(repoDir, commit, ".t12/preferences.json")
	if err != nil {
		return ConfirmResult{}, err
	}
	confirmDetail := map[string]any{
		"change": change.ID, "by": acceptor, "decision": decisionName, "commit": commit,
		"catalogue": st.ProjectType, "catalogue_version": st.CatalogueVersion, "catalogue_sha256": st.CatalogueSHA256,
		"preferences_sha256": store.SHA256(prefs),
	}
	if len(change.Attachments) > 0 {
		confirmDetail["attachments"] = change.Attachments
	}
	if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvConfirmed, Detail: confirmDetail}); err != nil {
		return ConfirmResult{}, err
	}
	st.Confirmed = &confirmation{Acceptor: acceptor, Commit: commit, Decision: decisionName, CatalogueVersion: st.CatalogueVersion, ChangeID: change.ID}
	if err := saveState(home, req, st); err != nil {
		return ConfirmResult{}, err
	}
	ended := time.Now()
	if _, err := home.WriteReport(record.RoleReport{
		Role: Role, Request: req, Step: "confirm", Verdict: record.Pass,
		Did:     []string{"Checked the start gate: every must-have given, draft passes the spec lint", "Recorded " + acceptor + "'s confirmation as decision " + decisionName},
		Done:    []string{fmt.Sprintf("Committed %d spec files on %s: %s", len(written), staging, commit[:min(12, len(commit))]), "Snapshotted catalogue " + st.ProjectType + " version " + fmt.Sprint(st.CatalogueVersion)},
		NotDone: []string{},
		Next:    "The Orchestrator may start the lanes",
		Started: started, Ended: ended,
		Cost: record.Cost{Seconds: ended.Sub(started).Seconds()},
	}); err != nil {
		return ConfirmResult{}, err
	}
	return ConfirmResult{Request: req, ChangeID: change.ID, Commit: commit, Decision: decisionName, CatalogueVersion: st.CatalogueVersion, Files: written}, nil
}

func onStaging(repoDir string, change spec.Change) bool {
	staging := project.StagingBranchOf(repoDir)
	files := spec.Files(change)
	for _, f := range files {
		got, err := gitio.Exec.FileAt(repoDir, staging, path.Join(spec.ChangeDir(change.ID), f.Path))
		if err != nil || got == nil || string(got) != f.Content {
			return false
		}
	}
	return len(files) > 0
}

func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

func short16(s string) string { return s[:min(16, len(s))] }

func commitSpec(repoDir, staging string, change spec.Change, subject, body string) ([]string, string, error) {
	if !gitio.Exec.IsRepo(repoDir) {
		return nil, "", fmt.Errorf("%s is not a git repository", repoDir)
	}
	old, err := gitio.Run(repoDir, "rev-parse", "--verify", "refs/heads/"+staging)
	if err != nil {
		return nil, "", fmt.Errorf("the project repo has no %s branch", staging)
	}
	old = strings.TrimSpace(old)
	identity := []string{}
	if _, err := gitio.Run(repoDir, "config", "user.email"); err != nil {
		identity = []string{"-c", "user.name=t12", "-c", "user.email=t12@localhost"}
	}
	message := subject + "\n\n" + body

	current, _ := gitio.Run(repoDir, "symbolic-ref", "-q", "--short", "HEAD")
	if strings.TrimSpace(current) == staging {
		return commitIn(repoDir, repoDir, staging, change, message, identity, old, false)
	}
	tmp, err := os.MkdirTemp("", "t12-spec-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	tree := filepath.Join(tmp, "tree")
	if _, err := gitio.Run(repoDir, "worktree", "add", "--detach", tree, old); err != nil {
		return nil, "", err
	}
	defer gitio.Run(repoDir, "worktree", "remove", "--force", tree)
	return commitIn(repoDir, tree, staging, change, message, identity, old, true)
}

func commitIn(repoDir, tree, staging string, change spec.Change, message string, identity []string, old string, moveBranch bool) ([]string, string, error) {
	written, err := spec.Write(tree, change)
	if err != nil {
		return nil, "", err
	}
	folder := filepath.ToSlash(spec.ChangeDir(change.ID))
	if _, err := gitio.Run(tree, "add", "-A", "--", folder); err != nil {
		return nil, "", err
	}
	if _, err := gitio.Run(tree, "diff", "--cached", "--quiet", "--", folder); err == nil {
		return written, old, nil
	}
	args := append(append([]string{"-c", "commit.gpgsign=false"}, identity...), "commit", "-q", "-m", message, "--", folder)
	if _, err := gitio.Run(tree, args...); err != nil {
		return nil, "", err
	}
	head, err := gitio.Run(tree, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, "", err
	}
	commit := strings.TrimSpace(head)
	if moveBranch {
		if _, err := gitio.Run(repoDir, "update-ref", "refs/heads/"+staging, commit, old); err != nil {
			return nil, "", fmt.Errorf("staging moved while the spec was being committed: %v", err)
		}
	}
	return written, commit, nil
}
