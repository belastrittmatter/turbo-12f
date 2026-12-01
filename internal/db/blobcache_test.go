package db

import "testing"

func TestTheBlobCacheKeepsTheRecentlyUsedWithinItsLimit(t *testing.T) {
	c := newBlobCache(100)
	c.put("a", make([]byte, 40))
	c.put("b", make([]byte, 40))
	if _, ok := c.get("a"); !ok {
		t.Fatal("a was dropped under the limit")
	}
	c.put("c", make([]byte, 40)) // over the limit: the least recently used (b) goes
	if _, ok := c.get("b"); ok {
		t.Fatal("b stayed although it was the least recently used")
	}
	for _, k := range []string{"a", "c"} {
		if _, ok := c.get(k); !ok {
			t.Fatalf("%s was dropped", k)
		}
	}
	if c.size > 100 {
		t.Fatalf("holds %d bytes over a limit of 100", c.size)
	}
	c.put("big", make([]byte, 101))
	if _, ok := c.get("big"); ok {
		t.Fatal("a blob larger than the whole cache was kept")
	}
}
