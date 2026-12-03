package record

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

var ErrNoFile = errors.New("file not found")

func (h Home) WriteFile(scope, path string, data []byte) (string, error) {
	sum, err := h.DB.PutBlob(h.ctx(), data)
	if err != nil {
		return "", err
	}
	_, err = h.DB.ExecIdem(h.ctx(), `
INSERT INTO files (scope, path, sha256, bytes) VALUES ($1, $2, $3, $4)
ON CONFLICT (scope, path) DO UPDATE SET sha256 = EXCLUDED.sha256, bytes = EXCLUDED.bytes, rev = files.rev + 1, updated_at = now()
WHERE files.sha256 <> EXCLUDED.sha256`, scope, path, sum, int64(len(data)))
	return sum, err
}

func (h Home) FileSum(scope, path string) (string, error) {
	row, err := h.DB.QueryRow(h.ctx(), `SELECT sha256 FROM files WHERE scope = $1 AND path = $2`, scope, path)
	if errors.Is(err, db.ErrNotFound) {
		return "", ErrNoFile
	}
	if err != nil {
		return "", err
	}
	var sum string
	return sum, row.Scan(&sum)
}

func (h Home) ReadFile(scope, path string) ([]byte, error) {
	got, err := h.ReadFiles(scope, []string{path})
	if err != nil {
		return nil, err
	}
	data, ok := got[path]
	if !ok {
		return nil, ErrNoFile
	}
	return data, nil
}

func (h Home) ReadFiles(scope string, paths []string) (map[string][]byte, error) {
	res, err := h.DB.Query(h.ctx(), `
SELECT f.path, f.sha256, c.data, c.encoding FROM files f JOIN blob_chunks c ON c.sha256 = f.sha256
WHERE f.scope = $1 AND f.path = ANY($2::text[]) ORDER BY f.path, c.idx`, scope, db.TextArray(paths))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	sums := map[string]string{}
	err = res.Each(func(r db.Row) error {
		var p, sum, enc string
		var stored []byte
		if err := r.Scan(&p, &sum, &stored, &enc); err != nil {
			return err
		}
		part, err := db.UnpackChunk(stored, enc)
		if err != nil {
			return errors.New("file " + p + " is damaged in the database: " + err.Error())
		}
		out[p], sums[p] = append(out[p], part...), sum
		return nil
	})
	if err != nil {
		return nil, err
	}
	for p, data := range out {
		if db.BlobHash(data) != sums[p] {
			return nil, fmt.Errorf("file %s is damaged in the database: %d bytes hash to %s, recorded %s", p, len(data), db.BlobHash(data), sums[p])
		}
	}
	if len(out) < len(paths) {
		if err := h.readStoredElsewhere(scope, paths, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (h Home) ListFiles(scope, prefix string) ([]string, error) {
	res, err := h.DB.Query(h.ctx(), `SELECT path FROM files WHERE scope = $1 AND starts_with(path, $2) ORDER BY path`,
		scope, strings.TrimSuffix(prefix, "/")+"/")
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (string, error) {
		var p string
		return p, r.Scan(&p)
	})
}

func (h Home) DeleteFiles(scope, prefix string) error {
	_, err := h.DB.ExecIdem(h.ctx(), `DELETE FROM files WHERE scope = $1 AND starts_with(path, $2)`, scope, strings.TrimSuffix(prefix, "/")+"/")
	return err
}

const objectReadWorkers = 8

// readStoredElsewhere fills out with the files of paths that have no chunks in blob_chunks: empty files, and files
// whose bytes live in the R2 bucket (blobs.store = 'r2'), which GetBlob reads and checks against its hash.
func (h Home) readStoredElsewhere(scope string, paths []string, out map[string][]byte) error {
	res, err := h.DB.Query(h.ctx(), `SELECT path, sha256, bytes FROM files WHERE scope = $1 AND path = ANY($2::text[])`, scope, db.TextArray(paths))
	if err != nil {
		return err
	}
	byPath := map[string]string{}
	var shas []string
	seen := map[string]bool{}
	err = res.Each(func(r db.Row) error {
		var p, sum string
		var size int64
		if err := r.Scan(&p, &sum, &size); err != nil {
			return err
		}
		if _, ok := out[p]; ok {
			return nil
		}
		if size == 0 {
			out[p] = []byte{}
			return nil
		}
		byPath[p] = sum
		if !seen[sum] {
			seen[sum] = true
			shas = append(shas, sum)
		}
		return nil
	})
	if err != nil || len(shas) == 0 {
		return err
	}
	blobs := make([][]byte, len(shas))
	errs := make([]error, len(shas))
	var wg sync.WaitGroup
	slots := make(chan struct{}, objectReadWorkers)
	for i, sum := range shas {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			blobs[i], errs[i] = h.DB.GetBlob(h.ctx(), sum)
		}()
	}
	wg.Wait()
	got := make(map[string][]byte, len(shas))
	for i, sum := range shas {
		if errors.Is(errs[i], db.ErrNotFound) {
			continue
		}
		if errs[i] != nil {
			return fmt.Errorf("a file is damaged in the database: %w", errs[i])
		}
		got[sum] = blobs[i]
	}
	for p, sum := range byPath {
		if data, ok := got[sum]; ok {
			out[p] = data
		}
	}
	return nil
}
