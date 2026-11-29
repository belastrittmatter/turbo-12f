package system

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNoNonLegacyPackageImportsContextCreator(t *testing.T) {
	t.Parallel()
	const modulePrefix = "github.com/huyle-gradion/turbo-12f/"
	const legacyPrefix = modulePrefix + "internal/contextcreator"
	moduleRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	skipDirs := map[string]bool{
		filepath.Join(moduleRoot, "internal", "contextcreator"):      true,
		filepath.Join(moduleRoot, "cmd", "t12-cc"):                   true,
		filepath.Join(moduleRoot, "tests", "unit", "contextcreator"): true,
		filepath.Join(moduleRoot, "tests", "e2e", "contextcreator"):  true,
		filepath.Join(moduleRoot, "vendor"):                          true,
		filepath.Join(moduleRoot, "docs-site"):                       true,
		filepath.Join(moduleRoot, ".git"):                            true,
	}
	schemaDir := filepath.Join(moduleRoot, "internal", "schema")
	fset := token.NewFileSet()
	err = filepath.WalkDir(moduleRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if skipDirs[path] {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		rel, _ := filepath.Rel(moduleRoot, path)
		inSchema := filepath.Dir(path) == schemaDir
		for _, imp := range f.Imports {
			p, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil {
				continue
			}
			if p == legacyPrefix || strings.HasPrefix(p, legacyPrefix+"/") {
				t.Errorf("%s imports legacy %s", filepath.ToSlash(rel), p)
			}
			if inSchema && strings.HasPrefix(p, modulePrefix) {
				t.Errorf("internal/schema (%s) must stay stdlib-only, imports %s", filepath.ToSlash(rel), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
