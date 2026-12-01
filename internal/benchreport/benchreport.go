// Package benchreport reports a request of the new core to FactoryBench: one attempt per request with a source
// issue, read from the request's hash-chained event log and sent through the fbreport Sender. Every harness is
// reported the same way, from the session events, so the numbers compare. Each FactoryBench event's key comes
// from the seq of the factory event it maps, so a resend is a duplicate, never a double count.
package benchreport

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/sre"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

// Event is one FactoryBench event: its type, key within the attempt, payload and time.
type Event struct {
	Seq     int // the factory event it maps
	Type    string
	Key     string
	Payload map[string]any
	At      time.Time
}

// phases is the FactoryBench phase of each role name a session event carries; a role not listed (devops, release,
// observer, ...) has none.
var phases = map[string]string{
	rolecontext.Role: "plan", strategist.Role: "plan",
	analyzer.Role: "implement", engineer.Role: "implement",
	orchestrator.QC: "verify", "qc-explorer": "verify", orchestrator.UICheck: "verify", orchestrator.RedTeam: "verify",
	orchestrator.Deslop: "verify", sre.Role: "verify", "sre-triage": "verify", orchestrator.QA: "verify",
	orchestrator.CodeReview: "review",
}

// stepRoles names a lane step by the role that runs it, as send-backs name their ends; other steps already do.
var stepRoles = map[string]string{orchestrator.Analyze: analyzer.Role}

func roleOf(step string) string {
	if r, ok := stepRoles[step]; ok {
		return r
	}
	return step
}

// AttemptID is the request's FactoryBench attempt id; the same for every run of the request.
func AttemptID(req string) string { return "t12-" + fbreport.UUIDFor("t12-request:"+req) }

// Enabled is true when getenv has both FACTORYBENCH_URL and FACTORYBENCH_TOKEN: only then is a request reported.
func Enabled(getenv func(string) string) bool {
	return getenv("FACTORYBENCH_URL") != "" && getenv("FACTORYBENCH_TOKEN") != ""
}

// Settings are the factory_config_version settings of a run under prefs: its default model and its autonomy level,
// T12_AUTONOMY in getenv winning over the preference, so runs in different modes report different versions.
func Settings(prefs project.Preferences, getenv func(string) string) []string {
	model := prefs.Roles.Default.Model
	if model == "" {
		model = "default"
	}
	out := []string{"model:" + model}
	if prefs.Roles.Default.Thinking != "" {
		out = append(out, "thinking:"+prefs.Roles.Default.Thinking)
	}
	out = append(out, "autonomy:"+prefs.ResolveAutonomy(getenv(project.AutonomyEnv)).Level)
	var overrides []string
	for _, g := range project.RoleOverrideGroups {
		if prefs.Roles.Override(g) == (project.RoleModel{}) {
			continue
		}
		rm := prefs.Roles.For(g)
		tok := g + ":" + rm.Harness
		if rm.Model != "" {
			tok += "/" + rm.Model
		}
		if rm.Thinking != "" {
			tok += ":" + rm.Thinking
		}
		overrides = append(overrides, tok)
	}
	slices.Sort(overrides)
	return append(out, overrides...)
}

// Announce writes `factorybench attempt: <id>` to out once when the request has a source issue, for the bench to
// finish the attempt; nil out writes nothing.
func Announce(out io.Writer, req string, events []record.Event) {
	if _, ok := fbreport.WorkItem(Source(events)); ok && out != nil {
		fmt.Fprintf(out, "factorybench attempt: %s\n", AttemptID(req))
	}
}

// Source is the issue ref the request-opened event names (`source.ref`), "" for none.
func Source(events []record.Event) string {
	if len(events) == 0 || events[0].Type != record.EvRequestOpened {
		return ""
	}
	source, _ := events[0].Detail["source"].(map[string]any)
	ref, _ := source["ref"].(string)
	return ref
}

func at(ts float64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(int64(ts * 1e6)).UTC()
}

func text(d map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, _ := d[k].(string); strings.TrimSpace(s) != "" {
			first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
			if r := []rune(first); len(r) > 200 {
				first = string(r[:200])
			}
			return first
		}
	}
	return ""
}

func withReason(payload map[string]any, reason string) map[string]any {
	if reason != "" {
		payload["reason"] = reason
	}
	return payload
}

func withLane(payload map[string]any, lane string) map[string]any {
	if lane != "" {
		payload["lane"] = lane
	}
	return payload
}

