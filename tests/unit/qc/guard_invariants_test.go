package qc_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
)

func TestACaseDeclaredTwiceCountsTwiceSoRemovingOneCopyIsRefused(t *testing.T) {
	t.Parallel()
	twice := "it('lists posts', () => {})\nit('lists posts', () => {})\nit('other', () => {})\n"
	if got := qc.TestCases("a.test.ts", twice); strings.Join(got, "|") != "lists posts|lists posts|other" {
		t.Fatalf("cases = %q", got)
	}
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": twice})
	write(t, dir, "tests/a/posts.test.ts", "it('lists posts', () => {})\nit('other', () => {})\n")
	commit(t, dir, "drop one copy")
	got := guard(t, dir, base)
	if len(got) != 1 || !strings.HasPrefix(got[0].ID, "qc-test-removed-") || got[0].Severity != record.Blocking || !strings.Contains(got[0].Message, "lists posts") {
		t.Fatalf("findings = %+v", got)
	}
}

func TestAnAddedLineThatLooksLikeAFileHeaderIsStillAnAddedLineOfItsFile(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"a.txt": "one\ntwo\n"})
	write(t, dir, "a.txt", "one\n++ b/evil.txt\ntwo\n")
	commit(t, dir, "edit")
	added, err := qc.AddedLines(dir, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0].Path != "a.txt" || added[0].Line != 2 || added[0].Text != "++ b/evil.txt" {
		t.Fatalf("added = %+v", added)
	}
}
