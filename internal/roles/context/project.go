package rolecontext

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	maxOverviewBytes = 8 * 1024
	maxTreeEntries   = 80
	maxReadmeBytes   = 1800
	maxInspectBytes  = 1 << 20
)

func readRegularFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: refusing to read symlink", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("%s: file too large", path)
	}
	return os.ReadFile(path)
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

type projectContext struct {
	Name          string         `json:"name"`
	Type          string         `json:"type"`
	Dir           string         `json:"dir"`
	Repository    string         `json:"repository,omitempty"`
	DefaultBranch string         `json:"default_branch,omitempty"`
	StagingBranch string         `json:"staging_branch,omitempty"`
	Stack         string         `json:"stack,omitempty"`
	RepoOverview  string         `json:"repo_overview,omitempty"`
	Changes       []string       `json:"changes"`
	IDs           []string       `json:"ids"`
	Summary       string         `json:"summary"`
	MustHaves     spec.MustHaves `json:"must_haves"`
	Paused        []string       `json:"paused,omitempty"`
}

func resolveRepoStaging(repo string) (branch, commit string, err error) {
	if cfg, serr := project.StagingConfig(repo); serr == nil {
		staging := cfg.Project.Branches.Staging
		c, rerr := gitio.Exec.RevParse(repo, "refs/heads/"+staging)
		return staging, c, rerr
	}
	staging := project.StagingBranchOf(repo)
	commit, err = gitio.Exec.RevParse(repo, staging)
	if err != nil {
		return "", "", fmt.Errorf("%s has no %s branch: is it a project the factory made? %v", repo, staging, err)
	}
	return staging, commit, nil
}

