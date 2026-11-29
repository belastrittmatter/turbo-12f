package unit

import (
	"context"
	"errors"
	"path"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// evidenceFile is the stored evidence of a run called name, and whether there is one.
func evidenceFile(t testing.TB, h record.Home, task, name string) ([]byte, bool) {
	t.Helper()
	data, err := h.ReadFile(model.RunScope(task), name)
	if errors.Is(err, record.ErrNoFile) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return data, true
}

// evidenceNames lists every evidence file of a run (or archived run), sorted.
func evidenceNames(t testing.TB, h record.Home, task string) []string {
	t.Helper()
	res, err := h.DB.Query(context.Background(), `SELECT path FROM files WHERE scope = $1 ORDER BY path COLLATE "C"`, model.RunScope(task))
	if err != nil {
		t.Fatal(err)
	}
	names, err := db.Collect(res, func(r db.Row) (string, error) {
		var p string
		return p, r.Scan(&p)
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// evidenceGlob lists the evidence files of a run whose name matches the pattern.
func evidenceGlob(t testing.TB, h record.Home, task, pattern string) []string {
	t.Helper()
	var out []string
	for _, name := range evidenceNames(t, h, task) {
		if ok, err := path.Match(pattern, name); err != nil {
			t.Fatal(err)
		} else if ok {
			out = append(out, name)
		}
	}
	return out
}

// hasEvidence says the run holds the evidence file.
func hasEvidence(t testing.TB, h record.Home, task, name string) bool {
	t.Helper()
	_, ok := evidenceFile(t, h, task, name)
	return ok
}
