package contextcreator_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

const oldSpec = `# chat-picker

## Requirements

### Requirement: Unticking a chat stops new messages
The app SHALL stop sending new messages, but may send one more.

#### Scenario: old
- **WHEN** the user unticks a chat
- **THEN** one more message may be sent

### Requirement: Send everything
The app SHALL send every chat.

#### Scenario: all
- **WHEN** the user connects
- **THEN** every chat is sent
`

const modifyingDelta = `## MODIFIED Requirements

### Requirement: Unticking a chat stops new messages
The app SHALL stop sending new messages from a chat as soon as the user unticks it.
**Scope fence:** Messages already sent stay.

#### Scenario: new
- **WHEN** the user unticks a chat with 3 messages waiting
- **THEN** none of the 3 is sent

## REMOVED Requirements

### Requirement: Send everything
**Reason:** Sending every chat leaked private chats.
**Migration:** Users tick the chats they want sent.
**Effect on existing data:** Messages already sent stay.

## ADDED Requirements

### Requirement: Ticked chats only
The app SHALL send only ticked chats.
**Scope fence:** Chats are not deleted.

#### Scenario: only ticked
- **WHEN** the user ticks 2 of 5 chats
- **THEN** only those 2 chats are sent
`

// modifying hands over a change folder that modifies, removes and adds in the capability chat-picker.
func modifying(delta string) func(prompt, toolError string) ccfake.Step {
	return func(prompt, toolError string) ccfake.Step {
		step := ccfake.Decide(prompt, toolError, ccfake.Options{})
		if step.Tool == "change" {
			var files []any
			for _, item := range step.Args["files"].([]any) {
				f := item.(map[string]any)
				switch f["path"] {
				case "specs/outbox/spec.md":
					continue
				case "specs/chat-picker/spec.md":
					f = map[string]any{"path": "specs/chat-picker/spec.md", "content": delta}
				case "proposal.md":
					f = map[string]any{"path": "proposal.md", "content": "## Why\nx\n\n## What Changes\n- y\n\n## Capabilities\n- chat-picker: changes\n\n## Impact\nz\n"}
				}
				files = append(files, f)
			}
			step.Args["files"] = files
		}
		return step
	}
}

// merged is a rig whose conversation was handed over, confirmed and merged into main.
func merged(t *testing.T, delta string) (*rig, string) {
	t.Helper()
	g := newRig(t, rigOptions{files: map[string]string{
		"chatbridge/specs/project.md":          "## Goal\nx\n",
		"chatbridge/specs/chat-picker/spec.md": oldSpec,
		"chatbridge/specs/outbox/spec.md":      "# outbox\n\n## Requirements\n\n### Requirement: Untouched\nThe app SHALL stay.\n",
	}, decide: modifying(delta)})
	id := g.start()
	g.toReady(id)
	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatalf("confirm: %v\n%s", err, g.Out)
	}
	g.Repo.git("merge", "--no-ff", "-qm", "merge", "changes/"+id)
	return g, id
}

