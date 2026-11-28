package skills

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

var hidden = []string{"tests/**", "**/*.test.ts", "eslint.config.*"}

var (
	binOld      = bytes.Repeat(allBytes(), 4)
	binNew      = bytes.Repeat([]byte{0x00, 0xff, 0x01, 0xfe}, 300)
	secretNames = []string{"a.spec.secret", "deep.test.ts", "top.test.ts", "eslint.config"}
)

func allBytes() []byte {
	b := make([]byte, 256)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

// repoFiles is the committed repo in a fixed order.
var repoFiles = []struct {
	name string
	data []byte
}{
	{"src/a.ts", []byte("export const a = 1;\n")},
	{"src/b.ts", []byte("export const b = 2;\n")},
	{"src/top.test.ts", []byte("hidden top\n")},
	{"src/deep/er/deep.test.ts", []byte("hidden nested\n")},
	{"top.test.ts", []byte("hidden at root\n")},
	{"tests/unit/a.spec.secret", []byte("hidden under tests\n")},
	{"tests/x.txt", []byte("hidden too\n")},
	{"eslint.config.js", []byte("hidden config\n")},
	{"gone.txt", []byte("to delete\n")},
	{"blob.bin", binOld},
	{"README.md", []byte("readme\n")},
}

func original(rel string) []byte {
	for _, f := range repoFiles {
		if f.name == rel {
			return f.data
		}
	}
	panic("no such file " + rel)
}

func git(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func put(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func exists(root, rel string) bool {
	_, err := os.Lstat(filepath.Join(root, rel))
	return err == nil
}

type repo struct {
	t    *testing.T
	tmp  string
	repo string
	dest string
	head string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, tmp: t.TempDir()}
	r.repo = filepath.Join(r.tmp, "repo")
	r.dest = filepath.Join(r.tmp, "blind")
	if err := os.MkdirAll(r.repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, r.repo, "init", "-q", "-b", "main")
	git(t, r.repo, "config", "user.email", "t@example.com")
	git(t, r.repo, "config", "user.name", "t")
	git(t, r.repo, "config", "commit.gpgsign", "false")
	for _, f := range repoFiles {
		put(t, r.repo, f.name, f.data)
	}
	git(t, r.repo, "add", "-A")
	git(t, r.repo, "commit", "-q", "-m", "init")
	r.head = strings.TrimSpace(git(t, r.repo, "rev-parse", "HEAD"))
	return r
}

func (r *repo) blind() string {
	r.t.Helper()
	return r.blindAt(r.dest)
}

func (r *repo) blindAt(dest string) string {
	r.t.Helper()
	base, err := workspace.BlindWorktree(r.repo, dest, hidden)
	if err != nil {
		r.t.Fatalf("BlindWorktree: %v", err)
	}
	r.t.Cleanup(func() { workspace.Remove(dest) })
	return base
}

func (r *repo) export(dest, base string) string {
	r.t.Helper()
	patch, err := workspace.ExportPatch(dest, base, hidden)
	if err != nil {
		r.t.Fatalf("ExportPatch: %v", err)
	}
	return patch
}

func (r *repo) registered() string {
	return git(r.t, r.repo, "worktree", "list", "--porcelain")
}

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	var workspaceErr *workspace.Error
	if !errors.As(err, &workspaceErr) {
		t.Fatalf("want a *workspace.Error, got %v", err)
	}
	if want != "" && !strings.Contains(workspaceErr.Msg, want) {
		t.Errorf("message %q lacks %q", workspaceErr.Msg, want)
	}
}

func TestTheBlindWorktreeHasNoHiddenFileOnDiskOrInGitStatus(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	if base != r.head {
		t.Fatalf("base = %s, want %s", base, r.head)
	}
	if got := strings.TrimSpace(git(t, r.dest, "rev-parse", "HEAD")); got != r.head {
		t.Errorf("the worktree is at %s", got)
	}
	for _, rel := range []string{"src/top.test.ts", "src/deep/er/deep.test.ts", "top.test.ts",
		"tests/unit/a.spec.secret", "tests/x.txt", "eslint.config.js", "tests", "src/deep"} {
		if exists(r.dest, rel) {
			t.Errorf("%s is on the worker's disk", rel)
		}
	}
	for _, rel := range []string{"src/a.ts", "src/b.ts", "gone.txt", "blob.bin", "README.md"} {
		if !bytes.Equal(get(t, r.dest, rel), original(rel)) {
			t.Errorf("%s differs in the worktree", rel)
		}
	}
	if got := git(t, r.dest, "status", "--porcelain"); got != "" {
		t.Errorf("git status = %q", got)
	}
	if got := git(t, r.dest, "diff", "HEAD"); got != "" {
		t.Errorf("git diff = %q", got)
	}
	status := git(t, r.dest, "status")
	for _, name := range secretNames {
		if strings.Contains(status, name) {
			t.Errorf("git status names %s", name)
		}
	}
	for _, f := range repoFiles {
		if !bytes.Equal(get(t, r.repo, f.name), f.data) {
			t.Errorf("the original %s was touched", f.name)
		}
	}
}

func TestEditsNewFilesAndABinaryFileRoundTrip(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	put(t, r.dest, "src/a.ts", []byte("export const a = 100;\n"))
	put(t, r.dest, "src/new/c.ts", []byte("export const c = 3;\n"))
	put(t, r.dest, "assets/new.bin", binNew)
	put(t, r.dest, "blob.bin", append(slices.Clone(binNew), binOld...))
	patch := r.export(r.dest, base)
	for _, name := range append(secretNames, "tests/") {
		if strings.Contains(patch, name) {
			t.Errorf("the patch names %s", name)
		}
	}
	changed, err := workspace.ApplyPatch(r.repo, patch)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(changed)
	if want := []string{"assets/new.bin", "blob.bin", "src/a.ts", "src/new/c.ts"}; !slices.Equal(changed, want) {
		t.Errorf("changed = %v, want %v", changed, want)
	}
	for rel, want := range map[string][]byte{
		"src/a.ts":       []byte("export const a = 100;\n"),
		"src/new/c.ts":   []byte("export const c = 3;\n"),
		"assets/new.bin": binNew,
		"blob.bin":       append(slices.Clone(binNew), binOld...),
		"tests/x.txt":    original("tests/x.txt"),
	} {
		if !bytes.Equal(get(t, r.repo, rel), want) {
			t.Errorf("%s in the original is wrong", rel)
		}
	}
	if got := strings.TrimSpace(git(t, r.repo, "rev-parse", "HEAD")); got != r.head {
		t.Errorf("HEAD moved to %s", got)
	}
	if got := git(t, r.repo, "diff", "--cached"); got != "" {
		t.Errorf("the apply staged: %s", got)
	}
}

func TestANonUTF8TextFileRoundTrips(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	data := []byte("caf\xe9 \xff\xfe latin-1\nline two\n")
	put(t, r.dest, "README.md", data)
	patch := r.export(r.dest, base)
	if _, err := workspace.ApplyPatch(r.repo, patch); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(get(t, r.repo, "README.md"), data) {
		t.Error("the non-UTF-8 bytes changed on the way")
	}
}

func TestDeletingAVisibleFileRoundTripsAndHiddenFilesStay(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	if err := os.Remove(filepath.Join(r.dest, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	patch := r.export(r.dest, base)
	if !strings.Contains(patch, "deleted file mode") {
		t.Errorf("patch = %q", patch)
	}
	changed, err := workspace.ApplyPatch(r.repo, patch)
	if err != nil || !slices.Equal(changed, []string{"gone.txt"}) {
		t.Fatalf("ApplyPatch = %v, %v", changed, err)
	}
	if exists(r.repo, "gone.txt") {
		t.Error("gone.txt is still there")
	}
	for _, f := range repoFiles {
		if f.name != "gone.txt" && !bytes.Equal(get(t, r.repo, f.name), f.data) {
			t.Errorf("%s changed", f.name)
		}
	}
}

func TestNoChangeExportsAnEmptyPatch(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	patch := r.export(r.dest, base)
	if patch != "" {
		t.Fatalf("patch = %q", patch)
	}
	if changed, err := workspace.ApplyPatch(r.repo, patch); err != nil || len(changed) != 0 {
		t.Errorf("ApplyPatch of nothing = %v, %v", changed, err)
	}
}

func TestCreatingAHiddenPathIsRefused(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"tests/new.txt", "src/brand.test.ts", "src/deep/er/x/y.test.ts", "eslint.config.mjs"} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			dest := filepath.Join(r.tmp, "blind-"+strings.ReplaceAll(rel, "/", "_"))
			base := r.blindAt(dest)
			put(t, dest, "src/ok.ts", []byte("fine\n"))
			put(t, dest, rel, []byte("smuggled\n"))
			_, err := workspace.ExportPatch(dest, base, hidden)
			wantError(t, err, rel)
		})
	}
}

