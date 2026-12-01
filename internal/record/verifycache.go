package record

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// VerifiedFor is how long the web server trusts a prefix of a request's log that it verified itself. A log only grows
// (a trigger refuses UPDATE and DELETE on events), so a page that checks the log again reads only the events after
// that prefix, and checks the prefix's last event again to see it is still there, unchanged. Past this age the whole
// log is read and checked again, so an older event edited behind the trigger's back is still found while the server
// runs; the commands that merge and release always check the whole log.
var VerifiedFor = 10 * time.Minute

// verifiedLog is how far this process has verified one request's log.
type verifiedLog struct {
	seq        int    // last event checked; 0 when nothing is held
	prev, hash string // that event's link and hash
	files      string // the request's files stamp when the prefix was checked: a replaced file checks every ref again
	at         time.Time
}

type verifiedLogs struct {
	mu sync.Mutex
	m  map[string]verifiedLog
}

func (h Home) verifiedLogs() *verifiedLogs {
	return h.DB.Memo("record.verified", func() any { return &verifiedLogs{m: map[string]verifiedLog{}} }).(*verifiedLogs)
}

func (c *verifiedLogs) get(req string) verifiedLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[req]
}

// storedVerified is how far the stored snapshot says the log was verified, as a verifiedLog this process can start
// from: only when the files were the same then (stamp) and the verification is not older than VerifiedFor.
func (h Home) storedVerified(req, stamp string) verifiedLog {
	e := h.eventCache().entry(req)
	e.mu.Lock()
	defer e.mu.Unlock()
	h.seedOne(req, e)
	sv := e.snapVer
	if sv.Seq == 0 || sv.Seq > len(e.events) || sv.Files != stamp {
		return verifiedLog{}
	}
	at := time.Unix(sv.At, 0)
	if time.Since(at) >= VerifiedFor {
		return verifiedLog{}
	}
	last := e.events[sv.Seq-1]
	return verifiedLog{seq: sv.Seq, prev: last.Prev, hash: last.Hash, files: stamp, at: at}
}

// verifyIncremental is Verify reading only what this process has not verified yet. Measured on a conversation of
// 2,000 events, a page that checked its release gate read 3.4 MB from the database each time; Neon bills that
// transfer, and the conversation page asks every 2 seconds.
func (h Home) verifyIncremental(req string) []string {
	cache := h.verifiedLogs()
	v := cache.get(req)

	stamp, err := h.fileStamp(req)
	if err != nil {
		return []string{err.Error()}
	}
	if v.seq == 0 {
		v = h.storedVerified(req, stamp)
	}
	if v.files != stamp || time.Since(v.at) >= VerifiedFor {
		v = verifiedLog{}
	}
	after := max(v.seq-1, 0)
	rows, err := h.DB.ReadEvents(h.ctx(), RequestStream(req), int64(after), 0)
	if err != nil {
		return []string{err.Error()}
	}
	prev, first := Genesis(req), 1
	if v.seq > 0 {
		// The first row is the last event verified: it must still be there, with the same hash, or the log was cut or
		// rewritten and the whole of it is checked again. checkChain then checks that event's line once more.
		if len(rows) == 0 || int(rows[0].Seq) != v.seq || rows[0].Hash != v.hash {
			cache.forget(req)
			full := h
			full.cacheEvents = false
			return full.Verify(req)
		}
		prev, first = v.prev, v.seq
	} else if len(rows) == 0 {
		return []string{"request " + req + " has no events"}
	}
	events := make([]Event, 0, len(rows))
	var paths []string
	for _, r := range rows {
		var ev Event
		if err := json.Unmarshal(r.Line, &ev); err != nil {
			return []string{fmt.Sprintf("request %s event %d: %v", req, r.Seq, err)}
		}
		events = append(events, ev)
		if ref, ok := refOf(ev.Detail); ok {
			if p, err := blobPath(ref.Path); err == nil {
				paths = append(paths, p)
			}
		}
	}
	if paths == nil {
		paths = []string{}
	}
	sums, err := h.fileSums(req, paths)
	if err != nil {
		return []string{err.Error()}
	}
	problems := checkChain(req, prev, first, events, rows, sums)
	if len(problems) > 0 {
		cache.forget(req)
		return problems
	}
	at := v.at
	if v.seq == 0 {
		at = time.Now()
	}
	last := events[len(events)-1]
	cache.mu.Lock()
	cache.m[req] = verifiedLog{seq: last.Seq, prev: last.Prev, hash: last.Hash, files: stamp, at: at}
	cache.mu.Unlock()
	e := h.eventCache().entry(req)
	e.mu.Lock()
	h.persistSnapshot(req, e)
	e.mu.Unlock()
	return nil
}

func (c *verifiedLogs) forget(req string) {
	c.mu.Lock()
	delete(c.m, req)
	c.mu.Unlock()
}

// fileStamp changes whenever a file of the request is added, replaced or removed.
func (h Home) fileStamp(req string) (string, error) {
	row, err := h.DB.QueryRow(h.ctx(), `SELECT count(*)::text || ':' || coalesce(sum(rev), 0)::text || ':' || coalesce(max(updated_at)::text, '')
FROM files WHERE scope = $1`, RequestScope(req))
	if err != nil {
		return "", err
	}
	var s string
	return s, row.Scan(&s)
}
