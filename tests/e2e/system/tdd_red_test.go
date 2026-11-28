package system

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestEngineGitRedMayEditATestItCreatedInAnEarlierCycle(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze(engItem("adds two numbers", 0), engItem("adds negatives", 1))
	c.mustRed()
	c.mustGreen()
	if msg, err := c.eng.Refactor(map[string]any{"changed": false}, ""); err != nil {
		t.Fatalf("refactor: %v (%s)", err, msg)
	}
	// The last good commit now holds add_test.txt, so only `created_tests` says the file is the role's own.
	if !c.tree.ExistsAt(model.Str(c.rec()["last_good_commit"]), engNewPath) {
		t.Fatal("the red commit should hold the test")
	}
	c.write(engNewPath, engNewTest+"expect=7\n") // value is 3 now: fails at line 3
	if msg, err := c.eng.Red(engRedArgs("T2", engNewPath, 3)); err != nil {
		t.Fatalf("editing its own test: %v (%s)", err, msg)
	}
	if got := model.StringList(c.rec()["created_tests"]); len(got) != 1 || got[0] != engNewPath {
		t.Errorf("created_tests = %v", got)
	}
	locked := model.Obj(c.rec()["locked"])
	if want := sbxGit(t, c.repo, "rev-parse", "HEAD:"+engNewPath); locked[engNewPath] != want {
		t.Errorf("the lock follows the edit: %v, want %s", locked[engNewPath], want)
	}
}

func TestEngineGitRedMayNotDeleteATestItCreatedInAnEarlierCycle(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze(engItem("adds two numbers", 0), engItem("adds negatives", 1))
	c.mustRed()
	c.mustGreen()
	if _, err := c.eng.Refactor(map[string]any{"changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	treeRemove(t, c.repo, engNewPath)
	c.write("tests/unit/second_test.txt", "# second\nexpect=9\n")
	_, err := c.eng.Red(engRedArgs("T2", "tests/unit/second_test.txt", 2))
	c.refused("red", err, "red-existing-test")
	if !strings.Contains(c.message(), engNewPath) {
		t.Errorf("message %q does not name the deleted test", c.message())
	}
}
