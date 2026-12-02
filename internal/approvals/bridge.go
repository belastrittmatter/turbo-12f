package approvals

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	spoolEvery = 200 * time.Millisecond
	dbEvery    = 500 * time.Millisecond
	modeEvery  = 2 * time.Second
)

var bridges sync.Map

type spooled struct {
	dir     string
	decided bool
}

type bridge struct {
	h       record.Home
	g       Guard
	stop    chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	known   map[string]*spooled
	foreign map[string]bool
	lastDB  time.Time
	lastMd  time.Time
	mode    []byte
	err     error
}

func GuardFor(h record.Home, request, lane, role string, ends time.Time) (Guard, error) {
	if h.DB == nil {
		return Guard{}, errors.New("approvals: the state home has no database")
	}
	g := Guard{Dir: Dir(h), ModeFile: modeFile(h), Request: request, Lane: lane, Role: role, Session: rand.Text(),
		TimeoutS: max(1, int(min(WaitTimeout, time.Until(ends))/time.Second)), ExpiresAt: ends.UTC().Format(time.RFC3339),
		started: time.Now()}
	if err := os.MkdirAll(g.Dir, 0o700); err != nil {
		return Guard{}, err
	}
	pruneSpool(g.Dir, g.started.Add(-Retention))
	b := &bridge{h: h, g: g, stop: make(chan struct{}), done: make(chan struct{}), known: map[string]*spooled{}, foreign: map[string]bool{}}
	if err := b.mirrorMode(true); err != nil {
		return Guard{}, err
	}
	bridges.Store(g.Session, b)
	go b.run()
	return g, nil
}

func pruneSpool(dir string, cutoff time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if hour, err := time.Parse(hourLayout, e.Name()); err == nil && hour.Add(time.Hour).Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

func (b *bridge) run() {
	defer close(b.done)
	tick := time.NewTicker(spoolEvery)
	defer tick.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-tick.C:
			b.mu.Lock()
			b.err = b.sync(false)
			b.mu.Unlock()
		}
	}
}

func (b *bridge) mirrorMode(force bool) error {
	if !force && time.Since(b.lastMd) < modeEvery {
		return nil
	}
	m, err := ReadMode(b.h)
	var body []byte
	if err != nil {
		body = []byte(`{"mode":"unreadable"}`)
	} else if body, err = json.Marshal(m); err != nil {
		return err
	}
	b.lastMd = time.Now()
	if slices.Equal(body, b.mode) {
		return nil
	}
	if err := store.AtomicWrite(b.g.ModeFile, body, 0o600); err != nil {
		return err
	}
	b.mode = body
	return nil
}

func (b *bridge) sync(final bool) error {
	if err := b.mirrorMode(false); err != nil {
		return err
	}
	if err := b.collectAsks(); err != nil {
		return err
	}
	var open []string
	for id, k := range b.known {
		if k.decided {
			continue
		}
		if d, ok := readSpoolDecision(k.dir, id); ok {
			if err := decideRow(b.h, id, d); err != nil && !errors.Is(err, ErrDecided) {
				return err
			}
			k.decided = true
			continue
		}
		open = append(open, id)
	}
	if len(open) == 0 || (!final && time.Since(b.lastDB) < dbEvery) {
		return nil
	}
	b.lastDB = time.Now()
	res, err := b.h.DB.Query(ctx(), `SELECT id, decision FROM approvals WHERE id = ANY($1::text[]) AND decided_at IS NOT NULL`, db.TextArray(open))
	if err != nil {
		return err
	}
	return res.Each(func(r db.Row) error {
		var id string
		var raw json.RawMessage
		if err := r.Scan(&id, &raw); err != nil {
			return err
		}
		var d Decision
		if err := json.Unmarshal(raw, &d); err != nil {
			return fmt.Errorf("the decision on approval %s is unreadable: %w", id, err)
		}
		k := b.known[id]
		if err := writeSpoolDecision(k.dir, id, d); err != nil {
			return err
		}
		k.decided = true
		return nil
	})
}

