package devops

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	gitName  = "turbo-12f"
	gitEmail = "t12@localhost"
)

type BootstrapResult struct {
	RepoDir     string
	Created     bool
	MainCommit  string
	Project     project.Project
	Preferences project.Preferences
	Verdict     record.Verdict
	Report      record.Ref
}

func InitProject(targetDir string, cat project.Catalogue, projectName, repoSlug string) (BootstrapResult, error) {
	if !filepath.IsAbs(targetDir) {
		return BootstrapResult{}, fmt.Errorf("target dir must be an absolute path, got %q", targetDir)
	}
	if !project.ValidSlug(projectName) || record.ReservedProjectNames[projectName] {
		return BootstrapResult{}, fmt.Errorf("%w: invalid project name %q", ErrBadInput, projectName)
	}
	if _, err := project.ParseHostDiffCapLines(); err != nil {
		return BootstrapResult{}, err
	}
	prod := cat.NewProject(projectName)
	if trimmed := strings.TrimSpace(repoSlug); trimmed != "" {
		prod.Repository = trimmed
	}
	existing, err := inspectTarget(targetDir, prod)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Project: prod}, err
	}
	if existing != nil {
		return BootstrapResult{
			RepoDir:     targetDir,
			MainCommit:  existing.commit,
			Project:     existing.project,
			Preferences: existing.preferences,
		}, nil
	}
	prefs := project.DefaultPreferences()
	if _, problems := project.Parse(mustMarshal(prod), mustMarshal(prefs)); len(problems) > 0 {
		return BootstrapResult{}, fmt.Errorf("catalogue %s gives an invalid project profile:\n  %s", cat.Type, strings.Join(problems, "\n  "))
	}
	files, commit, err := create(targetDir, cat, prod, prefs)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Project: prod, Preferences: prefs}, err
	}
	_ = files
	return BootstrapResult{
		RepoDir:     targetDir,
		Created:     true,
		MainCommit:  commit,
		Project:     prod,
		Preferences: prefs,
	}, nil
}

func Bootstrap(home record.Home, req, targetDir string, cat project.Catalogue, projectName string) (BootstrapResult, error) {
	if !filepath.IsAbs(targetDir) {
		return BootstrapResult{}, fmt.Errorf("target dir must be an absolute path, got %q", targetDir)
	}
	prod := cat.NewProject(projectName)
	existing, err := inspectTarget(targetDir, prod)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Project: prod}, err
	}
	var prefs project.Preferences
	if existing == nil {
		if _, err := project.ParseHostDiffCapLines(); err != nil {
			return BootstrapResult{}, err
		}
		prefs = project.DefaultPreferences()
		if _, problems := project.Parse(mustMarshal(prod), mustMarshal(prefs)); len(problems) > 0 {
			return BootstrapResult{}, fmt.Errorf("catalogue %s gives an invalid project profile:\n  %s", cat.Type, strings.Join(problems, "\n  "))
		}
	}
	res := BootstrapResult{RepoDir: targetDir, Project: prod, Preferences: prefs}
	s := newHostSession(home, req, "", "bootstrap", 0)
	defer s.close()
	if err := s.startStep(); err != nil {
		return res, err
	}
	progress("setup: checking project repository...")
	b := newBuilder(s, "bootstrap")
	switch {
	case existing != nil:
		res.MainCommit = existing.commit
		res.Project, res.Preferences = existing.project, existing.preferences
		b.did("Found %s already bootstrapped as %q at commit %.12s", targetDir, existing.project.Name, existing.commit)
		b.done("Left the repo untouched")
	default:
		progress("setup: creating starter repository...")
		files, commit, err := create(targetDir, cat, prod, prefs)
		if err != nil {
			return res, err
		}
		res.Created, res.MainCommit = true, commit
		b.did("Copied the %s starter template (catalogue version %d) into %s", cat.Type, cat.Version, targetDir)
		b.did("Wrote %s and %s", project.ConfigPath, project.PreferencesPath)
		b.did("Committed on %s and created %s at %.12s", prod.Branches.Main, prod.Branches.Staging, commit)
		b.done("%d files committed", len(files))
		ref, err := s.home.Evidence(req, "", role, fmt.Sprintf("devops-%s-bootstrap.txt", s.stamp), []byte(bootstrapEvidence(cat, files, commit, prod, prefs)))
		if err != nil {
			return res, err
		}
		s.evidence = append(s.evidence, ref)
	}
	progress("setup: repository ready")
	b.notDone("Dependencies are not installed and no command has run; the project gate does that")
	verdict, ref, err := b.finish(s, "Run the project gate on "+prod.Branches.Staging, "Fix the bootstrap problem and rerun it", "Fix the environment and rerun it")
	res.Verdict, res.Report = verdict, ref
	return res, err
}

type bootstrapped struct {
	commit      string
	project     project.Project
	preferences project.Preferences
}

