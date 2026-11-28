package product

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var nonSlugRe = regexp.MustCompile(`[^a-z0-9-]+`)
var multiDashRe = regexp.MustCompile(`-+`)

func sanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		return "repo-app"
	}
	if len(s) < 2 {
		return "repo-" + s
	}
	return s
}

func SlugForRepo(owner, name string, existingBySlug map[string]string, reserved map[string]bool) string {
	repoSlug := strings.ToLower(owner + "/" + name)
	usable := func(candidate string) bool {
		if reserved[candidate] {
			return false
		}
		if cur, ok := existingBySlug[candidate]; ok && !strings.EqualFold(cur, repoSlug) {
			return false
		}
		return true
	}
	base := sanitizeSlug(name)
	if usable(base) {
		return base
	}
	qualified := sanitizeSlug(owner + "-" + name)
	if usable(qualified) {
		return qualified
	}
	sum := sha256.Sum256([]byte(repoSlug))
	suffix := hex.EncodeToString(sum[:])[:6]
	trimmed := qualified
	if len(trimmed) > 33 {
		trimmed = strings.TrimRight(trimmed[:33], "-")
	}
	return trimmed + "-" + suffix
}

func Detect(repoDir, slug, repoSlug, mainBranch, stagingBranch string) (Product, error) {
	if slug == "" {
		if parts := strings.Split(repoSlug, "/"); len(parts) == 2 {
			slug = sanitizeSlug(parts[1])
		} else {
			slug = sanitizeSlug(filepath.Base(repoDir))
		}
	}
	if !nameRe.MatchString(slug) {
		return Product{}, fmt.Errorf("invalid product slug %q", slug)
	}
	if mainBranch == "" {
		mainBranch = DefaultMainBranch
	}
	if stagingBranch == "" {
		stagingBranch = DefaultStagingBranch
		if mainBranch == DefaultStagingBranch {
			stagingBranch = "t12-staging"
		}
	}
	p := defaultProduct()
	p.Name = slug
	p.Repository = strings.TrimSpace(repoSlug)
	p.Type = "web-app"
	p.Branches = Branches{Main: mainBranch, Staging: stagingBranch}

	switch {
	case fileExists(filepath.Join(repoDir, "package.json")):
		applyNodeProfile(repoDir, &p)
	case fileExists(filepath.Join(repoDir, "go.mod")):
		applyGoProfile(&p)
	case fileExists(filepath.Join(repoDir, "pyproject.toml")) || fileExists(filepath.Join(repoDir, "requirements.txt")):
		applyPythonProfile(repoDir, &p)
	case fileExists(filepath.Join(repoDir, "Cargo.toml")):
		applyRustProfile(&p)
	default:
		target := cmp.Or(strings.TrimSpace(repoSlug), slug)
		return Product{}, fmt.Errorf("unsupported repository stack for %s: could not detect Node.js, Go, Python, or Rust; set commands in %s", target, ProductPath)
	}

	raw, err := Marshal(p)
	if err != nil {
		return Product{}, err
	}
	if _, problems := Parse(raw, nil); len(problems) > 0 {
		return Product{}, fmt.Errorf("detected profile invalid: %s", strings.Join(problems, "; "))
	}
	return p, nil
}

func fileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

