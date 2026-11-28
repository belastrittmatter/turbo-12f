package approvals

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/product"
	eventlog "github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Mode string

const (
	Review  Mode = product.AutonomyReview
	Default Mode = product.AutonomyDefault
	Auto    Mode = product.AutonomyAuto
	Turbo   Mode = product.AutonomyTurbo
)

type ModeInfo struct {
	ID          Mode   `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

var Modes = []ModeInfo{
	{Review, "Request Review", "Every command requires approval"},
	{Default, "Default", "Ask before sensitive operations"},
	{Auto, "Auto", "Automatically decide if commands run"},
	{Turbo, "Turbo", "Run all commands without restrictions (the data-loss stop stays)"},
}

func ParseMode(s string) (Mode, bool) {
	i := slices.IndexFunc(Modes, func(m ModeInfo) bool { return string(m.ID) == s })
	if i < 0 {
		return "", false
	}
	return Modes[i].ID, true
}

type ModeSetting struct {
	Mode Mode   `json:"mode"`
	By   string `json:"by"`
	At   string `json:"at"`
}

func (s ModeSetting) Chosen() bool { return s.At != "" }

func ModePath(home string) string { return filepath.Join(home, "access", "mode.json") }

func Dir(home string) string { return filepath.Join(home, "approvals") }

func ReadMode(home string) (ModeSetting, error) {
	path := ModePath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ModeSetting{Mode: Default}, nil
	}
	if err != nil {
		return ModeSetting{}, err
	}
	var s ModeSetting
	if err := json.Unmarshal(data, &s); err != nil {
		return ModeSetting{}, fmt.Errorf("the mode setting %s is unreadable; choose the mode again", path)
	}
	if _, ok := ParseMode(string(s.Mode)); !ok {
		return ModeSetting{}, fmt.Errorf("the mode setting %s names no mode; choose the mode again", path)
	}
	return s, nil
}

func WriteMode(home string, mode Mode, by string) error {
	if _, ok := ParseMode(string(mode)); !ok {
		return fmt.Errorf("no mode %q", mode)
	}
	return writeJSON(ModePath(home), ModeSetting{Mode: mode, By: by, At: now()})
}

type Verdict string

const (
	Allow Verdict = "allow"
	Deny  Verdict = "deny"
)

var verdictPast = map[Verdict]string{Allow: "allowed", Deny: "denied"}

func ParseVerdict(s string) (Verdict, bool) {
	_, ok := verdictPast[Verdict(s)]
	return Verdict(s), ok
}

const (
	TimedOut     = "no one approved the command in time"
	SessionEnded = "the session ended"
)

type Approval struct {
	ID        string    `json:"id"`
	Request   string    `json:"request"`
	Lane      string    `json:"lane"`
	Role      string    `json:"role"`
	Session   string    `json:"session,omitempty"`
	Harness   string    `json:"harness"`
	Command   string    `json:"command"`
	Cwd       string    `json:"cwd"`
	AskedAt   string    `json:"asked_at"`
	ExpiresAt string    `json:"expires_at,omitempty"`
	Decision  *Decision `json:"decision,omitempty"`
}

func (a Approval) ended(at time.Time) bool {
	if a.ExpiresAt == "" {
		return false
	}
	expires, err := time.Parse(time.RFC3339, a.ExpiresAt)
	return err != nil || !at.Before(expires)
}

type Decision struct {
	Decision Verdict `json:"decision"`
	By       string  `json:"by"`
	Reason   string  `json:"reason"`
	At       string  `json:"at"`
	Observer bool    `json:"observer"`
}

const (
	WaitTimeout = 30 * time.Minute
	HookTimeout = WaitTimeout + time.Minute
	Retention   = 7 * 24 * time.Hour
	pruneEvery  = time.Hour
)

type Guard struct {
	Dir       string `json:"dir"`
	ExpiresAt string `json:"expires_at"`
	Lane      string `json:"lane"`
	ModeFile  string `json:"mode_file"`
	Request   string `json:"request"`
	Role      string `json:"role"`
	Session   string `json:"session"`
	TimeoutS  int    `json:"timeout_s"`
	started   time.Time
}

func GuardFor(home, request, lane, role string, ends time.Time) Guard {
	return Guard{Dir: Dir(home), ModeFile: ModePath(home), Request: request, Lane: lane, Role: role, Session: rand.Text(),
		TimeoutS: max(1, int(min(WaitTimeout, time.Until(ends))/time.Second)), ExpiresAt: ends.UTC().Format(time.RFC3339),
		started: time.Now()}
}

var (
	ErrUnknown = errors.New("no command waits for approval under that id")
	ErrDecided = errors.New("this command was already decided")
	ErrEnded   = errors.New("the session that asked has ended")
	ErrTimeout = errors.New(TimedOut)
)

func validID(id string) bool {
	nanos, suffix, ok := strings.Cut(id, "-")
	return ok && nanos != "" && len(suffix) == 6 && strings.Trim(nanos, "0123456789") == "" && strings.Trim(suffix, "0123456789abcdef") == ""
}

const (
	decisionSuffix = ".decision.json"
	hourLayout     = "2006-01-02T15"
)

func hourOf(id string) string { return time.Unix(0, askedNanos(id)).UTC().Format(hourLayout) }

func askPath(home, id string) string { return filepath.Join(Dir(home), hourOf(id), id+".json") }

func decisionPath(home, id string) string {
	return filepath.Join(Dir(home), hourOf(id), id+decisionSuffix)
}

func Ask(home string, a Approval) (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	a.ID = fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(suffix))
	a.AskedAt = cmp.Or(a.AskedAt, now())
	a.Decision = nil
	if err := writeJSON(askPath(home, a.ID), a); err != nil {
		return "", err
	}
	return a.ID, nil
}

func Get(home, id string) (Approval, error) {
	if !validID(id) {
		return Approval{}, ErrUnknown
	}
	d, err := decisionOf(home, id)
	if err != nil {
		return Approval{}, err
	}
	return readAsk(home, id, d)
}

func readAsk(home, id string, d *Decision) (Approval, error) {
	var a Approval
	if err := readJSON(askPath(home, id), &a); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Approval{}, ErrUnknown
		}
		return Approval{}, err
	}
	a.ID, a.Decision = id, d
	return a, nil
}

func Pending(home string) ([]Approval, error) {
	at := time.Now()
	var pending []Approval
	err := undecided(home, at, func(a Approval) error {
		if !a.ended(at) {
			pending = append(pending, a)
		}
		return nil
	})
	return pending, err
}

func undecided(home string, at time.Time, each func(Approval) error) error {
	since := at.Add(-WaitTimeout)
	hours, err := hoursFrom(home, since.UTC().Format(hourLayout))
	if err != nil {
		return err
	}
	for _, hour := range hours {
		ids, err := idsIn(home, hour)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if askedNanos(id) < since.UnixNano() {
				continue
			}
			d, err := decisionOf(home, id)
			if err != nil {
				return err
			}
			if d != nil {
				continue
			}
			a, err := readAsk(home, id, nil)
			if err != nil {
				return err
			}
			if err := each(a); err != nil {
				return err
			}
		}
	}
	return nil
}

func askedNanos(id string) int64 {
	prefix, _, _ := strings.Cut(id, "-")
	n, _ := strconv.ParseInt(prefix, 10, 64)
	return n
}

const RecentScan = 500

func Recent(home string, n int, keep func(Approval) (bool, error)) ([]Approval, error) {
	hours, err := hoursFrom(home, "")
	if err != nil {
		return nil, err
	}
	recent := []Approval{}
	scanned := 0
	for _, hour := range slices.Backward(hours) {
		if len(recent) >= n || scanned >= RecentScan {
			break
		}
		ids, err := idsIn(home, hour)
		if err != nil {
			return nil, err
		}
		for _, id := range slices.Backward(ids) {
			if len(recent) >= n || scanned >= RecentScan {
				break
			}
			scanned++
			a, ok, err := decidedAsk(home, id, keep)
			if err != nil {
				return nil, err
			}
			if ok {
				recent = append(recent, a)
			}
		}
	}
	slices.SortFunc(recent, func(a, b Approval) int {
		return cmp.Or(strings.Compare(b.Decision.At, a.Decision.At), compareIDs(b.ID, a.ID))
	})
	return recent, nil
}

func decidedAsk(home, id string, keep func(Approval) (bool, error)) (Approval, bool, error) {
	d, err := decisionOf(home, id)
	if err != nil || d == nil {
		return Approval{}, false, err
	}
	a, err := readAsk(home, id, d)
	if err != nil {
		return Approval{}, false, err
	}
	if keep == nil {
		return a, true, nil
	}
	ok, err := keep(a)
	return a, ok, err
}

func Decide(home, id string, d Decision) error {
	if _, ok := verdictPast[d.Decision]; !ok {
		return fmt.Errorf("decide allow or deny, not %q", d.Decision)
	}
	a, err := Get(home, id)
	if err != nil {
		return err
	}
	if a.Decision == nil && a.ended(time.Now()) {
		return ErrEnded
	}
	return record(home, id, d)
}

func EndSession(home string, g Guard) error {
	err := undecided(home, time.Now(), func(a Approval) error {
		if a.Session == "" || a.Session != g.Session {
			return nil
		}
		if err := record(home, a.ID, Decision{Decision: Deny, Reason: SessionEnded}); err != nil && !errors.Is(err, ErrDecided) {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	return logSession(home, g)
}

const (
	EvAsked   = "approval-asked"
	EvDecided = "approval-decided"
)

// logSession appends the session's decided asks to the request's log: the guard that writes them runs in the
// sandbox, which cannot append, so they reach the log when the session ends.
func logSession(home string, g Guard) error {
	if g.Request == "" || g.Session == "" {
		return nil
	}
	hours, err := hoursFrom(home, g.started.UTC().Format(hourLayout))
	if err != nil {
		return err
	}
	h := eventlog.Home{Dir: home}
	for _, hour := range hours {
		ids, err := idsIn(home, hour)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if askedNanos(id) < g.started.UnixNano() {
				continue
			}
			a, err := Get(home, id)
			if err != nil {
				return err
			}
			if a.Session != g.Session || a.Decision == nil {
				continue
			}
			command, _, _ := strings.Cut(strings.TrimSpace(a.Command), "\n")
			if r := []rune(command); len(r) > 120 {
				command = string(r[:120])
			}
			d := a.Decision
			outcome := map[string]string{SessionEnded: "session-ended", TimedOut: "timed-out"}[d.Reason]
			decided := map[string]any{"ask": id, "outcome": cmp.Or(outcome, verdictPast[d.Decision]), "at": d.At, "observer": d.Observer}
			if d.By != "" {
				decided["by"] = d.By
			}
			for _, e := range []eventlog.Event{
				{Lane: a.Lane, Role: a.Role, Type: EvAsked, Detail: map[string]any{"ask": id, "command": command, "at": a.AskedAt}},
				{Lane: a.Lane, Role: a.Role, Type: EvDecided, Detail: decided},
			} {
				if _, err := h.Append(a.Request, e); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func record(home, id string, d Decision) error {
	d.At = cmp.Or(d.At, now())
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(decisionPath(home, id)), ".decide-")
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
	if err := os.Link(tmp.Name(), decisionPath(home, id)); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		prior, readErr := decisionOf(home, id)
		if readErr != nil || prior == nil {
			return ErrDecided
		}
		return fmt.Errorf("%w: %s by %s", ErrDecided, verdictPast[prior.Decision], cmp.Or(prior.By, "the factory"))
	}
	return nil
}

const pollEvery = 500 * time.Millisecond

func Wait(home, id string, timeout time.Duration) (Decision, error) {
	deadline := time.Now().Add(timeout)
	for {
		d, err := decisionOf(home, id)
		if err != nil {
			return Decision{}, err
		}
		if d != nil {
			return *d, nil
		}
		if !time.Now().Before(deadline) {
			return Decision{}, ErrTimeout
		}
		time.Sleep(min(pollEvery, time.Until(deadline)))
	}
}

func decisionOf(home, id string) (*Decision, error) {
	var d Decision
	err := readJSON(decisionPath(home, id), &d)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

var pruned = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func pruneDue(home string, at time.Time) bool {
	pruned.Lock()
	defer pruned.Unlock()
	if at.Sub(pruned.at[home]) < pruneEvery {
		return false
	}
	pruned.at[home] = at
	return true
}

func hoursFrom(home, from string) ([]string, error) {
	entries, err := names(Dir(home))
	if err != nil {
		return nil, err
	}
	at := time.Now()
	if pruneDue(home, at) {
		if entries, err = prune(Dir(home), entries, at.Add(-Retention)); err != nil {
			return nil, err
		}
	}
	hours := slices.DeleteFunc(entries, func(name string) bool {
		_, err := time.Parse(hourLayout, name)
		return err != nil || name < from
	})
	slices.Sort(hours)
	return hours, nil
}

func prune(dir string, entries []string, cutoff time.Time) ([]string, error) {
	kept := entries[:0]
	for _, name := range entries {
		if ends, ok := entryEnds(name); ok && ends.Before(cutoff) {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				return nil, err
			}
			continue
		}
		kept = append(kept, name)
	}
	return kept, nil
}

func entryEnds(name string) (time.Time, bool) {
	if hour, err := time.Parse(hourLayout, name); err == nil {
		return hour.Add(time.Hour), true
	}
	id, ok := strings.CutSuffix(name, decisionSuffix)
	if !ok {
		id, ok = strings.CutSuffix(name, ".json")
	}
	if !ok || !validID(id) {
		return time.Time{}, false
	}
	return time.Unix(0, askedNanos(id)), true
}

func idsIn(home, hour string) ([]string, error) {
	entries, err := names(filepath.Join(Dir(home), hour))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, name := range entries {
		if id, ok := strings.CutSuffix(name, ".json"); ok && validID(id) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, compareIDs)
	return ids, nil
}

func names(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := f.Readdirnames(-1)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return entries, err
}

func compareIDs(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.AtomicWrite(path, data, 0o600)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s is unreadable: %w", path, err)
	}
	return nil
}