func TestRecreatingOrEditingAHiddenPathIsRefused(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	put(t, r.dest, "src/top.test.ts", []byte("my own version\n"))
	_, err := workspace.ExportPatch(r.dest, base, hidden)
	wantError(t, err, "src/top.test.ts")
}

func TestATrackedHiddenPathBroughtBackIntoGitIsRefused(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	git(t, r.dest, "update-index", "--no-skip-worktree", "tests/x.txt")
	put(t, r.dest, "tests/x.txt", []byte("changed\n"))
	_, err := workspace.ExportPatch(r.dest, base, hidden)
	wantError(t, err, "tests/x.txt")
}

func TestHiddenDeletionsNeverReachThePatch(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	git(t, r.dest, "update-index", "--no-skip-worktree", "tests/x.txt")
	put(t, r.dest, "src/a.ts", []byte("edited\n"))
	patch := r.export(r.dest, base)
	if strings.Contains(patch, "tests/x.txt") {
		t.Error("the patch deletes a hidden file")
	}
	changed, err := workspace.ApplyPatch(r.repo, patch)
	if err != nil || !slices.Equal(changed, []string{"src/a.ts"}) {
		t.Errorf("ApplyPatch = %v, %v", changed, err)
	}
}

func TestADirtySourceWorktreeIsRefused(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	put(t, r.repo, "src/a.ts", []byte("uncommitted\n"))
	_, err := workspace.BlindWorktree(r.repo, r.dest, hidden)
	wantError(t, err, "uncommitted changes")
	if exists(r.tmp, "blind") {
		t.Error("a refused worktree left its folder")
	}
	git(t, r.repo, "checkout", "--", "src/a.ts")
	put(t, r.repo, "untracked.txt", []byte("x\n"))
	_, err = workspace.BlindWorktree(r.repo, r.dest, hidden)
	wantError(t, err, "uncommitted changes")
}

