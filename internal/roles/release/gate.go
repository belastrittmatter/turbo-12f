package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Check struct {
	Name     string               `json:"name"`
	Verdict  string               `json:"verdict"`
	Findings int                  `json:"findings"`
	Report   string               `json:"report,omitempty"`
	Failed   []string             `json:"failed,omitempty"`
	Checks   []record.CheckResult `json:"checks,omitempty"`
}

type Checks struct {
	Tree   string  `json:"tree"`
	Commit string  `json:"commit"`
	At     float64 `json:"at"`
	Checks []Check `json:"checks"`
	// Factory is the factory build (its VCS revision) that ran the checks. A failure is only trusted from the same
	// build: a newer factory may judge the same tree differently (a fixed false positive), so it checks again.
	Factory string `json:"factory,omitempty"`
}

func (c Checks) Pass() bool {
	return len(c.Checks) > 0 && !slices.ContainsFunc(c.Checks, func(k Check) bool { return k.Verdict != string(record.Pass) })
}

type SignOff struct {
	Request string  `json:"request"`
	Tree    string  `json:"tree"`
	By      string  `json:"by"`
	At      float64 `json:"at"`
}

type Hold struct {
	Request string  `json:"request"`
	By      string  `json:"by"`
	Why     string  `json:"why"`
	At      float64 `json:"at"`
}

// Ledger is a project's release ledger: sign-offs and holds are append-only log streams, the checks of each tree
// are documents (kind ChecksKind, key "<project>/<tree>").
type Ledger struct {
	h       record.Home
	project string
}

// ChecksKind is the documents kind of a tree's release checks.
const ChecksKind = "release-checks"

func LedgerOf(h record.Home, project string) Ledger { return Ledger{h: h, project: project} }

func (l Ledger) stream(name string) string { return "release:" + l.project + ":" + name }

func (l Ledger) checksKey(tree string) string { return l.project + "/" + tree }

func (l Ledger) LoadChecks(tree string) (Checks, bool, error) {
	var c Checks
	doc, err := l.h.DB.GetDoc(context.Background(), ChecksKind, l.checksKey(tree))
	if errors.Is(err, db.ErrNotFound) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := store.Decode(doc.Data, &c); err != nil {
		return c, false, fmt.Errorf("the release checks of %s are unreadable: %w", l.checksKey(tree), err)
	}
	return c, true, nil
}

// Trees lists the trees whose checks the ledger holds.
func (l Ledger) Trees() ([]string, error) {
	docs, err := l.h.DB.ListDocs(context.Background(), ChecksKind, l.project+"/")
	if err != nil {
		return nil, err
	}
	trees := make([]string, len(docs))
	for i, d := range docs {
		trees[i] = strings.TrimPrefix(d.Key, l.project+"/")
	}
	return trees, nil
}

func (l Ledger) SaveChecks(c Checks) error {
	_, err := l.h.DB.PutDoc(context.Background(), ChecksKind, l.checksKey(c.Tree), c, db.Any)
	return err
}

func (l Ledger) SignOff(s SignOff) error {
	_, err := l.h.DB.AppendLog(context.Background(), l.stream("signoffs"), s)
	return err
}

func (l Ledger) Hold(h Hold) error {
	_, err := l.h.DB.AppendLog(context.Background(), l.stream("holds"), h)
	return err
}

func readLog[T any](l Ledger, name string) ([]T, error) {
	entries, err := l.h.DB.ReadLog(context.Background(), l.stream(name), 0, 0)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, e := range entries {
		var v T
		if err := store.Decode(e.Line, &v); err != nil {
			return nil, fmt.Errorf("%s line %d is unreadable: %w", l.stream(name), e.ID, err)
		}
		out = append(out, v)
	}
	return out, nil
}

func (l Ledger) SignOffs() ([]SignOff, error) { return readLog[SignOff](l, "signoffs") }

func (l Ledger) Holds() ([]Hold, error) { return readLog[Hold](l, "holds") }

type Carried struct {
	Request   string
	Scenarios []string
	Screens   []string
}

type ScreenChange struct {
	Screen string
	At     time.Time
}

func (c Carried) lapsedBy(changes []ScreenChange, signedOff time.Time) bool {
	return slices.ContainsFunc(changes, func(ch ScreenChange) bool {
		return ch.At.After(signedOff) && (ch.Screen == "" || slices.Contains(c.Screens, ch.Screen))
	})
}

