package record

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// EventCacheTTL is how long a process trusts that a request's log has not grown since it last looked. A log only
// grows (a trigger refuses UPDATE and DELETE), so a cached prefix is always right; the TTL only bounds how long a
// reader can miss an event another process appended. 0 asks the database on every read, but still fetches only the
// events after the ones already held.
var EventCacheTTL = time.Second

// primeRows is how many events one bulk request returns.
const primeRows = 4000

// eventCache holds, per request, the verified prefix of its log as decoded events and as stored rows. It lives in the
// db.Client (Memo), so it is private to one database and schema and goes away with the Client.
type eventCache struct {
	mu sync.Mutex
	m  map[string]*eventEntry
}

type eventEntry struct {
	mu      sync.Mutex
	events  []Event
	checked time.Time

	// What the stored snapshot (snapshot.go) holds of this log. seeded says the held events came from it and the next
	// read must begin with the last of them, to prove the log still has it.
	snapTried  bool
	seeded     bool
	noSnap     bool
	snapSeq    int
	snapVerSeq int
	snapVer    snapshotVerified
}

func (h Home) eventCache() *eventCache {
	return h.DB.Memo("record.events", func() any { return &eventCache{m: map[string]*eventEntry{}} }).(*eventCache)
}

func (c *eventCache) entry(req string) *eventEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.m[req]
	if e == nil {
		e = &eventEntry{}
		c.m[req] = e
	}
	return e
}

// forget drops what the cache holds for a request, for when its log is deleted.
func (c *eventCache) forget(req string) {
	c.mu.Lock()
	delete(c.m, req)
	c.mu.Unlock()
}

// stale marks a request's cached log as unchecked, so the next read looks for newer events.
func (c *eventCache) stale(req string) {
	c.mu.Lock()
	e := c.m[req]
	c.mu.Unlock()
	if e != nil {
		e.mu.Lock()
		e.checked = time.Time{}
		e.mu.Unlock()
	}
}

func (e *eventEntry) fresh(ttl time.Duration) bool {
	return !e.checked.IsZero() && time.Since(e.checked) < ttl
}

// extend appends the events in rows (only Seq and Line are set) that continue the held prefix. It reports false,
// changing nothing, when they do not: a log that was removed and made again, which the caller answers by starting over.
func (e *eventEntry) extend(req string, rows []db.EventRow) (bool, error) {
	if e.seeded {
		// The first row is the snapshot's last event: it must be there, at its seq, with the hash the snapshot names.
		if len(rows) == 0 || rows[0].Seq != int64(len(e.events)) {
			return false, nil
		}
		var last Event
		if err := json.Unmarshal(rows[0].Line, &last); err != nil || last.Hash != e.events[len(e.events)-1].Hash {
			return false, nil
		}
		rows = rows[1:]
		e.seeded = false
	}
	if len(rows) == 0 {
		return true, nil
	}
	prev := Genesis(req)
	if n := len(e.events); n > 0 {
		prev = e.events[n-1].Hash
	}
	next := len(e.events) + 1
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		var ev Event
		if err := json.Unmarshal(r.Line, &ev); err != nil {
			return false, fmt.Errorf("request %s event %d: %v", req, r.Seq, err)
		}
		if ev.Seq != next || ev.Prev != prev {
			return false, nil
		}
		events = append(events, ev)
		prev, next = ev.Hash, next+1
	}
	e.events = append(e.events, events...)
	return true, nil
}

// cachedEvents is the request's log as stored, read incrementally.
func (h Home) cachedEvents(req string) ([]Event, error) {
	e := h.eventCache().entry(req)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.fresh(h.eventTTL()) {
		h.seedOne(req, e)
		for restarted := false; ; restarted = true {
			after := int64(len(e.events))
			if e.seeded {
				after--
			}
			rows, err := h.DB.EventLines(h.ctx(), RequestStream(req), after, 0)
			if err != nil {
				return nil, err
			}
			ok, err := e.extend(req, rows)
			if err != nil {
				return nil, err
			}
			if ok {
				break
			}
			e.reset()
			if restarted {
				// The log does not chain from its genesis. Serve what is stored; Verify reports the break.
				events, _, err := h.uncachedEvents(req)
				return events, err
			}
		}
		e.checked = time.Now()
		h.persistSnapshot(req, e)
	}
	return slices.Clone(e.events), nil
}