func TestAConflictingApplyFailsAndChangesNothing(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base := r.blind()
	put(t, r.dest, "src/a.ts", []byte("export const a = 100;\n"))
	put(t, r.dest, "src/b.ts", []byte("export const b = 200;\n"))
	patch := r.export(r.dest, base)
	put(t, r.repo, "src/b.ts", []byte("export const b = 'someone else';\n"))
	_, err := workspace.ApplyPatch(r.repo, patch)
	wantError(t, err, "")
	if !bytes.Equal(get(t, r.repo, "src/a.ts"), original("src/a.ts")) {
		t.Error("src/a.ts changed although the patch failed")
	}
	if got := string(get(t, r.repo, "src/b.ts")); got != "export const b = 'someone else';\n" {
		t.Errorf("src/b.ts = %q", got)
	}
}

func TestRemoveLeavesNoWorktreeRegistered(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.blind()
	real, _ := filepath.EvalSymlinks(r.dest)
	if !strings.Contains(r.registered(), real) {
		t.Fatalf("the worktree is not registered:\n%s", r.registered())
	}
	if err := workspace.Remove(r.dest); err != nil {
		t.Fatal(err)
	}
	if exists(r.tmp, "blind") {
		t.Error("the folder is still there")
	}
	if strings.Contains(r.registered(), "blind") {
		t.Error("the worktree is still registered")
	}
	if got := strings.Count(git(t, r.repo, "worktree", "list"), "\n"); got != 1 {
		t.Errorf("%d worktrees are listed", got)
	}
	if err := workspace.Remove(r.dest); err != nil {
		t.Errorf("removing twice: %v", err)
	}
}

