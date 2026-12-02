package db

import (
	"container/list"
	"sync"
)

const (
	blobCacheBytes    = 32 << 20
	blobCacheMaxEntry = 8 << 20
)

type blobCache struct {
	mu    sync.Mutex
	limit int
	size  int
	lru   *list.List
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