func TestArchiveFoldsAddedModifiedAndRemovedRequirementsIntoTheLivingSpec(t *testing.T) {
	t.Parallel()
	g, id := merged(t, modifyingDelta)
	g.Out.Reset()
	if err := g.engine().Archive(id, g.Repo.Dir, "main"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	spec := g.Repo.git("show", "archive/"+id+":chatbridge/specs/chat-picker/spec.md")
	for _, want := range []string{"# chat-picker\n\n## Requirements\n", "### Requirement: Unticking a chat stops new messages\nThe app SHALL stop sending new messages from a chat as soon as the user unticks it.",
		"#### Scenario: new", "### Requirement: Ticked chats only\nThe app SHALL send only ticked chats."} {
		if !strings.Contains(spec, want) {
			t.Errorf("living spec lacks %q:\n%s", want, spec)
		}
	}
	for _, gone := range []string{"may send one more", "Send everything", "send every chat", "Reason:"} {
		if strings.Contains(spec, gone) {
			t.Errorf("living spec still has %q:\n%s", gone, spec)
		}
	}
	if strings.Index(spec, "Unticking a chat") > strings.Index(spec, "Ticked chats only") {
		t.Errorf("the ADDED requirement is not last:\n%s", spec)
	}
	if outbox := g.Repo.git("show", "archive/"+id+":chatbridge/specs/outbox/spec.md"); !strings.Contains(outbox, "Untouched") {
		t.Errorf("an untouched spec changed:\n%s", outbox)
	}
	if !strings.Contains(g.Out.String(), "folded into chatbridge/specs/chat-picker/spec.md") || !strings.Contains(g.Out.String(), "Merge archive/"+id+" into main like any change.") {
		t.Errorf("output:\n%s", g.Out)
	}
	// The archive is a commit on its own branch from trunk; main is where it was, and the folder moved.
	if g.Repo.git("rev-parse", "main") == g.Repo.git("rev-parse", "archive/"+id) || g.Repo.git("rev-list", "--count", "main..archive/"+id) != "1" {
		t.Error("the archive branch is not one commit on top of main")
	}
	files := strings.Fields(g.Repo.git("ls-tree", "-r", "--name-only", "archive/"+id, "chatbridge/changes"))
	slices.Sort(files)
	prefix := "chatbridge/changes/archive/2026-11-20-" + id + "/"
	for _, f := range files {
		if !strings.HasPrefix(f, prefix) {
			t.Errorf("%s is not under the archive folder", f)
		}
	}
	if len(files) != 4 || files[0] != prefix+"decisions.md" || files[3] != prefix+"specs/chat-picker/spec.md" {
		t.Errorf("archived files: %v", files)
	}
	if st := g.state(id); st.Status != contextcreator.StatusArchived || st.Archival.Path != "chatbridge/changes/archive/2026-11-20-"+id {
		t.Errorf("state %+v", st)
	}
	if status := g.Repo.git("status", "--porcelain"); status != "" {
		t.Errorf("archive dirtied the checkout:\n%s", status)
	}
	if err := g.engine().Archive(id, g.Repo.Dir, "main"); err == nil || !strings.Contains(err.Error(), "only a confirmed change can be archived") {
		t.Errorf("archiving twice: %v", err)
	}
}

func TestArchiveRefusesANameTheLivingSpecDoesNotHaveAndChangesNothing(t *testing.T) {
	t.Parallel()
	delta := strings.ReplaceAll(modifyingDelta, "### Requirement: Send everything", "### Requirement: Send nothing")
	delta = strings.ReplaceAll(delta, "## MODIFIED Requirements\n\n### Requirement: Unticking a chat stops new messages", "## MODIFIED Requirements\n\n### Requirement: Never heard of it")
	g, id := merged(t, delta)
	err := g.engine().Archive(id, g.Repo.Dir, "main")
	if err == nil || !strings.Contains(err.Error(), `capability chat-picker: REMOVED requirement "Send nothing" is not in the living spec of chat-picker`) ||
		!strings.Contains(err.Error(), `MODIFIED requirement "Never heard of it" is not in the living spec of chat-picker`) {
		t.Fatalf("archive: %v", err)
	}
	if g.Repo.git("branch", "--list", "archive/*") != "" || g.state(id).Status != contextcreator.StatusConfirmed {
		t.Error("a refused archive changed something")
	}
}

func TestArchiveNeedsTheChangeFolderCommitInTheTrunkHistoryNotJustTheFolder(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatal(err)
	}
	branch := "changes/" + id
	// A squash merge puts the same files on main with a new commit: not the commit the conversation made.
	g.Repo.git("merge", "--squash", branch)
	g.Repo.git("commit", "-qm", "squashed")
	err := g.engine().Archive(id, g.Repo.Dir, "main")
	if err == nil || !strings.Contains(err.Error(), "is not in the history of main yet") || !strings.Contains(err.Error(), "not a squash or rebase") {
		t.Errorf("archive after a squash merge: %v", err)
	}
	if err := g.engine().Archive(id, g.Repo.Dir, "nope"); err == nil || !strings.Contains(err.Error(), "nope is not a commit or branch") {
		t.Errorf("archive against a missing trunk: %v", err)
	}
}