func TestRemoveWorksAfterTheWorkerDirtiedTheWorktree(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.blind()
	put(t, r.dest, "src/new.ts", []byte("x\n"))
	if err := os.Remove(filepath.Join(r.dest, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Remove(r.dest); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(git(t, r.repo, "worktree", "list"), "\n"); got != 1 {
		t.Errorf("%d worktrees are listed", got)
	}
}

func TestAFailedBlindWorktreeLeavesNothingRegistered(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	_, err := workspace.BlindWorktree(filepath.Join(r.tmp, "nope"), r.dest, hidden)
	wantError(t, err, "")
	if got := strings.Count(git(t, r.repo, "worktree", "list"), "\n"); got != 1 {
		t.Errorf("%d worktrees are listed", got)
	}
}

func TestAHiddenGlobThatDoesNotCompileIsRefusedNotIgnored(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	_, err := workspace.BlindWorktree(r.repo, r.dest, []string{"tests/**", "[z-a]"})
	wantError(t, err, "does not compile")
	if exists(r.tmp, "blind") || strings.Contains(r.registered(), "blind") {
		t.Error("a refused worktree was created")
	}
	base := r.blind()
	_, err = workspace.ExportPatch(r.dest, base, []string{"[z-a]"})
	wantError(t, err, "does not compile")
}

func TestExportFoldersCarriesTheChangeInsideTheFoldersAndNothingElse(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base, err := workspace.BlindWorktree(r.repo, r.dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Remove(r.dest) })
	put(t, r.dest, "src/a.ts", []byte("export const a = 99;\n"))
	put(t, r.dest, "src/notes/new.md", []byte("a new note\n"))
	put(t, r.dest, "built/app", []byte("binary the verifier built\n"))
	put(t, r.dest, "README.md", []byte("edited outside\n"))
	patch, err := workspace.ExportFolders(r.dest, base, []string{"src/notes", "src/a.ts"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"diff --git a/src/notes/new.md b/src/notes/new.md", "diff --git a/src/a.ts b/src/a.ts"} {
		if !strings.Contains(patch, want) {
			t.Errorf("patch lacks %q:\n%s", want, patch)
		}
	}
	for _, leaked := range []string{"built/app", "README.md"} {
		if strings.Contains(patch, leaked) {
			t.Errorf("patch carries %s, which is outside the folders:\n%s", leaked, patch)
		}
	}
	if applied, err := workspace.ApplyPatch(r.repo, patch); err != nil || !slices.Equal(applied, []string{"src/a.ts", "src/notes/new.md"}) && !slices.Equal(applied, []string{"src/notes/new.md", "src/a.ts"}) {
		t.Errorf("the patch applies to the repo as %v, %v", applied, err)
	}
}

func TestExportFoldersOfAnUntouchedFolderIsEmpty(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	base, err := workspace.BlindWorktree(r.repo, r.dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Remove(r.dest) })
	put(t, r.dest, "other/file.txt", []byte("elsewhere\n"))
	if patch, err := workspace.ExportFolders(r.dest, base, []string{"src"}); err != nil || patch != "" {
		t.Errorf("patch %q, err %v, want none", patch, err)
	}
}
