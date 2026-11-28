package qc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
)

var testGlobs = []string{"tests/**/*.test.ts"}

const baseTest = `import { it, describe } from 'vitest'
describe('posts', () => {
  it('lists posts', () => {})
  it("shows one post", () => {})
  test.each([1, 2])('renders %s', () => {})
})
`

func findingIDs(fs []record.Finding) string {
	var ids []string
	for _, f := range fs {
		ids = append(ids, f.ID)
	}
	return strings.Join(ids, ",")
}

func guard(t *testing.T, dir, base string) []record.Finding {
	t.Helper()
	head := git(t, dir, "rev-parse", "HEAD")
	added, err := qc.AddedLines(dir, base, head)
	if err != nil {
		t.Fatal(err)
	}
	findings, _, err := qc.GuardTests(dir, base, head, testGlobs, added)
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

func TestTestCasesReadsEveryDeclaredName(t *testing.T) {
	t.Parallel()
	got := qc.TestCases("a.test.ts", baseTest)
	want := []string{"lists posts", "shows one post", "renders %s"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("cases = %q, want %q", got, want)
	}
	goText := "func TestA(t *testing.T) {\n\tt.Run(\"sub\", func(t *testing.T) {})\n}\n"
	if got := qc.TestCases("a_test.go", goText); strings.Join(got, "|") != "TestA|sub" {
		t.Fatalf("go cases = %q", got)
	}
	pyText := "def helper():\n    pass\n\ndef test_top():\n    pass\n\nclass Suite:\n    async def test_async(self):\n        pass\n"
	if got := qc.TestCases("test_a.py", pyText); strings.Join(got, "|") != "test_top|test_async" {
		t.Fatalf("py cases = %q", got)
	}
	rsText := `#[cfg(test)]
mod tests {
    fn helper<'a>(s: &'a str) -> &'a str { s }

    #[test]
    fn sync_case() {
        let _ = "#[test]\nfn fake_in_string() {}";
        let _ = r#"#[test]
fn fake_in_raw() {}"#;
    }

    #[tokio::test(flavor = "multi_thread")]
    #[should_panic(expected = "boom")]
    pub async fn async_tokio() {}

    #[async_std::test]
    #[ignore = "slow"]
    /* /* nested comment #[test] fn fake() {} */ */
    async fn async_std_case() {}
}
`
	if got := qc.TestCases("tests/a.rs", rsText); strings.Join(got, "|") != "sync_case|async_tokio|async_std_case" {
		t.Fatalf("rs cases = %q", got)
	}
}

func TestSkipsTestSeesEveryWayToDisableATest(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"it.skip('a', f)", "  describe.only('a', f)", "it.todo('a')", "xit('a', f)", "fit('a', f)",
		"test.skipIf(ci)('a', f)", "t.Skip(\"later\")", "xdescribe('a', f)", "xit.each([1])('a', f)", "xdescribe.each([[1]])('a', f)",
		"fit.each`a|b`('a', f)", "xtest.each([1])('a', f)", "fdescribe.each([1])('a', f)",
		"@pytest.mark.skip", "@pytest.mark.skipif(sys.version_info < (3, 12))", "@pytest.mark.xfail(reason='bug')",
		"    pytest.skip('later')", "@unittest.skip('later')", "    self.skipTest('later')",
		"#[ignore]", `#[ignore = "not ready"]`} {
		if !qc.SkipsTest(line) {
			t.Errorf("%q should count as disabling a test", line)
		}
	}
	for _, line := range []string{"it('skipping works', f)", "const skipped = 1", "expect(a).toBe(1)", "const only = 2",
		`resize(img, { fit: "cover" })`, "expect(box.fit).toBe(true)", "const fit = 1", "model.fit(x)",
		"def test_skip_cache():", "let ignore = true;", "ignored_field: bool"} {
		if qc.SkipsTest(line) {
			t.Errorf("%q should not count as disabling a test", line)
		}
	}
}

func TestGuardSupportsPythonAndRustTestFiles(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{
		"tests/test_app.py": "def test_keep():\n    assert True\n\nasync def test_drop():\n    assert True\n",
		"tests/lib_test.rs": "#[test]\nfn keep_rs() {}\n\n#[tokio::test]\nasync fn drop_rs() {}\n",
	})
	write(t, dir, "tests/test_app.py", "@pytest.mark.skip\ndef test_keep():\n    assert True\n")
	write(t, dir, "tests/lib_test.rs", "#[test]\n#[ignore]\nfn keep_rs() {}\n")
	commit(t, dir, "remove and skip py/rs")
	head := git(t, dir, "rev-parse", "HEAD")
	added, err := qc.AddedLines(dir, base, head)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := qc.GuardTests(dir, base, head, []string{"tests/**/*.py", "tests/**/*.rs"}, added)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 findings (2 removed + 2 skipped), got %d: %+v", len(got), got)
	}
}