// uncachedEvents reads the whole log, without keeping it.
func (h Home) uncachedEvents(req string) ([]Event, []db.EventRow, error) {
	rows, err := h.DB.ReadEvents(h.ctx(), RequestStream(req), 0, 0)
	if err != nil {
		return nil, nil, err
	}
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		var ev Event
		if err := json.Unmarshal(r.Line, &ev); err != nil {
			return nil, nil, fmt.Errorf("request %s event %d: %v", req, r.Seq, err)
		}
		events = append(events, ev)
	}
	return events, rows, nil
}

// PrimeEvents brings the cached logs of reqs up to date with one request to the database (a few for a very long
// backlog), so the reads that follow, which are many per conversation, are served from memory. atLeast, when given,
// says how many events a request is known to have (its conversations.last_seq): a cached log shorter than that is read
// again even if it was looked at a moment ago, so a result stamped with that count is never built from less.
func (h Home) PrimeEvents(reqs []string, atLeast map[string]int64) error {
	c := h.eventCache()
	type want struct {
		req string
		e   *eventEntry
	}
	var stale []want
	streams, afters := db.TextArray{}, db.TextArray{}
	index := map[string]want{}
	// Logs this process holds nothing of start from their stored snapshots, all asked for at once.
	var cold []string
	for _, req := range reqs {
		e := c.entry(req)
		e.mu.Lock()
		if len(e.events) == 0 && !e.snapTried {
			cold = append(cold, req)
		}
		e.mu.Unlock()
	}
	var snaps map[string]snapshotDoc
	if len(cold) > 0 {
		snaps = h.loadSnapshots(cold)
	}
	for _, req := range reqs {
		e := c.entry(req)
		e.mu.Lock()
		if len(e.events) == 0 && !e.snapTried {
			e.snapTried = true
			if d, ok := snaps[req]; ok {
				e.seed(req, d)
			}
		}
		if !e.fresh(h.eventTTL()) || int64(len(e.events)) < atLeast[req] {
			w := want{req, e}
			stale = append(stale, w)
			index[RequestStream(req)] = w
			streams = append(streams, RequestStream(req))
			after := len(e.events)
			if e.seeded {
				after--
			}
			afters = append(afters, strconv.Itoa(after))
		}
		e.mu.Unlock()
	}
	if len(stale) == 0 {
		return nil
	}
	got, err := h.readTails(streams, afters)
	if err != nil {
		return err
	}
	now := time.Now()
	for stream, w := range index {
		w.e.mu.Lock()
		rows := got[stream]
		// Only rows that start right after what the entry holds now can be applied; another reader may have moved it.
		for !w.e.seeded && len(rows) > 0 && rows[0].Seq <= int64(len(w.e.events)) {
			rows = rows[1:]
		}
		if w.e.seeded && (len(rows) == 0 || rows[0].Seq != int64(len(w.e.events))) {
			// Not the snapshot's last event: cachedEvents decides what is wrong when this log is read.
			w.e.mu.Unlock()
			continue
		}
		if ok, err := w.e.extend(w.req, rows); err == nil && ok {
			w.e.checked = now
			h.persistSnapshot(w.req, w.e)
		}
		w.e.mu.Unlock()
	}
	return nil
}

// readTails reads, for each stream, the events after the given seq (a decimal string), paging through a long backlog.
func (h Home) readTails(streams, afters db.TextArray) (map[string][]db.EventRow, error) {
	got := map[string][]db.EventRow{}
	for len(streams) > 0 {
		res, err := h.DB.Query(h.ctx(), `
SELECT e.stream, e.seq, convert_from(e.line, 'UTF8')
FROM events e JOIN unnest($1::text[], $2::text[]) AS t(stream, after) ON e.stream = t.stream AND e.seq > t.after::bigint
ORDER BY e.stream, e.seq LIMIT `+strconv.Itoa(primeRows), streams, afters)
		if err != nil {
			return nil, err
		}
		last := map[string]int64{}
		err = res.Each(func(r db.Row) error {
			var stream string
			var row db.EventRow
			if err := r.Scan(&stream, &row.Seq, &row.Line); err != nil {
				return err
			}
			got[stream] = append(got[stream], row)
			last[stream] = row.Seq
			return nil
		})
		if err != nil {
			return nil, err
		}
		if res.Len() < primeRows {
			break
		}
		for i, s := range streams {
			if seq, ok := last[s]; ok {
				afters[i] = strconv.FormatInt(seq, 10)
			}
		}
	}
	return got, nil
}

// ForgetEvents drops what the process cached of a request's log. Code that edits the stored log behind the home's back
// (a test that restamps or corrupts it) calls this; the home's own appends need nothing.
func (h Home) ForgetEvents(req string) { h.eventCache().forget(req) }
