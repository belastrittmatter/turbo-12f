package qc_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
)

func TestCacheKeyIsTheTreeTheStepAndTheCommand(t *testing.T) {
	t.Parallel()
	base := qc.CacheKey("tree1", "build", []string{"npm", "run", "build"})
	if again := qc.CacheKey("tree1", "build", []string{"npm", "run", "build"}); again != base {
		t.Fatal("the same inputs must give the same key")
	}
	for name, other := range map[string]string{
		"tree":          qc.CacheKey("tree2", "build", []string{"npm", "run", "build"}),
		"step":          qc.CacheKey("tree1", "lint", []string{"npm", "run", "build"}),
		"command":       qc.CacheKey("tree1", "build", []string{"npm", "run", "lint"}),
		"word boundary": qc.CacheKey("tree1", "build", []string{"npm", "run build"}),
		"arguments":     qc.CacheKey("tree1", "build", []string{"npm", "run", "build", "--", "-x"}),
	} {
		if other == base {
			t.Errorf("a different %s must give a different key", name)
		}
	}
	if len(base) != 64 {
		t.Errorf("key %q is not a sha256 hex", base)
	}
}