func TestGuardPassesAChangeThatOnlyAddsTests(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest, "src/a.ts": "export const a = 1\n"})
	write(t, dir, "tests/a/posts.test.ts", baseTest+"it('new case', () => {})\n")
	write(t, dir, "tests/a/new.test.ts", "it('another', () => {})\n")
	commit(t, dir, "add tests")
	if got := guard(t, dir, base); len(got) != 0 {
		t.Fatalf("unexpected findings: %s", findingIDs(got))
	}
}

func TestGuardBlocksADeletedTestFile(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest, "tests/b/keep.test.ts": "it('k', () => {})\n"})
	git(t, dir, "rm", "-q", "tests/a/posts.test.ts")
	commit(t, dir, "drop")
	got := guard(t, dir, base)
	if len(got) != 1 || !strings.HasPrefix(got[0].ID, "qc-test-deleted-") || got[0].Severity != record.Blocking || got[0].Path != "tests/a/posts.test.ts" {
		t.Fatalf("findings = %+v", got)
	}
}

func TestGuardBlocksARemovedOrRenamedTestCase(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest})
	text := strings.Replace(baseTest, "  it('lists posts', () => {})\n", "", 1)
	text = strings.Replace(text, "shows one post", "shows a post", 1)
	write(t, dir, "tests/a/posts.test.ts", text)
	commit(t, dir, "edit")
	got := guard(t, dir, base)
	if len(got) != 2 {
		t.Fatalf("want 2 findings, got %s", findingIDs(got))
	}
	for _, f := range got {
		if !strings.HasPrefix(f.ID, "qc-test-removed-") || f.Severity != record.Blocking {
			t.Errorf("finding %+v", f)
		}
	}
	if !strings.Contains(got[0].Message+got[1].Message, "lists posts") || !strings.Contains(got[0].Message+got[1].Message, "shows one post") {
		t.Errorf("messages name the wrong cases: %q %q", got[0].Message, got[1].Message)
	}
}

func TestGuardBlocksAnAddedSkipOnlyOrTodo(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest})
	write(t, dir, "tests/a/posts.test.ts", strings.Replace(baseTest, "  it('lists posts'", "  it.skip('lists posts'", 1))
	write(t, dir, "tests/a/new.test.ts", "it.only('x', () => {})\nit.todo('y')\n")
	commit(t, dir, "skip")
	got := guard(t, dir, base)
	var skipped, removed int
	for _, f := range got {
		switch {
		case strings.HasPrefix(f.ID, "qc-test-skipped-"):
			skipped++
		case strings.HasPrefix(f.ID, "qc-test-removed-"):
			removed++
		}
	}
	if skipped != 3 || removed != 0 {
		t.Fatalf("skipped=%d removed=%d, findings %s", skipped, removed, findingIDs(got))
	}
}

func TestGuardIgnoresFilesThatAreNotTests(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"src/a.ts": "it('x', f)\n"})
	write(t, dir, "src/a.ts", "it.skip('y', f)\n")
	commit(t, dir, "src")
	if got := guard(t, dir, base); len(got) != 0 {
		t.Fatalf("unexpected findings: %s", findingIDs(got))
	}
}

func TestGuardFindingIDsStayTheSameForTheSameProblem(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest})
	git(t, dir, "rm", "-q", "tests/a/posts.test.ts")
	commit(t, dir, "drop")
	first := guard(t, dir, base)
	write(t, dir, "src/x.ts", "export {}\n")
	commit(t, dir, "more")
	if second := guard(t, dir, base); findingIDs(first) != findingIDs(second) {
		t.Fatalf("ids moved: %s vs %s", findingIDs(first), findingIDs(second))
	}
}

func TestAddedLinesGivesPathLineAndText(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"a.txt": "one\ntwo\nthree\n", "gone.txt": "x\n"})
	write(t, dir, "a.txt", "one\nTWO\ntwo and a half\nthree\n")
	write(t, dir, "new file.txt", "n1\n-- starts like a header\n")
	git(t, dir, "rm", "-q", "gone.txt")
	commit(t, dir, "edit")
	added, err := qc.AddedLines(dir, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range added {
		got = append(got, l.Path+":"+strings.TrimSpace(string(rune('0'+l.Line)))+":"+l.Text)
	}
	want := "a.txt:2:TWO|a.txt:3:two and a half|new file.txt:1:n1|new file.txt:2:-- starts like a header"
	if strings.Join(got, "|") != want {
		t.Fatalf("added = %q\nwant    %q", strings.Join(got, "|"), want)
	}
}

func TestGuardBlocksATestFileTurnedIntoASymlink(t *testing.T) {
	t.Parallel()
	dir, base := newRepo(t, map[string]string{"tests/a/posts.test.ts": baseTest, "tests/a/other.test.ts": "it('other', () => {})\n"})
	if err := os.Remove(filepath.Join(dir, "tests/a/posts.test.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other.test.ts", filepath.Join(dir, "tests/a/posts.test.ts")); err != nil {
		t.Fatal(err)
	}
	commit(t, dir, "symlink")
	got := guard(t, dir, base)
	if len(got) != 3 || !strings.HasPrefix(got[0].ID, "qc-test-removed-") {
		t.Fatalf("want the 3 removed cases, got %s", findingIDs(got))
	}
}
