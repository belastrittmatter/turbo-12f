package contextcreator

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// git runs git in a project repo. Its commits and branches are made with plumbing and a private index file,
// so the person's checkout, index and branch are never touched.
type git struct {
	dir     string
	environ []string
}

func (g git) command(env []string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	cmd.Env = append(append([]string{}, g.environ...), env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

func (g git) out(args ...string) (string, error) {
	b, err := g.command(nil, nil, args...)
	return strings.TrimSpace(string(b)), err
}

// isRepo is true when dir is a git checkout.
func (g git) isRepo() bool {
	_, err := g.out("rev-parse", "--git-dir")
	return err == nil
}

// revParse resolves a ref to a commit; the error says the ref does not exist.
func (g git) revParse(ref string) (string, error) {
	out, err := g.out("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil || out == "" {
		return "", fmt.Errorf("%s is not a commit or branch of %s", ref, g.dir)
	}
	return out, nil
}

// branchExists is true when refs/heads/<name> exists.
func (g git) branchExists(name string) bool {
	_, err := g.out("rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// fileAt is the content of a file at a commit; ok is false when the commit has no such file.
func (g git) fileAt(commit, p string) (content string, ok bool, err error) {
	if _, err := g.out("cat-file", "-e", commit+":"+p); err != nil {
		return "", false, nil
	}
	b, err := g.command(nil, nil, "cat-file", "blob", commit+":"+p)
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

// entry is a file of a tree: mode, blob id and path.
type entry struct {
	mode, sha, path string
}

// filesUnder lists the files at a commit under a folder (every file when the folder is ""), sorted by path.
func (g git) filesUnder(commit, folder string) ([]entry, error) {
	args := []string{"ls-tree", "-r", "-z", commit}
	if folder != "" {
		args = append(args, "--", strings.TrimSuffix(folder, "/")+"/")
	}
	b, err := g.command(nil, nil, args...)
	if err != nil {
		return nil, err
	}
	var out []entry
	for rec := range strings.SplitSeq(string(b), "\x00") {
		if rec == "" {
			continue
		}
		meta, p, ok := strings.Cut(rec, "\t")
		if !ok {
			return nil, fmt.Errorf("git ls-tree: unexpected line %q", rec)
		}
		f := strings.Fields(meta)
		if len(f) != 3 {
			return nil, fmt.Errorf("git ls-tree: unexpected line %q", rec)
		}
		out = append(out, entry{mode: f[0], sha: f[2], path: p})
	}
	slices.SortFunc(out, func(a, b entry) int { return cmp.Compare(a.path, b.path) })
	return out, nil
}

// identity is who is making changes in the repo: its user.email, else $USER, else $LOGNAME.
func (g git) identity(getenv func(string) string) string {
	if email, err := g.out("config", "user.email"); err == nil && email != "" {
		return email
	}
	for _, key := range []string{"USER", "LOGNAME"} {
		if v := getenv(key); v != "" {
			return v
		}
	}
	return "unknown"
}

// tree is an edit of a commit's tree: blobs to write and paths to remove or to take from another path.
type tree struct {
	// put maps a path to the content of a new file.
	put map[string]string
	// move maps a new path to an existing entry (a file kept as it is).
	move map[string]entry
	// remove lists paths that go away.
	remove []string
}

// commit makes a commit on top of base with the edit applied and returns its id. The branch is not created
// here: the caller points a ref at it.
func (g git) commit(base string, edit tree, message string) (string, error) {
	dir, err := os.MkdirTemp("", "t12-cc-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := g.command(env, nil, "read-tree", base); err != nil {
		return "", err
	}
	var info bytes.Buffer
	for _, p := range edit.remove {
		fmt.Fprintf(&info, "0 %s\t%s\x00", strings.Repeat("0", 40), p)
	}
	for _, p := range sortedKeys(edit.put) {
		blob, err := g.command(nil, []byte(edit.put[p]), "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&info, "100644 %s\t%s\x00", strings.TrimSpace(string(blob)), p)
	}
	moved := make([]string, 0, len(edit.move))
	for p := range edit.move {
		moved = append(moved, p)
	}
	slices.Sort(moved)
	for _, p := range moved {
		e := edit.move[p]
		fmt.Fprintf(&info, "%s %s\t%s\x00", e.mode, e.sha, p)
	}
	if info.Len() > 0 {
		if _, err := g.command(env, info.Bytes(), "update-index", "-z", "--index-info"); err != nil {
			return "", err
		}
	}
	treeID, err := g.command(env, nil, "write-tree")
	if err != nil {
		return "", err
	}
	commit, err := g.command(nil, nil, "commit-tree", strings.TrimSpace(string(treeID)), "-p", base, "-m", message)
	if err != nil {
		return "", fmt.Errorf("%v (set user.name and user.email in the repo to make the commit)", err)
	}
	return strings.TrimSpace(string(commit)), nil
}

// createBranch points refs/heads/<name> at commit and fails when the branch exists.
func (g git) createBranch(name, commit string) error {
	_, err := g.out("update-ref", "refs/heads/"+name, commit, strings.Repeat("0", 40))
	return err
}

// holds is true when the branch tip commit has this subject line and every one of files (path to content).
func (g git) holds(commit, subject string, files map[string]string) bool {
	if got, err := g.out("log", "-1", "--format=%s", commit); err != nil || got != subject {
		return false
	}
	for p, want := range files {
		if got, ok, err := g.fileAt(commit, p); err != nil || !ok || got != want {
			return false
		}
	}
	return true
}

// isAncestor is true when commit is in the history of ref.
func (g git) isAncestor(commit, ref string) bool {
	_, err := g.out("merge-base", "--is-ancestor", commit, ref)
	return err == nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// project is where a project lives in the repo.
type project struct {
	Name string
	// Root is the folder the project's paths start in, "chatbridge" for `chatbridge/**`; "" when the profile
	// declares no projects and the repo is the project.
	Root string
	// Named is true when the profile declares projects, so task files name the project.
	Named bool
}

// specsDir is the folder of the living specs and the project frame.
func (p project) rel(parts ...string) string {
	return path.Join(append([]string{p.Root}, parts...)...)
}

// projectOf reads .t12/project.json at the trunk commit, as `t12 prepare` does, and finds the project's root:
// the first path segment of its `paths`.
func projectOf(g git, trunkCommit, name string) (project, error) {
	text, ok, err := g.fileAt(trunkCommit, profile.Path)
	if err != nil {
		return project{}, err
	}
	if !ok {
		return project{}, fmt.Errorf("no %s on the trunk of %s", profile.Path, g.dir)
	}
	prof, err := profile.Parse([]byte(text))
	if err != nil {
		return project{}, fmt.Errorf("%s on the trunk: %v", profile.Path, err)
	}
	names := prof.ProjectNames()
	if len(names) == 0 {
		return project{Name: name}, nil
	}
	p, ok := prof.Projects[name]
	if !ok {
		return project{}, fmt.Errorf("project %q is not declared in %s; the projects are: %s", name, profile.Path, strings.Join(names, ", "))
	}
	root := ""
	for _, glob := range p.Paths {
		first, _, _ := strings.Cut(strings.TrimPrefix(glob, "./"), "/")
		if first == "" || strings.ContainsAny(first, "*?[{") {
			return project{}, fmt.Errorf("cannot find the root of project %s: its path %q does not start with a folder", name, glob)
		}
		if root != "" && first != root {
			return project{}, fmt.Errorf("project %s has paths in more than one top-level folder (%s and %s); the Context creator needs one root", name, root, first)
		}
		root = first
	}
	if root == "" {
		return project{}, fmt.Errorf("project %s has no paths", name)
	}
	return project{Name: name, Root: root, Named: true}, nil
}

// frame is the project frame and the living specs of a project at a commit.
type frame struct {
	Project string
	Has     bool
	Specs   []spec
}

// spec is one living spec: its capability and text.
type spec struct {
	Capability string
	Path       string
	Text       string
}

// frameAt reads `<root>/specs/project.md` and every `<root>/specs/**/spec.md` at a commit.
func frameAt(g git, commit string, p project) (frame, error) {
	var f frame
	text, ok, err := g.fileAt(commit, p.rel("specs", "project.md"))
	if err != nil {
		return f, err
	}
	f.Project, f.Has = text, ok
	entries, err := g.filesUnder(commit, p.rel("specs"))
	if err != nil {
		return f, err
	}
	prefix := p.rel("specs") + "/"
	for _, e := range entries {
		rest := strings.TrimPrefix(e.path, prefix)
		if rest == e.path || path.Base(rest) != "spec.md" || rest == "spec.md" {
			continue
		}
		body, _, err := g.fileAt(commit, e.path)
		if err != nil {
			return f, err
		}
		f.Specs = append(f.Specs, spec{Capability: strings.TrimSuffix(rest, "/spec.md"), Path: e.path, Text: body})
	}
	return f, nil
}

// resolveRepo makes the repo path absolute and checks it is a git checkout.
func resolveRepo(g git, repo string) (git, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return g, err
	}
	g.dir = abs
	if !g.isRepo() {
		return g, errors.New("not a git repository: " + abs)
	}
	// ls-tree is relative to the folder git runs in, cat-file and update-index to the top of the checkout: run in
	// the top, whichever folder of the checkout was given. A bare repo has no top.
	if top, err := g.out("rev-parse", "--show-toplevel"); err == nil && top != "" {
		g.dir = top
	}
	return g, nil
}
