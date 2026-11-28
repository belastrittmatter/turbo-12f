package intake

import (
	"os"
	"path/filepath"
	"testing"
)

// A link planted in the queue directory must never make intake write, or remove, a file
// outside it.

func victim(t *testing.T, q *queue) string {
	t.Helper()
	path := filepath.Join(q.tmp, "victim.txt")
	q.write(path, "keep me\n")
	return path
}

func plant(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestAPlantedTmpSymlinkDoesNotRedirectTheWrite(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	v := victim(t, q)
	// The name the Python adapter's temp file had, and the prefix store.AtomicWrite uses.
	plant(t, v, filepath.Join(q.out, ".gh-1.json.tmp"))
	plant(t, v, filepath.Join(q.out, ".t12-tmp-"))
	q.forge.Items = list(issueIO(1, goodBodyIO))
	if res := q.github(); res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, q.read(v), "keep me\n", "victim")
	if info, err := os.Lstat(filepath.Join(q.out, "gh-1.json")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("gh-1.json: %v %v", info, err)
	}
	mustContain(t, q.read(filepath.Join(q.out, "gh-1.json")), `"id": "gh-1"`)
}

func TestALinkPlantedAtTheTaskPathIsReplacedNotFollowed(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"the target holds somebody else's file": "keep me\n",
		// The link resolves to a file that names this issue as its source but differs:
		// the write replaces the link, the file it pointed at stays as it was.
		"the target holds an older task of this issue": `{"id": "gh-1", "title": "old", "source": {"adapter": "github-issues", "ref": "o/r#1"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := newQueue(t)
			v := filepath.Join(q.tmp, "victim.json")
			q.write(v, content)
			plant(t, v, filepath.Join(q.out, "gh-1.json"))
			q.forge.Items = list(issueIO(1, goodBodyIO))
			res := q.github()
			if res.code != 0 {
				t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
			}
			equal(t, q.read(v), content, "victim")
			info, err := os.Lstat(filepath.Join(q.out, "gh-1.json"))
			if err != nil {
				t.Fatal(err)
			}
			if content == "keep me\n" {
				// Not a task of this adapter: skipped, and the link left in place.
				mustContain(t, res.stdout, "skipped gh-1")
				if info.Mode().IsRegular() {
					t.Error("the link was replaced")
				}
			} else if !info.Mode().IsRegular() {
				t.Error("the link was not replaced by the new task")
			}
		})
	}
}

func TestADanglingLinkAtTheTaskPathIsReplacedAndItsTargetNeverCreated(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	missing := filepath.Join(q.tmp, "not-created.json")
	plant(t, missing, filepath.Join(q.out, "gh-1.json"))
	q.forge.Items = list(issueIO(1, goodBodyIO))
	if res := q.github(); res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	if _, err := os.Lstat(missing); !os.IsNotExist(err) {
		t.Errorf("the link target was created: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(q.out, "gh-1.json")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("gh-1.json: %v %v", info, err)
	}
}

func TestWithdrawalNeverRemovesALinkOrWhatItPointsAt(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	stale := filepath.Join(q.tmp, "stale.json")
	staleText := `{"id": "gh-9", "title": "gone", "source": {"adapter": "github-issues", "ref": "o/r#9"}}`
	q.write(stale, staleText)
	plant(t, stale, filepath.Join(q.out, "gh-9.json"))
	// The same stale task as a plain file is withdrawn.
	q.write(filepath.Join(q.out, "gh-8.json"), `{"id": "gh-8", "title": "gone", "source": {"adapter": "github-issues", "ref": "o/r#8"}}`)
	q.forge.Items = list(issueIO(1, goodBodyIO))
	res := q.github()
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, q.files(), []string{"gh-1.json", "gh-9.json"}, "files")
	equal(t, q.read(stale), staleText, "the linked file")
	mustContain(t, res.stdout, "withdrawn gh-8")
}

func TestADirectoryAtTheTaskPathIsSkippedNotReplaced(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	if err := os.MkdirAll(filepath.Join(q.out, "gh-1.json", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	q.forge.Items = list(issueIO(1, goodBodyIO))
	res := q.github()
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	mustContain(t, res.stdout, "skipped gh-1")
	mustContain(t, res.stdout, "holds no intake source")
}

func TestATaskFileIsWorldReadable(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	q.forge.Items = list(issueIO(1, goodBodyIO))
	q.github()
	info, err := os.Stat(filepath.Join(q.out, "gh-1.json"))
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, %v", info, err)
	}
	entries, _ := os.ReadDir(q.out)
	if len(entries) != 1 {
		t.Errorf("the queue holds %d entries, want 1 (no temp file left)", len(entries))
	}
}