type packageJSON struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func applyNodeProfile(repoDir string, p *Product) {
	pkg := readPackageJSON(repoDir)
	pm := detectNodePM(repoDir)
	runScript := func(name string) []string {
		switch pm {
		case "bun":
			return []string{"bun", "run", name}
		case "pnpm":
			return []string{"npx", "pnpm", "run", name}
		case "yarn":
			return []string{"yarn", name}
		default:
			return []string{"npm", "run", name}
		}
	}
	install := []string{"npm", "install"}
	switch pm {
	case "bun":
		install = []string{"bun", "install", "--frozen-lockfile"}
	case "pnpm":
		install = []string{"npx", "pnpm", "install", "--frozen-lockfile"}
	case "yarn":
		install = []string{"yarn", "install", "--frozen-lockfile"}
	default:
		if fileExists(filepath.Join(repoDir, "package-lock.json")) {
			install = []string{"npm", "ci"}
		}
	}

	pickScript := func(names ...string) []string {
		for _, name := range names {
			if strings.TrimSpace(pkg.Scripts[name]) != "" {
				return runScript(name)
			}
		}
		return nil
	}

	buildCmd := pickScript("build")
	if buildCmd == nil {
		buildCmd = []string{"true"}
	}
	lintCmd := pickScript("lint")
	if lintCmd == nil {
		lintCmd = []string{"true"}
	}
	typecheckCmd := pickScript("typecheck", "check-types", "tsc")
	if typecheckCmd == nil {
		typecheckCmd = []string{"true"}
	}
	unitCmd := pickScript("test", "test:unit")
	if unitCmd == nil {
		unitCmd = []string{"true"}
	}
	deployCmd := pickScript("deploy:dry-run")
	if deployCmd == nil {
		deployCmd = buildCmd
	}

	deps := packageDeps(pkg)

	unitFiles := []string{"node", "--test", FilesPlaceholder}
	switch {
	case deps["vitest"] != "" || deps["@effect/vitest"] != "":
		if pm == "bun" {
			unitFiles = []string{"bunx", "vitest", "run", FilesPlaceholder}
		} else {
			unitFiles = []string{"npx", "vitest", "run", FilesPlaceholder}
		}
	case deps["jest"] != "":
		unitFiles = []string{"npx", "jest", FilesPlaceholder}
	case pm == "bun":
		unitFiles = []string{"bun", "test", FilesPlaceholder}
	}

	var srcGlobs []string
	for _, d := range []string{"src", "app", "pages", "lib", "packages"} {
		if dirExists(filepath.Join(repoDir, d)) {
			srcGlobs = append(srcGlobs, d+"/**")
		}
	}
	if len(srcGlobs) == 0 {
		srcGlobs = []string{"**/*"}
	}
	testGlobs := []string{"**/*.test.*", "**/*.spec.*"}
	for _, d := range []string{"test", "tests", "__tests__"} {
		if dirExists(filepath.Join(repoDir, d)) {
			testGlobs = append(testGlobs, d+"/**")
		}
	}

	p.CageImage = "node:26-bookworm"
	if pm == "bun" {
		p.CageImage = "oven/bun:1"
	}
	p.Stack = detectNodeStack(repoDir, deps)
	p.Commands = Commands{
		Install:      install,
		Build:        buildCmd,
		Lint:         lintCmd,
		Typecheck:    typecheckCmd,
		Unit:         unitCmd,
		UnitFiles:    unitFiles,
		E2E:          pickScript("test:e2e", "e2e"),
		DeployDryRun: deployCmd,
	}
	p.Globs = Globs{Source: srcGlobs, Test: testGlobs}
}

func detectNodePM(repoDir string) string {
	switch {
	case fileExists(filepath.Join(repoDir, "bun.lock")) || fileExists(filepath.Join(repoDir, "bun.lockb")):
		return "bun"
	case fileExists(filepath.Join(repoDir, "pnpm-lock.yaml")):
		return "pnpm"
	case fileExists(filepath.Join(repoDir, "yarn.lock")):
		return "yarn"
	default:
		return "npm"
	}
}

func detectNodeStack(repoDir string, deps map[string]string) string {
	var parts []string
	switch {
	case deps["next"] != "":
		parts = append(parts, "Next.js")
	case deps["react"] != "":
		parts = append(parts, "React")
	case deps["vue"] != "":
		parts = append(parts, "Vue")
	case deps["svelte"] != "":
		parts = append(parts, "Svelte")
	case deps["astro"] != "":
		parts = append(parts, "Astro")
	case deps["hono"] != "":
		parts = append(parts, "Hono")
	case deps["express"] != "":
		parts = append(parts, "Express")
	}
	if hasEffectDep(deps) {
		parts = append(parts, "Effect")
	}
	if hasWorkers(repoDir, deps) {
		parts = append(parts, "Cloudflare Workers")
	}
	if deps["typescript"] != "" || fileExists(filepath.Join(repoDir, "tsconfig.json")) {
		parts = append(parts, "TypeScript")
	} else {
		parts = append(parts, "Node.js")
	}
	return strings.Join(parts, " / ")
}

const (
	StackTagTypeScript        = "typescript"
	StackTagJavaScript        = "javascript"
	StackTagNodeJS            = "nodejs"
	StackTagEffect            = "effect"
	StackTagCloudflareWorkers = "cloudflare-workers"
	StackTagGo                = "go"
	StackTagPython            = "python"
	StackTagRust              = "rust"
)

var validStackTags = map[string]bool{
	StackTagTypeScript:        true,
	StackTagJavaScript:        true,
	StackTagNodeJS:            true,
	StackTagEffect:            true,
	StackTagCloudflareWorkers: true,
	StackTagGo:                true,
	StackTagPython:            true,
	StackTagRust:              true,
}

func ValidStackTag(tag string) bool {
	return validStackTags[tag]
}

func StackTags(stack string) map[string]bool {
	words := tokenizeStackWords(stack)
	tags := make(map[string]bool)
	for i, w := range words {
		if validStackTags[w] {
			tags[w] = true
		}
		if w == "cloudflare" && i+1 < len(words) && words[i+1] == "workers" {
			tags[StackTagCloudflareWorkers] = true
		}
		if w == "node" && i+1 < len(words) && words[i+1] == "js" {
			tags[StackTagNodeJS] = true
		}
	}
	return tags
}

