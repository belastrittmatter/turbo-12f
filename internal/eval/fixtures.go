package eval

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed testdata/fixtures/*.json
var embeddedFixtures embed.FS

func EmbeddedFixtures() ([]EvalCase, error) {
	names, err := fs.Glob(embeddedFixtures, "testdata/fixtures/*.json")
	if err != nil {
		return nil, err
	}
	return loadFixturesFS(embeddedFixtures, names)
}

func LoadFixturesDir(dir string) ([]EvalCase, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no *.json fixtures found in %s", dir)
	}
	return loadFixturesFS(os.DirFS(dir), names)
}

func loadFixturesFS(fsys fs.FS, names []string) ([]EvalCase, error) {
	slices.Sort(names)
	seen := map[string]bool{}
	cases := make([]EvalCase, 0, len(names))
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, filepath.ToSlash(name))
		if err != nil {
			return nil, err
		}
		var c EvalCase
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if strings.TrimSpace(c.ID) == "" {
			return nil, fmt.Errorf("%s: fixture id is required", name)
		}
		if _, err := ParseRole(string(c.Role)); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s: duplicate fixture id %q", name, c.ID)
		}
		seen[c.ID] = true
		cases = append(cases, c)
	}
	return cases, nil
}
