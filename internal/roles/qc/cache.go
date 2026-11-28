package qc

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func shortHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

func CacheKey(tree, step string, argv []string) string {
	h := sha256.New()
	h.Write([]byte(tree))
	h.Write([]byte{0})
	h.Write([]byte(step))
	for _, a := range argv {
		h.Write([]byte{0})
		h.Write([]byte(a))
	}
	return hex.EncodeToString(h.Sum(nil))
}

type CacheEntry struct {
	Tree      string   `json:"tree"`
	Step      string   `json:"step"`
	Argv      []string `json:"argv"`
	DurationS float64  `json:"duration_s"`
	Sandbox   string   `json:"sandbox"`
	Output    string   `json:"output"`
}

func cachePath(home record.Home, key string) string {
	return filepath.Join(home.Dir, "qc-cache", key[:2], key+".json")
}

func readCache(home record.Home, key string) (CacheEntry, bool) {
	var e CacheEntry
	if err := store.LoadJSON(cachePath(home, key), &e); err != nil {
		return CacheEntry{}, false
	}
	return e, true
}

func writeCache(home record.Home, key string, e CacheEntry) error {
	p := cachePath(home, key)
	if err := store.MkdirPrivate(filepath.Dir(p)); err != nil {
		return err
	}
	return store.SaveJSON(p, e)
}
