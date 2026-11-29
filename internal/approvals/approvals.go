package approvals

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type Mode string

const (
	Review  Mode = project.AutonomyReview
	Default Mode = project.AutonomyDefault
	Auto    Mode = project.AutonomyAuto
	Turbo   Mode = project.AutonomyTurbo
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

// ModeKind is the documents kind that holds the approval mode (key "").
const ModeKind = "approval-mode"

// Dir is the spool the guard hook of a sandboxed session writes its asks to and reads decisions from. It is
// scratch on the host that runs the session: the hook cannot reach the database, so the session's bridge (see
// GuardFor) copies asks into the approvals table and decisions back.
func Dir(h record.Home) string { return filepath.Join(h.Dir, "approvals") }

func modeFile(h record.Home) string { return filepath.Join(Dir(h), "mode.json") }

func ReadMode(h record.Home) (ModeSetting, error) {
	doc, err := h.DB.GetDoc(context.Background(), ModeKind, "")
	if errors.Is(err, db.ErrNotFound) {
		return ModeSetting{Mode: Default}, nil
	}
	if err != nil {
		return ModeSetting{}, err
	}
	var s ModeSetting
	if err := doc.Decode(&s); err != nil {
		return ModeSetting{}, errors.New("the mode setting is unreadable; choose the mode again")
	}
	if _, ok := ParseMode(string(s.Mode)); !ok {
		return ModeSetting{}, errors.New("the mode setting names no mode; choose the mode again")
	}
	return s, nil
}

func WriteMode(h record.Home, mode Mode, by string) error {
	if _, ok := ParseMode(string(mode)); !ok {
		return fmt.Errorf("no mode %q", mode)
	}
	_, err := h.DB.PutDoc(context.Background(), ModeKind, "", ModeSetting{Mode: mode, By: by, At: now()}, db.Any)
	return err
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

func askedNanos(id string) int64 {
	prefix, _, _ := strings.Cut(id, "-")
	n, _ := strconv.ParseInt(prefix, 10, 64)
	return n
}

const cols = `id, doc, decision`

func ctx() context.Context { return context.Background() }

func decode(r db.Row) (Approval, error) {
	var id string
	var doc, dec json.RawMessage
	if err := r.Scan(&id, &doc, &dec); err != nil {
		return Approval{}, err
	}
	var a Approval
	if err := json.Unmarshal(doc, &a); err != nil {
		return Approval{}, fmt.Errorf("approval %s is unreadable: %w", id, err)
	}
	a.ID, a.Decision = id, nil
	if len(dec) > 0 && string(dec) != "null" {
		var d Decision
		if err := json.Unmarshal(dec, &d); err != nil {
			return Approval{}, fmt.Errorf("the decision on approval %s is unreadable: %w", id, err)
		}
		a.Decision = &d
	}
	return a, nil
}

func insertAsk(a Approval) db.Stmt {
	doc, _ := json.Marshal(a)
	asked, err := time.Parse(time.RFC3339, a.AskedAt)
	if err != nil {
		asked = time.Now()
	}
	return db.Idem(`
INSERT INTO approvals (id, request_id, lane, role, doc, asked_at) VALUES ($1, $2, $3, $4, $5::jsonb, $6)
ON CONFLICT (id) DO NOTHING`, a.ID, a.Request, a.Lane, a.Role, json.RawMessage(doc), asked.UTC())
}

// Ask records a command that waits for a person and returns its id. (A sandboxed guard hook asks through the
// spool and its session's bridge records it; Ask is for the process that is not sandboxed.)
func Ask(h record.Home, a Approval) (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	a.ID = fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(suffix))
	a.AskedAt = cmp.Or(a.AskedAt, now())
	a.Decision = nil
	if _, err := h.DB.Do(ctx(), insertAsk(a)); err != nil {
		return "", err
	}
	noteAsked(a)
	return a.ID, nil
}

func Get(h record.Home, id string) (Approval, error) {
	if !validID(id) {
		return Approval{}, ErrUnknown
	}
	row, err := h.DB.QueryRow(ctx(), `SELECT `+cols+` FROM approvals WHERE id = $1`, id)
	if errors.Is(err, db.ErrNotFound) {
		return Approval{}, ErrUnknown
	}
	if err != nil {
		return Approval{}, err
	}
	return decode(row)
}

const order = ` ORDER BY asked_at, length(id), id`

// Pending are the asks nobody decided yet whose session is still within its wait.
func Pending(h record.Home) ([]Approval, error) {
	at := time.Now()
	if err := pruneIfDue(h, at); err != nil {
		return nil, err
	}
	res, err := h.DB.Query(ctx(), `SELECT `+cols+` FROM approvals WHERE decided_at IS NULL AND asked_at >= $1`+order, at.Add(-WaitTimeout).UTC())
	if err != nil {
		return nil, err
	}
	all, err := db.Collect(res, decode)
	if err != nil {
		return nil, err
	}
	var pending []Approval
	for _, a := range all {
		if !a.ended(at) {
			pending = append(pending, a)
		}
	}
	return pending, nil
}

// RecentScan is how many of the newest decided asks Recent looks at.
const RecentScan = 500

func Recent(h record.Home, n int, keep func(Approval) (bool, error)) ([]Approval, error) {
	if err := pruneIfDue(h, time.Now()); err != nil {
		return nil, err
	}
	res, err := h.DB.Query(ctx(), `SELECT `+cols+` FROM approvals WHERE decided_at IS NOT NULL ORDER BY asked_at DESC, length(id) DESC, id DESC LIMIT $1`, RecentScan)
	if err != nil {
		return nil, err
	}
	all, err := db.Collect(res, decode)
	if err != nil {
		return nil, err
	}
	recent := []Approval{}
	for _, a := range all {
		if len(recent) >= n {
			break
		}
		if keep != nil {
			ok, err := keep(a)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		recent = append(recent, a)
	}
	slices.SortFunc(recent, func(a, b Approval) int {
		return cmp.Or(strings.Compare(b.Decision.At, a.Decision.At), compareIDs(b.ID, a.ID))
	})
	return recent, nil
}

func Decide(h record.Home, id string, d Decision) error {
	if _, ok := verdictPast[d.Decision]; !ok {
		return fmt.Errorf("decide allow or deny, not %q", d.Decision)
	}
	a, err := Get(h, id)
	if err != nil {
		return err
	}
	if a.Decision == nil && a.ended(time.Now()) {
		return ErrEnded
	}
	return decideRow(h, id, d)
}

const (
	EvAsked   = "approval-asked"
	EvDecided = "approval-decided"
)

// decideRow writes the decision once: the first decision stays, a later one gets ErrDecided.
func decideRow(h record.Home, id string, d Decision) error {
	d.At = cmp.Or(d.At, now())
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	res, err := h.DB.Do(ctx(), db.Idem(`
UPDATE approvals SET state = $2, decision = $3::jsonb, decided_at = now()
WHERE id = $1 AND decided_at IS NULL RETURNING id`, id, string(d.Decision), json.RawMessage(data)))
	if err != nil {
		return err
	}
	if res.Len() == 0 {
		prior, err := Get(h, id)
		if err != nil || prior.Decision == nil {
			return cmp.Or(err, ErrDecided)
		}
		return fmt.Errorf("%w: %s by %s", ErrDecided, verdictPast[prior.Decision.Decision], cmp.Or(prior.Decision.By, "the factory"))
	}
	noteDecided(h, id, d)
	return nil
}

const pollEvery = 500 * time.Millisecond

// Wait blocks until the ask is decided or the timeout passes.
func Wait(h record.Home, id string, timeout time.Duration) (Decision, error) {
	deadline := time.Now().Add(timeout)
	for {
		a, err := Get(h, id)
		if err != nil {
			return Decision{}, err
		}
		if a.Decision != nil {
			return *a.Decision, nil
		}
		if !time.Now().Before(deadline) {
			return Decision{}, ErrTimeout
		}
		time.Sleep(min(pollEvery, time.Until(deadline)))
	}
}

var pruned = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func pruneDue(key string, at time.Time) bool {
	pruned.Lock()
	defer pruned.Unlock()
	if at.Sub(pruned.at[key]) < pruneEvery {
		return false
	}
	pruned.at[key] = at
	return true
}

// pruneIfDue deletes asks older than the retention, at most once an hour per process and schema.
func pruneIfDue(h record.Home, at time.Time) error {
	if !pruneDue(h.DB.Schema(), at) {
		return nil
	}
	_, err := h.DB.ExecIdem(ctx(), `DELETE FROM approvals WHERE asked_at < $1`, at.Add(-Retention).UTC())
	return err
}

func compareIDs(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }
