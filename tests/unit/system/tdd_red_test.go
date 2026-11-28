package system

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestEngineGitAProperRedIsCommittedAndLocksTheRealBlobs(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze()
	if _, err := c.red(); err != nil {
		t.Fatal(err)
	}
	red := c.head()
	rec := c.rec()
	if red == c.base {
		t.Fatal("HEAD did not move to the red commit")
	}
	if got := sbxGit(t, c.repo, "rev-parse", red+"^"); got != c.base {
		t.Errorf("the red commit's parent = %.12s, want the base %.12s", got, c.base)
	}
	if rec["red_commit"] != red || rec["last_good_commit"] != red {
		t.Errorf("red_commit = %v, last_good_commit = %v, want %s", rec["red_commit"], rec["last_good_commit"], red)
	}
	if got := sbxGit(t, c.repo, "branch", "--show-current"); got != "main" {
		t.Errorf("checked-out branch = %q: red must move the branch, not detach", got)
	}
	locked := map[string]any{}
	maps.Copy(locked, rec["locked"].(map[string]any))
	want := map[string]string{
		"tests/unit/old_test.txt": sbxGit(t, c.repo, "rev-parse", "HEAD:tests/unit/old_test.txt"),
		engNewPath:                sbxGit(t, c.repo, "hash-object", engNewPath),
	}
	if len(locked) != len(want) {
		t.Errorf("locked = %v, want exactly the test files %v", locked, want)
	}
	for file, blob := range want {
		if locked[file] != blob {
			t.Errorf("locked[%s] = %v, want the real blob %s", file, locked[file], blob)
		}
	}
	if got := model.Str(locked[engNewPath]); got != sbxGit(t, c.repo, "rev-parse", red+":"+engNewPath) {
		t.Errorf("the locked blob is not the one in the red commit: %s", got)
	}
	if created := model.StringList(rec["created_tests"]); len(created) != 1 || created[0] != engNewPath {
		t.Errorf("created_tests = %v", created)
	}
	if got := c.status(); got != "" {
		t.Errorf("the worktree is not clean after red:\n%s", got)
	}
	treeNoPrivateIndex(t, c.repo)
	if c.step() != "green" || model.Obj(model.List(rec["items"])[0])["status"] != "red" {
		t.Errorf("step %s, item %v", c.step(), model.List(rec["items"])[0])
	}
	// The test ran on the snapshot while HEAD was still the base: HEAD moves only once red is proven.
	if len(c.host.runs) != 1 || c.host.runs[0].Commit != red || c.host.runs[0].Head != c.base {
		t.Errorf("host runs = %+v, want one run of %.12s with HEAD at %.12s", c.host.runs, red, c.base)
	}
}

func TestEngineGitARefusedRedChangesNoBranchAndNoRealIndex(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze()
	c.write(engNewPath, "# passes\nexpect=0\n") // value is 0: a tautology
	c.write("lib/helper.txt", "one line\n")
	sbxWrite(t, c.repo, "staged.txt", "staged\n")
	sbxGit(t, c.repo, "add", "staged.txt")
	status := c.status()
	index := treeRaw(t, c.repo, "ls-files", "-s")

	_, err := c.eng.Red(engRedArgs("T1", engNewPath, 2))
	c.refused("red", err, "red-tautology")
	if got := c.head(); got != c.base {
		t.Errorf("HEAD = %.12s: a refused red moved the branch", got)
	}
	if got := c.status(); got != status {
		t.Errorf("status changed:\n%s\nwas:\n%s", got, status)
	}
	if got := treeRaw(t, c.repo, "ls-files", "-s"); got != index {
		t.Errorf("the real index changed:\n%s", got)
	}
	treeNoPrivateIndex(t, c.repo)
	if c.attempts("red") != 1 || c.step() != "red" || len(model.Obj(c.rec()["locked"])) != 0 {
		t.Errorf("attempts %d, step %s, locked %v", c.attempts("red"), c.step(), c.rec()["locked"])
	}
}

func TestEngineGitRedOnlyCreatesTestFilesNeverEditsOrDeletesOne(t *testing.T) {
	t.Parallel()
	const old = "tests/unit/old_test.txt"
	for name, touch := range map[string]func(c *engCase){
		"edited":      func(c *engCase) { c.write(old, engOldTest+"expect=9\n") },
		"deleted":     func(c *engCase) { treeRemove(c.t, c.repo, old) },
		"staged edit": func(c *engCase) { c.write(old, "staged\n"); sbxGit(c.t, c.repo, "add", old) },
		"renamed":     func(c *engCase) { sbxGit(c.t, c.repo, "mv", old, "tests/unit/older_test.txt") },
		"replaced by a symlink": func(c *engCase) {
			treeRemove(c.t, c.repo, old)
			if err := os.Symlink("../../app.txt", filepath.Join(c.repo, old)); err != nil {
				c.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newEng(t)
			c.analyze()
			c.write(engNewPath, engNewTest)
			touch(c)
			_, err := c.eng.Red(engRedArgs("T1", engNewPath, 2))
			c.refused("red", err, "red-existing-test")
			if !strings.Contains(c.message(), old) {
				t.Errorf("message %q does not name %s", c.message(), old)
			}
			if got := c.head(); got != c.base {
				t.Errorf("HEAD moved to %.12s", got)
			}
		})
	}
}

func TestEngineGitRedCountsTheRealLinesAddedToProductionCode(t *testing.T) {
	t.Parallel()
	comments := func(n int) string { return strings.Repeat("# stub\n", n) }
	for name, c := range map[string]struct {
		change func(c *engCase)
		check  string // "" is an accepted red
		said   string
	}{
		"ten added lines are the limit": {change: func(c *engCase) { c.write("app.txt", engApp+comments(10)) }},
		"eleven are one too many": {change: func(c *engCase) { c.write("app.txt", engApp+comments(11)) }, check: "red-stub",
			said: "red added 11 lines to non-test files; the limit is 10"},
		"a rewrite counts the lines it adds, not the ones it removes": {change: func(c *engCase) {
			c.write("app.txt", comments(10)) // +10 -1
		}},
		"a new file in a new folder counts": {change: func(c *engCase) { c.write("lib/deep/extra.txt", comments(11)) },
			check: "red-stub", said: "red added 11 lines"},
		"a binary file counts as unbounded": {change: func(c *engCase) { c.write("lib/blob.bin", "\x00\x01") },
			check: "red-stub", said: "red added 1000000000 lines"},
		"lines of the test file are not production lines": {change: func(c *engCase) {
			c.write(engNewPath, comments(40)+"expect=3\n")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEng(t)
			e.analyze()
			e.write(engNewPath, engNewTest)
			line := 2
			c.change(e)
			if strings.Contains(name, "test file") {
				line = 41
			}
			_, err := e.eng.Red(engRedArgs("T1", engNewPath, line))
			if c.check == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if e.step() != "green" {
					t.Errorf("step = %s", e.step())
				}
				return
			}
			e.refused("red", err, c.check)
			if !strings.Contains(e.message(), c.said) {
				t.Errorf("message %q lacks %q", e.message(), c.said)
			}
			if got := e.head(); got != e.base {
				t.Errorf("HEAD moved to %.12s", got)
			}
		})
	}
}

func TestEngineGitAnItemAddingTestMayNotTouchProductionCodeAtAll(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze()
	c.write("tests/unit/neg_test.txt", "# negatives\nexpect=-1\n")
	c.write("app.txt", engApp+"# cheat stub\n")
	args := engRedArgs("new", "tests/unit/neg_test.txt", 2)
	args["add_items"] = []any{engItem("adds negatives", 1)}
	_, err := c.eng.Red(args)
	c.refused("red", err, "red-stub")
	if !strings.Contains(c.message(), "app.txt") || !strings.Contains(c.message(), "current production code") {
		t.Errorf("message = %q", c.message())
	}
}

func TestEngineGitRedSeesUntrackedFilesInNewFoldersOneByOne(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		over  map[string]any
		file  string
		check string
	}{
		"protected":  {over: map[string]any{"protected_paths": []any{"secret"}}, file: "secret/deep/key.txt", check: "red-protected"},
		"touches":    {over: map[string]any{"touches": []any{"tests", "app.txt"}}, file: "docs/notes/n.txt", check: "red-touches"},
		"agents dir": {file: ".agents/hooks.json", check: "red-protected"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, tree := newEngRepo(t)
			e := newEngCase(t, repo, tree, c.over, nil)
			e.analyze()
			e.write(c.file, "x\n")
			_, err := e.red()
			e.refused("red", err, c.check)
			if !strings.Contains(e.message(), c.file) {
				t.Errorf("message %q does not name %s: the folder is not the file", e.message(), c.file)
			}
			if got := e.head(); got != e.base {
				t.Errorf("HEAD moved to %.12s", got)
			}
		})
	}
}