func checkCoverageFromDetail(detail map[string]any) (cov map[string]string, noop []string, ok bool) {
	cov = map[string]string{}
	switch m := detail["check_coverage"].(type) {
	case map[string]string:
		for k, v := range m {
			cov[k] = v
		}
	case map[string]any:
		for k, v := range m {
			if s, ok := v.(string); ok && s != "" {
				cov[k] = s
			}
		}
	default:
		return nil, nil, false
	}
	if len(cov) == 0 {
		return nil, nil, false
	}
	for k, v := range cov {
		if v == string(record.CoverageNoopTrue) {
			noop = append(noop, k)
		}
	}
	slices.Sort(noop)
	return cov, noop, true
}

// Map is the FactoryBench events of a request's log (version is the factory_config_version); nil when the request
// has no source issue. A human.resumed says by whom: "observer" when the Observer's event ended the wait, else "person".
func Map(events []record.Event, version string) []Event {
	item, ok := fbreport.WorkItem(Source(events))
	if !ok {
		return nil
	}
	first := events[0]
	out := []Event{{Seq: first.Seq, Type: "attempt.started", Key: "started", At: at(first.TS),
		Payload: map[string]any{"work_item": item, "factory_config_version": version, "role": "request"}}}
	waiting := false   // a question (or block) is open: the next person's input or answer resumes it
	waitLane := ""     // the lane of an open block: its next step start resumes it too
	confirmed := false // a wait before confirm is the Context creator planning, after it a block
	parked := map[string]string{}
	asks := map[string]bool{} // command approvals wait apart from questions and blocks, one per ask id
	for _, e := range events {
		key := "e" + strconv.Itoa(e.Seq)
		add := func(typ string, payload map[string]any) {
			out = append(out, Event{Seq: e.Seq, Type: typ, Key: key, Payload: payload, At: at(e.TS)})
		}
		by := "person"
		if e.Detail["by"] == "observer" {
			by = "observer"
		}
		switch e.Type {
		case record.EvSession:
			out = append(out, session(e)...)
		case record.EvRoleReport:
			v, _ := e.Detail["verdict"].(string)
			payload := withLane(map[string]any{"name": e.Role, "passed": v == string(record.Pass)}, e.Lane)
			if cov, noop, ok := checkCoverageFromDetail(e.Detail); ok {
				payload["check_coverage"] = cov
				payload["verified"] = len(noop) == 0
				if len(noop) > 0 {
					payload["noop_checks"] = noop
				}
			}
			add("gate", payload)
		case record.EvMerged:
			add("gate", withLane(map[string]any{"name": "merge", "passed": true}, e.Lane))
		case record.EvConfirmed:
			confirmed = true
		case record.EvQuestion:
			if !waiting {
				add("human.waiting", withReason(map[string]any{"kind": waitKind(confirmed)}, text(e.Detail, "question", "text")))
				waiting, waitLane = true, e.Lane
			}
		case orchestrator.EvParked:
			add("human.waiting", withReason(map[string]any{"kind": "blocking"}, text(e.Detail, "waiting_for")))
			parked[e.Lane] = cmp.Or(e.Step, orchestrator.Policy)
		case record.EvStepDone:
			if step, ok := parked[e.Lane]; ok && e.Step == step {
				add("human.resumed", map[string]any{"by": by})
				delete(parked, e.Lane)
			}
		case record.EvStepStarted, orchestrator.EvRetried:
			if e.Type == orchestrator.EvRetried {
				kind := text(e.Detail, "kind")
				if kind == "" {
					kind = "retry"
				}
				add("send_back", withLane(withReason(map[string]any{"from": roleOf(e.Step), "to": roleOf(e.Step), "kind": kind},
					text(e.Detail, "reason")), e.Lane))
			}
			if waiting && waitLane != "" && e.Lane == waitLane {
				add("human.resumed", map[string]any{"by": by})
				waiting = false
			}
		case orchestrator.EvSendBack:
			from, _ := e.Detail["from"].(string)
			if from == "" {
				from = e.Role
			}
			to, _ := e.Detail["to"].(string)
			if to == "" {
				to = e.Step
			}
			p := withLane(withReason(map[string]any{}, text(e.Detail, "resume")), e.Lane)
			for k, v := range map[string]string{"from": roleOf(from), "to": roleOf(to), "kind": text(e.Detail, "kind")} {
				if v != "" { // unknown is missing, not ""
					p[k] = v
				}
			}
			add("send_back", p)
			if step, ok := parked[e.Lane]; ok && from == step {
				add("human.resumed", map[string]any{"by": by})
				delete(parked, e.Lane)
			}
		// The Context creator's question is answered with an input (`t12 ask --request --answer`), not an answer; the
		// factory answers some questions itself, which no person waited on.
		case record.EvAnswer, record.EvInput:
			if waiting && e.Detail["by"] != "factory" {
				add("human.resumed", map[string]any{"by": by})
				waiting = false
			}
		// The approval events reach the log when the session ends, so their time is the one in the detail.
		case approvals.EvAsked:
			ask, _ := e.Detail["ask"].(string)
			if !asks[ask] {
				asks[ask] = true
				out = append(out, Event{Seq: e.Seq, Type: "human.waiting", Key: key, At: timeIn(e),
					Payload: map[string]any{"kind": "blocking", "reason": "command approval: " + text(e.Detail, "command")}})
			}
		case approvals.EvDecided:
			ask, _ := e.Detail["ask"].(string)
			if asks[ask] {
				p := map[string]any{}
				if o, _ := e.Detail["outcome"].(string); o == "allowed" || o == "denied" {
					p["by"] = by
					if e.Detail["observer"] == true {
						p["by"] = "observer"
					}
				}
				out = append(out, Event{Seq: e.Seq, Type: "human.resumed", Key: key, Payload: p, At: timeIn(e)})
				delete(asks, ask)
			}
		case record.EvDelivered:
			add("attempt.finished", map[string]any{"status": "completed"})
		// A block is a wait, not a finish: orchestrator.Answer resumes it, and FactoryBench keeps the first terminal state.
		// A block that follows an open question is that same wait.
		case record.EvRequestBlocked:
			if !waiting {
				add("human.waiting", withReason(map[string]any{"kind": waitKind(confirmed)}, text(e.Detail, "reason")))
				waiting, waitLane = true, e.Lane
			}
		}
	}
	return out
}

