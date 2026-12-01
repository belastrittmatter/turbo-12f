package access

import (
	"sync"
	"time"
)

// Every signed-in request reads the identity tables: who the session belongs to, and what the people, teams and
// workspaces allow. Over the HTTP database API that is a few KB per request, almost always the same bytes. A
// process therefore keeps what it read and asks the database for one small number, the access_head revision,
// which every change to those tables moves (a write is one transaction that starts by moving it).
//
//   - head is the revision as last seen. It is trusted for headFresh, then asked again.
//   - a snapshot (Read) is reused while its revision is the head's and it is younger than snapshotTTL; the TTL
//     bounds what the revision cannot see (waiting sign-up requests expiring by the clock).
//   - a user (User) is reused while its revision is the head's and it is younger than userTTL. Signing out deletes
//     a session without moving the revision, so another instance's sign-out reaches this one within userTTL; a
//     change made by this process, including its own sign-out, drops the cache at once.
//
// A change made by another process is visible here within headFresh when it moves the revision and within the
// TTLs otherwise, so nothing is older than snapshotTTL plus headFresh.
const (
	headFresh   = 5 * time.Second
	snapshotTTL = 30 * time.Second
	userTTL     = 30 * time.Second
	maxUsers    = 1024
)

type cache struct {
	mu   sync.Mutex
	now  func() time.Time
	gen  uint64 // moves on every local invalidation, so a read that started before one is not stored after it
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

// invalidate forgets everything: the caller has just changed the tables, or must not see old rows again.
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

// seen records a revision read from the database just now.
func (c *cache) seen(rev int64, gen uint64) {
	c.mu.Lock()
	if c.gen == gen {
		c.noteHead(rev)
	}
	c.mu.Unlock()
}

// noteHead records a revision just read from the database; revisions only grow, so an older one never replaces a newer.
func (c *cache) noteHead(rev int64) {
	if !c.head.ok || rev >= c.head.rev {
		c.head.rev, c.head.at, c.head.ok = rev, c.now(), true
	}
}

// headRev returns the revision, from the process's last look when that is recent and from the database otherwise.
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

// cachedSnapshot returns the snapshot a Read may reuse. gen is the cache's generation when the revision was read;
// pass it to storeSnapshot so a snapshot read across an invalidation is dropped.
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

// cachedUserFor returns the account of a session the process read recently, if nothing it could depend on moved.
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

// Invalidate drops what the Store remembers, so its next read asks the database. Every writer in this package does
// it by itself; it is for a test that changes the identity tables with plain SQL (and moves access_head, as every
// writer must).
func (s Store) Invalidate() { s.cache.invalidate() }
