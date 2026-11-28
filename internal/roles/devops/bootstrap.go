package devops

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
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
	Product     product.Product
	Preferences product.Preferences
	Verdict     record.Verdict
	Report      record.Ref
}

func InitProduct(targetDir string, cat product.Catalogue, productName, repoSlug string) (BootstrapResult, error) {
	if !filepath.IsAbs(targetDir) {
		return BootstrapResult{}, fmt.Errorf("target dir must be an absolute path, got %q", targetDir)
	}
	if !product.ValidSlug(productName) || record.ReservedProductNames[productName] {
		return BootstrapResult{}, fmt.Errorf("%w: invalid product name %q", ErrBadInput, productName)
	}
	if _, err := product.ParseHostDiffCapLines(); err != nil {
		return BootstrapResult{}, err
	}
	prod := cat.NewProduct(productName)
	if trimmed := strings.TrimSpace(repoSlug); trimmed != "" {
		prod.Repository = trimmed
	}
	existing, err := inspectTarget(targetDir, prod)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Product: prod}, err
	}
	if existing != nil {
		return BootstrapResult{
			RepoDir:     targetDir,
			MainCommit:  existing.commit,
			Product:     existing.product,
			Preferences: existing.preferences,
		}, nil
	}
	prefs := product.DefaultPreferences()
	if _, problems := product.Parse(mustMarshal(prod), mustMarshal(prefs)); len(problems) > 0 {
		return BootstrapResult{}, fmt.Errorf("catalogue %s gives an invalid product profile:\n  %s", cat.Type, strings.Join(problems, "\n  "))
	}
	files, commit, err := create(targetDir, cat, prod, prefs)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Product: prod, Preferences: prefs}, err
	}
	_ = files
	return BootstrapResult{
		RepoDir:     targetDir,
		Created:     true,
		MainCommit:  commit,
		Product:     prod,
		Preferences: prefs,
	}, nil
}

func Bootstrap(home record.Home, req, targetDir string, cat product.Catalogue, productName string) (BootstrapResult, error) {
	if !filepath.IsAbs(targetDir) {
		return BootstrapResult{}, fmt.Errorf("target dir must be an absolute path, got %q", targetDir)
	}
	prod := cat.NewProduct(productName)
	existing, err := inspectTarget(targetDir, prod)
	if err != nil {
		return BootstrapResult{RepoDir: targetDir, Product: prod}, err
	}
	var prefs product.Preferences
	if existing == nil {
		if _, err := product.ParseHostDiffCapLines(); err != nil {
			return BootstrapResult{}, err
		}
		prefs = product.DefaultPreferences()
		if _, problems := product.Parse(mustMarshal(prod), mustMarshal(prefs)); len(problems) > 0 {
			return BootstrapResult{}, fmt.Errorf("catalogue %s gives an invalid product profile:\n  %s", cat.Type, strings.Join(problems, "\n  "))
		}
	}
	res := BootstrapResult{RepoDir: targetDir, Product: prod, Preferences: prefs}
	s := newHostSession(home, req, "", "bootstrap", 0)
	defer s.close()
	if err := s.startStep(); err != nil {
		return res, err
	}
	progress("setup: checking product repository...")
	b := newBuilder(s, "bootstrap")
	switch {
	case existing != nil:
		res.MainCommit = existing.commit
		res.Product, res.Preferences = existing.product, existing.preferences
		b.did("Found %s already bootstrapped as %q at commit %.12s", targetDir, existing.product.Name, existing.commit)
		b.done("Left the repo untouched")
	default:
		progress("setup: creating starter repository...")
		files, commit, err := create(targetDir, cat, prod, prefs)
		if err != nil {
			return res, err
		}
		res.Created, res.MainCommit = true, commit
		b.did("Copied the %s starter template (catalogue version %d) into %s", cat.Type, cat.Version, targetDir)
		b.did("Wrote %s and %s", product.ProductPath, product.PreferencesPath)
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
	product     product.Product
	preferences product.Preferences
}

func inspectTarget(dir string, want product.Product) (*bootstrapped, error) {
	entries, err := os.ReadDir(dir)
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, err
	case len(entries) == 0:
		return nil, nil
	}
	if !gitio.Exec.IsRepo(dir) {
		return nil, fmt.Errorf("%s exists, is not empty and is not a bootstrapped product repo", dir)
	}
	have, prefs, err := product.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("%s is a git repo but not a bootstrapped product: %v", dir, err)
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
	return &bootstrapped{commit: commit, product: have, preferences: prefs}, nil
}

func create(targetDir string, cat product.Catalogue, prod product.Product, prefs product.Preferences) (files []string, commit string, err error) {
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
	if err := product.Write(tmp, prod, prefs); err != nil {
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
	if err := os.Remove(targetDir); err != nil && !os.IsNotExist(err) {
		return nil, "", err
	}
	if err := os.Rename(tmp, targetDir); err != nil {
		return nil, "", err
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
	data, err := product.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func bootstrapEvidence(cat product.Catalogue, files []string, commit string, prod product.Product, prefs product.Preferences) string {
	slices.Sort(files)
	var b strings.Builder
	fmt.Fprintf(&b, "catalogue: %s v%d\ncommit: %s on %s, %s at the same commit\n\nfiles:\n", cat.Type, cat.Version, commit, prod.Branches.Main, prod.Branches.Staging)
	for _, f := range files {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	fmt.Fprintf(&b, "\n%s\n%s\n%s\n%s", product.ProductPath, mustMarshal(prod), product.PreferencesPath, mustMarshal(prefs))
	return b.String()
}
