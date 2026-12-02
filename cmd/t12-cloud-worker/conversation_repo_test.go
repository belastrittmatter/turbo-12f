package main

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestAConversationOnAnExistingProjectFindsItsRepository(t *testing.T) {
	home := recordtest.New(t)
	if err := home.RegisterProject(record.ConnectedProject{Name: "sproutdo", RepoDir: "/tmp/sproutdo", Repository: "cone-labs/sproutdo",
		DefaultBranch: "main", StagingBranch: "staging"}); err != nil {
		t.Fatal(err)
	}
	dir, repo := conversationRepo(home, rolecontext.Conversation{Project: "sproutdo", ProjectDir: "/tmp/sproutdo"}, cloudstate.AskTask{}, "", "")
	if dir != "/tmp/sproutdo" || repo != "cone-labs/sproutdo" {
		t.Fatalf("conversationRepo = (%q, %q), want the project's dir and repository", dir, repo)
	}
	dir, repo = conversationRepo(home, rolecontext.Conversation{}, cloudstate.AskTask{Project: "sproutdo"}, "", "")
	if dir != "/tmp/sproutdo" || repo != "cone-labs/sproutdo" {
		t.Fatalf("from the task's project: (%q, %q)", dir, repo)
	}
	dir, repo = conversationRepo(home, rolecontext.Conversation{Project: "new-one"}, cloudstate.AskTask{}, "", "")
	if repo != "" {
		t.Fatalf("a project not made yet has no repository, got %q (dir %q)", repo, dir)
	}
}