type GateResult struct {
	Green   bool
	Tree    string
	Reasons []string
	States  map[string]string
}

type GateInput struct {
	Ledger        Ledger
	Tree          string
	Carried       []Carried
	ScreenChanges []ScreenChange
	OpenSevere    []string
}

func Gate(in GateInput) (GateResult, error) {
	g := GateResult{Tree: in.Tree, States: map[string]string{}}
	checks, ok, err := in.Ledger.LoadChecks(in.Tree)
	if err != nil {
		return g, err
	}
	failed := map[string]bool{}
	switch {
	case !ok:
		g.Reasons = append(g.Reasons, fmt.Sprintf("the release checks have not run on staging tree %.12s", in.Tree))
	case !checks.Pass():
		var names []string
		for _, c := range checks.Checks {
			if c.Verdict != string(record.Pass) {
				names = append(names, fmt.Sprintf("%s (%d finding(s))", c.Name, c.Findings))
			}
			for _, id := range c.Failed {
				failed[id] = true
			}
		}
		g.Reasons = append(g.Reasons, "release checks failed on tree "+in.Tree[:min(12, len(in.Tree))]+": "+strings.Join(names, ", "))
	}
	signoffs, err := in.Ledger.SignOffs()
	if err != nil {
		return g, err
	}
	holds, err := in.Ledger.Holds()
	if err != nil {
		return g, err
	}
	for _, c := range in.Carried {
		var last *SignOff
		for i := range signoffs {
			if signoffs[i].Request == c.Request {
				last = &signoffs[i]
			}
		}
		var held *Hold
		for i := range holds {
			if holds[i].Request == c.Request {
				held = &holds[i]
			}
		}
		if held != nil && (last == nil || last.At <= held.At) {
			g.States[c.Request] = "held back"
			g.Reasons = append(g.Reasons, c.Request+" is held back: only a later sign-off clears it")
			continue
		}
		switch {
		case last == nil:
			g.States[c.Request] = "waiting for sign-off"
			g.Reasons = append(g.Reasons, c.Request+" is not signed off")
		case slices.ContainsFunc(c.Scenarios, func(id string) bool { return failed[id] }):
			g.States[c.Request] = "sign-off lapsed: a scenario fails"
			g.Reasons = append(g.Reasons, c.Request+"'s sign-off lapsed: one of its scenarios fails now")
		case c.lapsedBy(in.ScreenChanges, time.UnixMilli(int64(last.At*1000))):
			g.States[c.Request] = "sign-off lapsed: a screen changed"
			g.Reasons = append(g.Reasons, c.Request+"'s sign-off lapsed: a later merge changed one of its screens unpredicted")
		default:
			g.States[c.Request] = "signed off by " + last.By
		}
	}
	for _, b := range in.OpenSevere {
		g.Reasons = append(g.Reasons, "open bug: "+b)
	}
	g.Green = len(g.Reasons) == 0
	return g, nil
}

func GateText(g GateResult, checks *Checks) string {
	var b strings.Builder
	state := "red"
	if g.Green {
		state = "green"
	}
	fmt.Fprintf(&b, "## Release gate: %s\n\nStaging tree `%.12s`.\n\n", state, g.Tree)
	if len(g.States) > 0 {
		b.WriteString("| Request | Standing |\n|---|---|\n")
		ids := make([]string, 0, len(g.States))
		for id := range g.States {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			fmt.Fprintf(&b, "| %s | %s |\n", id, g.States[id])
		}
		b.WriteString("\n")
	}
	if checks != nil {
		b.WriteString("Release checks on this tree:\n\n")
		for _, c := range checks.Checks {
			line := fmt.Sprintf("- %s: %s (%d blocking finding(s))", c.Name, c.Verdict, c.Findings)
			sum := record.SummarizeCheckCoverage(c.Checks)
			if sum.NoopTrue > 0 || sum.Skipped > 0 {
				line += "; check coverage: " + sum.Format()
			}
			b.WriteString(line + "\n")
			if sum.UnitNoop {
				b.WriteString("  - Warning: unit check is a no-op, so unit tests did not verify behavior.\n")
			}
		}
		b.WriteString("\n")
	}
	for _, r := range g.Reasons {
		b.WriteString("- Not yet: " + r + "\n")
	}
	b.WriteString("\nProduction: " + devops.ProductionLine(devops.AccountFromEnv(os.Getenv)) + ".\n")
	return b.String()
}