func (b *bridge) collectAsks() error {
	hours, err := os.ReadDir(b.g.Dir)
	if err != nil {
		return err
	}
	from := b.g.started.UTC().Format(hourLayout)
	for _, hour := range hours {
		if !hour.IsDir() || hour.Name() < from {
			continue
		}
		if _, err := time.Parse(hourLayout, hour.Name()); err != nil {
			continue
		}
		dir := filepath.Join(b.g.Dir, hour.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || strings.HasSuffix(f.Name(), decisionSuffix) || !validID(id) || b.known[id] != nil || b.foreign[id] {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				return err
			}
			var a Approval
			if err := json.Unmarshal(data, &a); err != nil || a.Session != b.g.Session {
				b.foreign[id] = true
				continue
			}
			a.ID, a.Decision = id, nil
			if _, err := b.h.DB.Do(ctx(), insertAsk(a)); err != nil {
				return err
			}
			noteAsked(a)
			b.known[id] = &spooled{dir: dir}
		}
	}
	return nil
}

func readSpoolDecision(dir, id string) (Decision, bool) {
	data, err := os.ReadFile(filepath.Join(dir, id+decisionSuffix))
	if err != nil {
		return Decision{}, false
	}
	var d Decision
	if json.Unmarshal(data, &d) != nil {
		return Decision{}, false
	}
	if _, ok := verdictPast[d.Decision]; !ok {
		return Decision{}, false
	}
	return d, true
}

func writeSpoolDecision(dir, id string, d Decision) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".decide-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), filepath.Join(dir, id+decisionSuffix)); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

func EndSession(h record.Home, g Guard) error {
	var finish error
	if v, ok := bridges.LoadAndDelete(g.Session); ok {
		b := v.(*bridge)
		close(b.stop)
		<-b.done
		b.mu.Lock()
		finish = b.sync(true)
		b.mu.Unlock()
		defer b.cleanSpool()
	}
	if g.Session == "" {
		return finish
	}
	res, err := h.DB.Query(ctx(), `SELECT `+cols+` FROM approvals WHERE doc->>'session' = $1 AND decided_at IS NULL`, g.Session)
	if err != nil {
		return cmp.Or(err, finish)
	}
	open, err := db.Collect(res, decode)
	if err != nil {
		return err
	}
	for _, a := range open {
		if err := decideRow(h, a.ID, Decision{Decision: Deny, Reason: SessionEnded}); err != nil && !errors.Is(err, ErrDecided) {
			return err
		}
	}
	if err := logSession(h, g); err != nil {
		return err
	}
	return finish
}

func (b *bridge) cleanSpool() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, k := range b.known {
		_ = os.Remove(filepath.Join(k.dir, id+".json"))
		_ = os.Remove(filepath.Join(k.dir, id+decisionSuffix))
	}
}

func logSession(h record.Home, g Guard) error {
	if g.Request == "" || g.Session == "" {
		return nil
	}
	res, err := h.DB.Query(ctx(), `SELECT `+cols+` FROM approvals WHERE doc->>'session' = $1 AND decided_at IS NOT NULL`+order, g.Session)
	if err != nil {
		return err
	}
	asks, err := db.Collect(res, decode)
	if err != nil {
		return err
	}
	for _, a := range asks {
		command, _, _ := strings.Cut(strings.TrimSpace(a.Command), "\n")
		if r := []rune(command); len(r) > 120 {
			command = string(r[:120])
		}
		d := a.Decision
		outcome := map[string]string{SessionEnded: "session-ended", TimedOut: "timed-out"}[d.Reason]
		decided := map[string]any{"ask": a.ID, "outcome": cmp.Or(outcome, verdictPast[d.Decision]), "at": d.At, "observer": d.Observer}
		if d.By != "" {
			decided["by"] = d.By
		}
		for _, e := range []record.Event{
			{Lane: a.Lane, Role: a.Role, Type: EvAsked, Detail: map[string]any{"ask": a.ID, "command": command, "at": a.AskedAt}},
			{Lane: a.Lane, Role: a.Role, Type: EvDecided, Detail: decided},
		} {
			if _, err := h.Append(a.Request, e); err != nil {
				return err
			}
		}
	}
	return nil
}