func loadProject(repoDir string) (*projectContext, error) {
	repo, err := filepath.Abs(repoDir)
	if err != nil {
		return nil, err
	}
	staging, commit, err := resolveRepoStaging(repo)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "t12-project-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	checkout := filepath.Join(tmp, "checkout")
	remove, err := gitio.Exec.DetachedCheckout(repo, checkout, commit)
	if err != nil {
		return nil, err
	}
	defer remove()
	prod, _, err := project.Load(checkout)
	if err != nil {
		return nil, err
	}
	if prod.Branches.Staging == "" {
		prod.Branches.Staging = staging
	}
	pc := &projectContext{
		Name:          prod.Name,
		Type:          prod.Type,
		Dir:           repo,
		Repository:    prod.Repository,
		DefaultBranch: prod.Branches.Main,
		StagingBranch: prod.Branches.Staging,
		Stack:         prod.Stack,
	}
	entries, err := os.ReadDir(filepath.Join(checkout, "openspec", "changes"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	type dated struct {
		change spec.Change
		when   int64
	}
	var changes []dated
	for _, e := range entries {
		if !e.IsDir() || !spec.ValidID(e.Name()) {
			continue
		}
		c, err := spec.Load(checkout, e.Name())
		if err != nil {
			return nil, fmt.Errorf("change %s on %s: %w", e.Name(), staging, err)
		}
		out, err := gitio.Run(repo, "log", "-1", "--format=%ct", commit, "--", filepath.ToSlash(spec.ChangeDir(c.ID)))
		if err != nil {
			return nil, err
		}
		when, _ := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		changes = append(changes, dated{c, when})
	}
	slices.SortStableFunc(changes, func(a, b dated) int { return cmp.Compare(a.when, b.when) })
	var b strings.Builder
	for _, d := range changes {
		c := d.change
		pc.Changes = append(pc.Changes, c.ID)
		pc.MustHaves = c.MustHaves
		fmt.Fprintf(&b, "Change `%s`: %s\n", c.ID, oneLineText(c.Title))
		for _, cp := range c.Capabilities {
			fmt.Fprintf(&b, "- capability `%s` (%s)\n", cp.Name, cp.TaskType())
			for _, r := range cp.Requirements {
				fmt.Fprintf(&b, "  - %s %s\n", r.ID, oneLineText(r.Title))
				pc.IDs = append(pc.IDs, r.ID)
				for _, s := range r.Scenarios {
					pc.IDs = append(pc.IDs, s.ID)
				}
			}
		}
	}
	pc.Summary = b.String()
	if prod.Repository != "" || len(changes) == 0 {
		pc.RepoOverview = buildRepoOverview(checkout, prod)
	}
	return pc, nil
}

func buildRepoOverview(root string, prod project.Project) string {
	var b strings.Builder
	if prod.Repository != "" {
		fmt.Fprintf(&b, "- Repository: %s\n", prod.Repository)
	}
	fmt.Fprintf(&b, "- Branches: main=%s, staging=%s\n", cmp.Or(prod.Branches.Main, project.DefaultMainBranch), cmp.Or(prod.Branches.Staging, StagingBranch))
	if prod.Stack != "" {
		fmt.Fprintf(&b, "- Stack: %s\n", prod.Stack)
	}
	if tree := repoFileSummary(root); len(tree) > 0 {
		b.WriteString("\n### Repository structure\n\n")
		for _, entry := range tree {
			fmt.Fprintf(&b, "- %s\n", entry)
		}
	}
	if manifest := manifestSummary(root); manifest != "" {
		b.WriteString("\n### Manifest summary\n\n" + manifest + "\n")
	}
	if readme := readmeExcerpt(root); readme != "" {
		b.WriteString("\n### README excerpt\n\n" + readme + "\n")
	}
	out := strings.TrimSpace(b.String())
	if len(out) > maxOverviewBytes {
		out = strings.TrimSpace(truncateUTF8(out, maxOverviewBytes-16)) + "\n...(truncated)"
	}
	return out
}

func repoFileSummary(root string) []string {
	skip := map[string]bool{
		".git": true, "node_modules": true, "dist": true, "build": true,
		"vendor": true, ".next": true, "target": true, ".t12": true,
	}
	var entries []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		depth := strings.Count(relSlash, "/") + 1
		if d.IsDir() {
			if skip[d.Name()] {
				return filepath.SkipDir
			}
			if depth <= 2 {
				entries = append(entries, relSlash+"/")
			}
			if depth >= 2 {
				return filepath.SkipDir
			}
		} else if depth <= 2 {
			entries = append(entries, relSlash)
		}
		if len(entries) >= maxTreeEntries {
			return filepath.SkipAll
		}
		return nil
	})
	return entries
}

