package record

import (
	"errors"
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Files are named byte strings in a scope ("request:<id>", "run:<name>", "job:<key>", "context:<id>"): the
// table files points each (scope, path) at a content-addressed blob. They replace the folders that used to
// hang off the state home. Paths are relative and use '/'.

// ErrNoFile is what a read of a file that does not exist reports (errors.Is).
var ErrNoFile = errors.New("file not found")

// WriteFile stores data as scope/path, replacing a file of that name, and returns its sha256.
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

// FileSum is the sha256 recorded for scope/path, without reading its bytes.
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

// ReadFile returns the bytes of scope/path, after checking them against the recorded hash.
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

// ReadFiles reads the named files of a scope in one request. A file that does not exist is absent from the
// result; one whose bytes do not hash to its recorded sha256 is an error.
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
	// A zero-length file has no chunk, so the join above misses it.
	if len(out) < len(paths) {
		empty, err := h.DB.Query(h.ctx(), `SELECT path FROM files WHERE scope = $1 AND path = ANY($2::text[]) AND bytes = 0`, scope, db.TextArray(paths))
		if err != nil {
			return nil, err
		}
		err = empty.Each(func(r db.Row) error {
			var p string
			if err := r.Scan(&p); err != nil {
				return err
			}
			if _, ok := out[p]; !ok {
				out[p] = []byte{}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListFiles lists the paths of a scope under prefix (a folder name such as "evidence"), sorted.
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

// DeleteFiles removes the scope's files under prefix (a folder name such as "context/draft"). The blobs stay: they
// are content-addressed and other files may share them.
func (h Home) DeleteFiles(scope, prefix string) error {
	_, err := h.DB.ExecIdem(h.ctx(), `DELETE FROM files WHERE scope = $1 AND starts_with(path, $2)`, scope, strings.TrimSuffix(prefix, "/")+"/")
	return err
}
