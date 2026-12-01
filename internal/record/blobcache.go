package record

import "sync"

// blobCacheMax bounds the bytes the blob cache keeps.
const blobCacheMax = 64 << 20

// blobCache keeps the content of blobs a request's events point at, by sha256. A blob never changes (its name is
// its hash), so an entry is right for as long as the process lives; only its size is limited. It lives in the
// db.Client (Memo), like the event cache.
type blobCache struct {
	mu   sync.Mutex
	m    map[string][]byte
	size int
}

func (h Home) blobCache() *blobCache {
	return h.DB.Memo("record.blobs", func() any { return &blobCache{m: map[string][]byte{}} }).(*blobCache)
}

func (h Home) cachedBlob(sha string) ([]byte, bool) {
	if !h.cachesLogs() || sha == "" {
		return nil, false
	}
	c := h.blobCache()
	c.mu.Lock()
	defer c.mu.Unlock()
	data, ok := c.m[sha]
	return data, ok
}

func (h Home) keepBlob(sha string, data []byte) {
	if !h.cachesLogs() || sha == "" {
		return
	}
	c := h.blobCache()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[sha]; ok || c.size+len(data) > blobCacheMax {
		return
	}
	c.m[sha] = data
	c.size += len(data)
}