func inspectTarget(dir string, want project.Project) (*bootstrapped, error) {
	entries, err := os.ReadDir(dir)
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, err
	case len(entries) == 0:
		return nil, nil
	}
	if isEmptyClone(dir, entries) {
		return nil, nil
	}
	if !gitio.Exec.IsRepo(dir) {
		return nil, fmt.Errorf("%s exists, is not empty and is not a bootstrapped project repo", dir)
	}
	have, prefs, err := project.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("%s is a git repo but not a bootstrapped project: %v", dir, err)
	}
	if have.Name != want.Name || have.Type != want.Type {
		return nil, fmt.Errorf("%s is already bootstrapped as %q (%s), not %q (%s)", dir, have.Name, have.Type, want.Name, want.Type)
	}
	for _, branch := range []string{have.Branches.Main, have.Branches.Staging} {
		if !gitio.Exec.BranchExists(dir, branch) {
			return nil, fmt.Errorf("%s has no %s branch; it is half bootstrapped", dir, branch)
		}
	}
	commit, err := gitio.Exec.RevParse(dir, have.Branches.Main)
	if err != nil {
		return nil, err
	}
	return &bootstrapped{commit: commit, project: have, preferences: prefs}, nil
}

// isEmptyClone is a clone of a repository that has no commits yet: a bare .git
// and nothing else. GitHub hands that out for every repository the factory
// creates for a new project before its first push, so it counts as an empty
// directory (the remotes are kept by create).
func isEmptyClone(dir string, entries []os.DirEntry) bool {
	if len(entries) != 1 || entries[0].Name() != ".git" || !entries[0].IsDir() || !gitio.Exec.IsRepo(dir) {
		return false
	}
	refs, err := gitio.Run(dir, "for-each-ref", "--count=1")
	return err == nil && refs == ""
}

func remotesOf(dir string) map[string]string {
	out := map[string]string{}
	names, err := gitio.Run(dir, "remote")
	if err != nil {
		return out
	}
	for _, name := range strings.Fields(names) {
		if url, err := gitio.Run(dir, "remote", "get-url", name); err == nil {
			out[name] = url
		}
	}
	return out
}

func create(targetDir string, cat project.Catalogue, prod project.Project, prefs project.Preferences) (files []string, commit string, err error) {
	parent := filepath.Dir(targetDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, "", err
	}
	tmp, err := os.MkdirTemp(parent, ".t12-bootstrap-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	tpl, err := cat.TemplateFS()
	if err != nil {
		return nil, "", err
	}
	if err := copyTree(tpl, tmp); err != nil {
		return nil, "", err
	}
	if err := project.Write(tmp, prod, prefs); err != nil {
		return nil, "", err
	}
	ci := filepath.Join(tmp, filepath.FromSlash(CIPath))
	if err := os.MkdirAll(filepath.Dir(ci), 0o755); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(ci, []byte(CIWorkflow(prod)), 0o644); err != nil {
		return nil, "", err
	}
	git := func(args ...string) (string, error) { return gitio.Run(tmp, args...) }
	steps := [][]string{
		{"init", "-q", "-b", prod.Branches.Main},
		{"config", "user.name", gitName},
		{"config", "user.email", gitEmail},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", fmt.Sprintf("Bootstrap %s from the %s catalogue v%d", prod.Name, cat.Type, cat.Version)},
		{"branch", prod.Branches.Staging},
	}
	for _, args := range steps {
		if _, err := git(args...); err != nil {
			return nil, "", err
		}
	}
	if commit, err = git("rev-parse", "HEAD"); err != nil {
		return nil, "", err
	}
	listing, err := git("ls-files")
	if err != nil {
		return nil, "", err
	}
	files = strings.Split(listing, "\n")
	var remotes map[string]string
	if entries, rerr := os.ReadDir(targetDir); rerr == nil && isEmptyClone(targetDir, entries) {
		remotes = remotesOf(targetDir)
		if err := os.RemoveAll(filepath.Join(targetDir, ".git")); err != nil {
			return nil, "", err
		}
	}
	if err := os.Remove(targetDir); err != nil && !os.IsNotExist(err) {
		return nil, "", err
	}
	if err := os.Rename(tmp, targetDir); err != nil {
		return nil, "", err
	}
	for name, url := range remotes {
		if _, err := gitio.Run(targetDir, "remote", "add", name, url); err != nil {
			return nil, "", err
		}
	}
	return files, commit, nil
}

func copyTree(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dst, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func mustMarshal(v any) []byte {
	data, err := project.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func bootstrapEvidence(cat project.Catalogue, files []string, commit string, prod project.Project, prefs project.Preferences) string {
	slices.Sort(files)
	var b strings.Builder
	fmt.Fprintf(&b, "catalogue: %s v%d\ncommit: %s on %s, %s at the same commit\n\nfiles:\n", cat.Type, cat.Version, commit, prod.Branches.Main, prod.Branches.Staging)
	for _, f := range files {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	fmt.Fprintf(&b, "\n%s\n%s\n%s\n%s", project.ConfigPath, mustMarshal(prod), project.PreferencesPath, mustMarshal(prefs))
	return b.String()
}