func manifestSummary(root string) string {
	if data, err := readRegularFile(filepath.Join(root, "package.json"), maxInspectBytes); err == nil {
		var pkg struct {
			Name            string            `json:"name"`
			Description     string            `json:"description"`
			Scripts         map[string]string `json:"scripts"`
			Dependencies    map[string]string `json:"dependencies"`
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			var lines []string
			if pkg.Name != "" {
				lines = append(lines, "package.json name: "+pkg.Name)
			}
			if desc := oneLineText(pkg.Description); desc != "" {
				if len(desc) > 200 {
					desc = truncateUTF8(desc, 200) + "..."
				}
				lines = append(lines, "description: "+desc)
			}
			if len(pkg.Scripts) > 0 {
				keys := make([]string, 0, len(pkg.Scripts))
				for k := range pkg.Scripts {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				lines = append(lines, "scripts: "+strings.Join(keys, ", "))
			}
			var deps []string
			for k := range pkg.Dependencies {
				deps = append(deps, k)
			}
			for k := range pkg.DevDependencies {
				deps = append(deps, k)
			}
			slices.Sort(deps)
			if len(deps) > 25 {
				deps = deps[:25]
			}
			if len(deps) > 0 {
				lines = append(lines, "dependencies: "+strings.Join(deps, ", "))
			}
			return strings.Join(lines, "\n")
		}
	}
	for _, name := range []string{"go.mod", "pyproject.toml", "Cargo.toml"} {
		if data, err := readRegularFile(filepath.Join(root, name), maxInspectBytes); err == nil {
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if len(lines) > 20 {
				lines = lines[:20]
			}
			return name + ":\n" + strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	return ""
}

func readmeExcerpt(root string) string {
	for _, name := range []string{"README.md", "readme.md", "README"} {
		data, err := readRegularFile(filepath.Join(root, name), maxInspectBytes)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if len(text) > maxReadmeBytes {
			text = strings.TrimSpace(truncateUTF8(text, maxReadmeBytes)) + "\n..."
		}
		return text
	}
	return ""
}

func (pc *projectContext) prompt() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## The project already exists: %s\n\n", pc.Name)
	if len(pc.Changes) == 0 {
		b.WriteString("This request maintains or improves an existing repository connected to the factory (not a brand-new starter project).\n\n")
		if pc.RepoOverview != "" {
			b.WriteString(pc.RepoOverview + "\n\n")
		}
		b.WriteString("Your draft `change` is only what this request adds, changes or fixes on top of the existing codebase. " +
			"Focus questions on the requested change rather than asking the person to re-describe the entire existing app, " +
			"and suggest keeping existing pages, look and behavior unchanged unless the request asks to alter them. " +
			"Use `keeps: true` for requirements that guard existing behavior the change must preserve. " +
			"A `quality` capability is needed only when this request changes measured quality numbers.\n")
	} else {
		b.WriteString("This request changes a project the factory built before. What it already has:\n\n")
		b.WriteString(pc.Summary)
		if pc.RepoOverview != "" {
			b.WriteString("\n" + pc.RepoOverview + "\n")
		}
		fmt.Fprintf(&b, "\nYour draft `change` is only what this request adds, changes or fixes. Its `id` must be new (not %s). "+
			"Requirement and scenario ids must be new too: never reuse one listed above; continue the numbering. "+
			"A `quality` capability is needed only when this request changes the project's numbers. "+
			"The must-haves below come from the earlier requests; keep them as they are unless this request changes one "+
			"(for example something that was out of scope is now wanted), and then quote the person's words from this conversation.\n",
			strings.Join(pc.Changes, ", "))
	}
	if len(pc.Paused) > 0 {
		b.WriteString("\n## Paused work from earlier requests\n\nThese parts of earlier requests stopped before they were finished, " +
			"and nothing of them is on the project:\n\n")
		for _, p := range pc.Paused {
			b.WriteString("- " + p + "\n")
		}
		b.WriteString("\nRaise them first, in plain words: say what stopped and ask whether this request should finish them. " +
			"If the person says yes, this change includes their requirements again, with new ids; if a part stopped on " +
			"something the spec did not settle, ask the person to settle it.\n")
	}
	return b.String()
}

func pausedOnProject(home record.Home, repo string) ([]string, error) {
	ids, err := home.Requests()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		events, err := home.Events(id)
		if err != nil {
			return nil, err
		}
		bound := slices.ContainsFunc(events, func(e record.Event) bool {
			r, _ := e.Detail["repo"].(string)
			return e.Type == record.EvProjectBound && r == repo
		})
		if !bound {
			continue
		}
		titles, stopped, merged := map[string]string{}, map[string]string{}, map[string]bool{}
		var order []string
		for _, e := range events {
			switch {
			case e.Type == orchestrator.EvTaskAdded:
				titles[e.Lane], _ = e.Detail["title"].(string)
			case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
				merged[e.Lane] = true
			case e.Type == record.EvProblem && e.Lane != "":
				why, _ := e.Detail["reason"].(string)
				if f, _ := e.Detail["findings"].(string); f != "" {
					why = strings.TrimSpace(strings.TrimPrefix(strings.SplitN(f, "\n", 2)[0], "- [blocking] "))
				}
				if _, seen := stopped[e.Lane]; !seen {
					order = append(order, e.Lane)
				}
				stopped[e.Lane] = why
			}
		}
		for _, lane := range order {
			if !merged[lane] {
				out = append(out, fmt.Sprintf("%s (request %s, part %s): %s", cmp.Or(titles[lane], lane), id, lane, stopped[lane]))
			}
		}
	}
	return out, nil
}