func StackTagsIn(stack, repoDir string) map[string]bool {
	tags := StackTags(stack)
	if strings.TrimSpace(repoDir) == "" {
		return tags
	}
	deps := packageDeps(readPackageJSON(repoDir))
	if hasWorkers(repoDir, deps) {
		tags[StackTagCloudflareWorkers] = true
	}
	if hasEffectDep(deps) {
		tags[StackTagEffect] = true
	}
	return tags
}

func readPackageJSON(repoDir string) packageJSON {
	var pkg packageJSON
	if data, err := readOptional(filepath.Join(repoDir, "package.json")); err == nil && data != nil {
		_ = json.Unmarshal(data, &pkg)
	}
	return pkg
}

func packageDeps(pkg packageJSON) map[string]string {
	deps := make(map[string]string, len(pkg.Dependencies)+len(pkg.DevDependencies))
	maps.Copy(deps, pkg.Dependencies)
	maps.Copy(deps, pkg.DevDependencies)
	return deps
}

func tokenizeStackWords(stack string) []string {
	raw := strings.FieldsFunc(strings.ToLower(stack), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-')
	})
	var words []string
	for _, w := range raw {
		w = strings.Trim(w, "-")
		if w != "" {
			words = append(words, w)
		}
	}
	return words
}

func hasEffectDep(deps map[string]string) bool {
	for k, v := range deps {
		if v != "" && (k == "effect" || strings.HasPrefix(k, "@effect/")) {
			return true
		}
	}
	return false
}

func hasWorkers(repoDir string, deps map[string]string) bool {
	if deps["wrangler"] != "" || deps["@cloudflare/workers-types"] != "" {
		return true
	}
	for _, name := range []string{"wrangler.toml", "wrangler.jsonc", "wrangler.json"} {
		if fileExists(filepath.Join(repoDir, name)) {
			return true
		}
	}
	return false
}

func applyGoProfile(p *Product) {
	p.Stack = "Go"
	p.CageImage = "golang:1.24-bookworm"
	p.Commands = Commands{
		Install:      []string{"go", "mod", "download"},
		Build:        []string{"go", "build", "./..."},
		Lint:         []string{"go", "vet", "./..."},
		Typecheck:    []string{"go", "test", "-run=^$", "./..."},
		Unit:         []string{"go", "test", "./..."},
		UnitFiles:    []string{"sh", "-c", `n=$#; for f do case "$f" in */*) d="./${f%/*}";; *) d=".";; esac; set -- "$@" "$d"; done; shift "$n"; exec go test "$@"`, "--", FilesPlaceholder},
		DeployDryRun: []string{"go", "build", "./..."},
	}
	p.Globs = Globs{
		Source: []string{"**/*.go"},
		Test:   []string{"**/*_test.go"},
	}
}

func applyPythonProfile(repoDir string, p *Product) {
	p.Stack = "Python"
	p.CageImage = "python:3.12-slim"
	install := []string{"python3", "-m", "pip", "install", "-e", "."}
	if fileExists(filepath.Join(repoDir, "requirements.txt")) {
		install = []string{"python3", "-m", "pip", "install", "-r", "requirements.txt"}
	}
	p.Commands = Commands{
		Install:      install,
		Build:        []string{"python3", "-m", "compileall", "-q", "."},
		Lint:         []string{"true"},
		Typecheck:    []string{"true"},
		Unit:         []string{"pytest"},
		UnitFiles:    []string{"pytest", FilesPlaceholder},
		DeployDryRun: []string{"python3", "-m", "compileall", "-q", "."},
	}
	p.Globs = Globs{
		Source: []string{"**/*.py"},
		Test:   []string{"**/test_*.py", "**/*_test.py"},
	}
}

func applyRustProfile(p *Product) {
	p.Stack = "Rust"
	p.CageImage = "rust:1-bookworm"
	p.Commands = Commands{
		Install:      []string{"cargo", "fetch"},
		Build:        []string{"cargo", "build"},
		Lint:         []string{"cargo", "clippy"},
		Typecheck:    []string{"cargo", "check"},
		Unit:         []string{"cargo", "test"},
		UnitFiles:    []string{"sh", "-c", `n=$#; has=0; for f do case "$f" in tests/*/*.rs) ;; tests/*.rs) b=${f#tests/}; set -- "$@" --test "${b%.rs}"; has=1;; esac; done; shift "$n"; if [ "$has" = 1 ]; then exec cargo test "$@"; fi; exec cargo test`, "--", FilesPlaceholder},
		DeployDryRun: []string{"cargo", "build"},
	}
	p.Globs = Globs{
		Source: []string{"src/**/*.rs"},
		Test:   []string{"tests/**/*.rs", "src/**/*test*.rs"},
	}
}
