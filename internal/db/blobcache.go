package db

import (
	"container/list"
	"sync"
)

// A blob is addressed by the hash of its bytes, so a copy kept in memory can never be stale: the same hash is the
// same bytes. GetBlob keeps recently read blobs, bounded by blobCacheBytes, so the same picture or report is not
// pulled out of blob_chunks (and across the wire) again and again by one process. A blob larger than
// blobCacheMaxEntry is not kept; it would push everything else out.
const (
	blobCacheBytes    = 32 << 20
	blobCacheMaxEntry = 8 << 20
)

// blobCache is a least-recently-used cache of verified blobs by sha256. The slices it hands out are shared:
// readers must not modify them.
type blobCache struct {
	mu    sync.Mutex
	limit int
	size  int
	lru   *list.List // front is the most recently used; elements hold *blobEntry
	byKey map[string]*list.Element
}

type blobEntry struct {
	sha  string
	data []byte
}

func newBlobCache(limit int) *blobCache {
	return &blobCache{limit: limit, lru: list.New(), byKey: map[string]*list.Element{}}
}

func (c *blobCache) get(sha string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[sha]
	if !ok {
		return nil, false
	}
	c.lru.MoveToFront(el)
	return el.Value.(*blobEntry).data, true
}

func (c *blobCache) put(sha string, data []byte) {
	if len(data) > blobCacheMaxEntry || len(data) > c.limit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byKey[sha]; ok {
		c.lru.MoveToFront(el)
		return
	}
	c.byKey[sha] = c.lru.PushFront(&blobEntry{sha: sha, data: data})
	c.size += len(data)
	for c.size > c.limit {
		last := c.lru.Back()
		e := c.lru.Remove(last).(*blobEntry)
		delete(c.byKey, e.sha)
		c.size -= len(e.data)
	}
}

func (c *Client) blobs() *blobCache {
	return c.Memo("blob-cache", func() any { return newBlobCache(blobCacheBytes) }).(*blobCache)
}