func timeIn(e record.Event) time.Time {
	if t, err := time.Parse(time.RFC3339, text(e.Detail, "at")); err == nil {
		return t.UTC()
	}
	return at(e.TS)
}

func waitKind(confirmed bool) string {
	if confirmed {
		return "blocking"
	}
	return "planning"
}

// session is one usage event per usage entry and one activity event per tool call of a session event.
func session(e record.Event) []Event {
	raw, err := json.Marshal(e.Detail)
	if err != nil {
		return nil
	}
	var s record.Session
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	phase := phases[e.Role]
	step := e.Step
	if step == "" {
		step = e.Role
	}
	var out []Event
	for i, u := range s.Usage {
		p := withLane(map[string]any{"model": u.Model, "input": u.Input, "output": u.Output, "step": step, "role": e.Role,
			"session": s.ID}, e.Lane)
		for name, v := range map[string]string{"harness": s.Harness, "status": s.Status} {
			if v != "" {
				p[name] = v
			}
		}
		if s.Turns > 0 {
			p["turns"] = s.Turns
		}
		for name, n := range map[string]int{"cache_read": u.CacheRead, "cache_write": u.CacheWrite, "reasoning": u.Reasoning} {
			if n > 0 {
				p[name] = n
			}
		}
		if u.CostUSD != nil {
			p["reported_cost_usd"] = *u.CostUSD
		}
		if i == 0 && s.Ended >= s.Started && s.Started > 0 {
			p["duration_ms"] = int64((s.Ended - s.Started) * 1000)
		}
		if phase != "" {
			p["phase"] = phase
		}
		out = append(out, Event{Seq: e.Seq, Type: "usage", Key: "e" + strconv.Itoa(e.Seq) + "-u" + strconv.Itoa(i), Payload: p, At: at(s.Ended)})
	}
	for i, t := range s.Tools {
		p := withLane(map[string]any{"tool": t.Name, "failed": t.Failed}, e.Lane)
		if t.MS > 0 { // 0 is a call that never ended: unknown, not zero
			p["duration_ms"] = t.MS
		}
		if phase != "" {
			p["phase"] = phase
		}
		out = append(out, Event{Seq: e.Seq, Type: "activity", Key: "e" + strconv.Itoa(e.Seq) + "-t" + strconv.Itoa(i), Payload: p, At: at(t.At)})
	}
	return out
}

// Reporter sends a request's FactoryBench events as its log grows. Report never blocks on FactoryBench: the
// Sender queues and sends on its own goroutine.
type Reporter struct {
	Home    record.Home
	Request string
	Version string
	Send    *fbreport.Sender
	From    int // the seq after which events are reported; earlier ones were reported by a run before

	mu   sync.Mutex
	sent int // factory events already reported by this reporter
}

// Report sends the events mapped from factory events not reported yet. A log that cannot be read is skipped:
// reporting never fails the run.
func (r *Reporter) Report() {
	r.mu.Lock()
	defer r.mu.Unlock()
	events, err := r.Home.Events(r.Request)
	if err != nil || len(events) == 0 {
		return
	}
	id := AttemptID(r.Request)
	r.sent = max(r.sent, r.From)
	for _, ev := range Map(events, r.Version) {
		if ev.Seq > r.sent {
			r.Send.Emit(ev.Type, id, ev.Key, ev.Payload, ev.At)
		}
	}
	r.sent = events[len(events)-1].Seq
}
