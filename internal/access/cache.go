package access

import (
	"sync"
	"time"
)

const (
	headFresh   = 5 * time.Second
	snapshotTTL = 30 * time.Second
	userTTL     = 30 * time.Second
	maxUsers    = 1024
)

type cache struct {
	mu   sync.Mutex
	now  func() time.Time
	gen  uint64
	head struct {
		rev int64
		at  time.Time
		ok  bool
	}
	snap struct {
		st  State
		rev int64
		at  time.Time
		ok  bool
	}
	users map[string]cachedUser
}

type cachedUser struct {
	u       User
	rev     int64
	at      time.Time
	expires float64
}

func newCache() *cache { return &cache{now: time.Now, users: map[string]cachedUser{}} }

func (c *cache) invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gen++
	c.head.ok, c.snap.ok = false, false
	clear(c.users)
	c.mu.Unlock()
}

func (c *cache) forgetUser(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gen++
	delete(c.users, key)
	c.mu.Unlock()
}

func (c *cache) seen(rev int64, gen uint64) {
	c.mu.Lock()
	if c.gen == gen {
		c.noteHead(rev)
	}
	c.mu.Unlock()
}

func (c *cache) noteHead(rev int64) {
	if !c.head.ok || rev >= c.head.rev {
		c.head.rev, c.head.at, c.head.ok = rev, c.now(), true
	}
}

func (s Store) headRev() (rev int64, gen uint64, err error) {
	c := s.cache
	c.mu.Lock()
	gen = c.gen
	if c.head.ok && c.now().Sub(c.head.at) < headFresh {
		rev = c.head.rev
		c.mu.Unlock()
		return rev, gen, nil
	}
	c.mu.Unlock()
	res, err := s.DB.Query(bg(), `SELECT rev FROM access_head`)
	if err != nil {
		return 0, gen, err
	}
	if err := res.Row(0).Scan(&rev); err != nil {
		return 0, gen, err
	}
	c.seen(rev, gen)
	return rev, gen, nil
}

func (s Store) cachedSnapshot() (st State, gen uint64, ok bool, err error) {
	c := s.cache
	rev, gen, err := s.headRev()
	if err != nil {
		return State{}, 0, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen == gen && c.snap.ok && c.snap.rev == rev && c.now().Sub(c.snap.at) < snapshotTTL {
		return c.snap.st.clone(), gen, true, nil
	}
	return State{}, gen, false, nil
}

func (c *cache) storeSnapshot(st State, rev int64, gen uint64) {
	c.mu.Lock()
	if c.gen == gen {
		c.snap.st, c.snap.rev, c.snap.at, c.snap.ok = st.clone(), rev, c.now(), true
		c.noteHead(rev)
	}
	c.mu.Unlock()
}

func (s Store) cachedUserFor(key string) (u User, gen uint64, ok bool, err error) {
	c := s.cache
	rev, gen, err := s.headRev()
	if err != nil {
		return User{}, 0, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, found := c.users[key]
	if found && c.gen == gen && e.rev == rev && c.now().Sub(e.at) < userTTL && unix(s.now()) < e.expires {
		return e.u, gen, true, nil
	}
	return User{}, gen, false, nil
}

func (c *cache) storeUser(key string, u User, rev int64, expires float64, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return
	}
	if len(c.users) >= maxUsers {
		clear(c.users)
	}
	c.users[key] = cachedUser{u: u, rev: rev, at: c.now(), expires: expires}
	c.noteHead(rev)
}

func (s Store) Invalidate() { s.cache.invalidate() }
