package ccrpc_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

type obj = map[string]any

// fake is a scripted `claude -p --input-format stream-json --output-format stream-json` on pipes.
type fake struct {
	t               *testing.T
	inR, outR, errR *io.PipeReader
	inW, outW, errW *io.PipeWriter
	frames          chan obj
	done            chan struct{}
	kill            sync.Once
	killed          atomic.Bool
	seq             int
	listed          []any
	argv            []string
}

func (p *fake) Stdin() io.WriteCloser { return p.inW }
func (p *fake) Stdout() io.Reader     { return p.outR }
func (p *fake) Stderr() io.Reader     { return p.errR }

func (p *fake) Wait() int {
	<-p.done
	if p.killed.Load() {
		return -9
	}
	return 0
}

func (p *fake) Kill() {
	p.kill.Do(func() {
		p.killed.Store(true)
		p.inR.CloseWithError(io.ErrClosedPipe)
		p.outW.CloseWithError(io.ErrClosedPipe)
	})
}

// starter runs script as the process.
type starter struct {
	t      *testing.T
	script func(*fake)
	proc   *fake
}

func (s *starter) Start(argv []string, _ string, _ []string) (omprpc.Proc, error) {
	p := &fake{t: s.t, frames: make(chan obj, 16), done: make(chan struct{}), argv: argv}
	p.inR, p.inW = io.Pipe()
	p.outR, p.outW = io.Pipe()
	p.errR, p.errW = io.Pipe()
	s.proc = p
	go func() {
		defer close(p.frames)
		sc := bufio.NewScanner(p.inR)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var f obj
			if json.Unmarshal(sc.Bytes(), &f) == nil {
				p.frames <- f
			}
		}
	}()
	go func() {
		defer close(p.done)
		defer p.errW.Close()
		defer p.outW.Close()
		s.script(p)
	}()
	return p, nil
}

func (p *fake) emit(f obj) {
	line, _ := json.Marshal(f)
	_, _ = p.outW.Write(append(line, '\n'))
}

// next is the next frame the driver sent; nil once stdin is closed.
func (p *fake) next() obj { return <-p.frames }

// rest reads until stdin closes and returns what came.
func (p *fake) rest() []obj {
	var out []obj
	for f := p.next(); f != nil; f = p.next() {
		out = append(out, f)
	}
	return out
}

func (p *fake) mcp(method string, params obj) obj {
	p.seq++
	p.emit(obj{"type": "control_request", "request_id": fmt.Sprintf("r%d", p.seq), "request": obj{
		"subtype": "mcp_message", "server_name": "t12",
		"message": obj{"jsonrpc": "2.0", "id": p.seq, "method": method, "params": params}}})
	reply := p.next()
	return reply["response"].(obj)["response"].(obj)["mcp_response"].(obj)
}

// start answers initialize, mounts the tools as Claude Code does and returns the first prompt.
func (p *fake) start() string {
	if f := p.next(); f["type"] != "control_request" || f["request"].(obj)["subtype"] != "initialize" ||
		!reflect.DeepEqual(f["request"].(obj)["sdkMcpServers"], []any{"t12"}) {
		p.t.Errorf("first frame %v, want initialize with sdkMcpServers [t12]", f)
	}
	p.mcp("initialize", obj{"protocolVersion": "2025-11-25"})
	p.listed = p.mcp("tools/list", nil)["result"].(obj)["tools"].([]any)
	p.emit(obj{"type": "control_response", "response": obj{"subtype": "success", "request_id": "init", "response": obj{}}})
	p.emit(obj{"type": "system", "subtype": "init", "tools": []any{"Read", "mcp__t12__done"}})
	user := p.next()
	return user["message"].(obj)["content"].(string)
}

func (p *fake) call(args obj) obj {
	return p.mcp("tools/call", obj{"name": "done", "arguments": args})["result"].(obj)
}

func (p *fake) assistant(id string) {
	p.emit(obj{"type": "assistant", "message": obj{"id": id, "role": "assistant", "content": []any{}}})
}

var usage = obj{"claude-opus-5-5": obj{"inputTokens": 10, "outputTokens": 5, "cacheReadInputTokens": 100,
	"cacheCreationInputTokens": 20, "costUSD": 0.25}}

func (p *fake) result(extra obj) {
	f := obj{"type": "result", "subtype": "success", "is_error": false, "modelUsage": usage, "total_cost_usd": 0.25}
	for k, v := range extra {
		f[k] = v
	}
	p.emit(f)
}

var doneTool = obj{"name": "done", "label": "Done", "description": "Finish the task.",
	"parameters": obj{"type": "object", "properties": obj{"x": obj{"type": "integer"}}}}

func checker(_ string, arguments map[string]any) (bool, string, bool) {
	if _, bad := arguments["wrong"]; bad {
		return false, "unexpected argument: wrong", false
	}
	return true, "accepted", true
}

func run(t *testing.T, script func(*fake), adjust func(*omprpc.Spec)) (omprpc.Outcome, *starter) {
	t.Helper()
	s := &starter{t: t, script: script}
	spec := omprpc.Spec{Argv: []string{"claude", "-p"}, Dir: t.TempDir(), Prompt: "Do the task.",
		HostTools: []map[string]any{doneTool}, OnCall: checker, MaxTurns: 50, Timeout: 10 * time.Second,
		Transcript: filepath.Join(t.TempDir(), "t.jsonl"), MaxRejections: omprpc.DefaultMaxRejections,
		Starter: s, Clock: fakeomp.NewClock()}
	if adjust != nil {
		adjust(&spec)
	}
	return ccrpc.RunWorker(spec), s
}

func TestAnAcceptedCallEndsTheSessionWithAnInterruptAndKeepsTheLastUsage(t *testing.T) {
	t.Parallel()
	var prompt string
	var reply obj
	var after []obj
	out, s := run(t, func(p *fake) {
		prompt = p.start()
		p.assistant("m1")
		p.assistant("m1")
		reply = p.call(obj{"x": 1})
		after = p.rest()
		p.result(nil)
	}, nil)
	if out.Status != omprpc.StatusAccepted || out.Detail != "accepted" || out.Turns != 1 {
		t.Fatalf("outcome %s %q turns %d, want accepted after one turn", out.Status, out.Detail, out.Turns)
	}
	if prompt != "Do the task." {
		t.Errorf("first prompt %q", prompt)
	}
	want := []any{map[string]any{"name": "done", "description": "Finish the task.", "inputSchema": doneTool["parameters"]}}
	if got, _ := json.Marshal(s.proc.listed); string(got) != mustJSON(want) {
		t.Errorf("tools/list gave %s, want %s", got, mustJSON(want))
	}
	if reply["isError"] != nil || reply["content"].([]any)[0].(obj)["text"] != "accepted" {
		t.Errorf("call answered %v", reply)
	}
	if len(after) != 1 || after[0]["request"].(obj)["subtype"] != "interrupt" {
		t.Errorf("after the accepted call the driver sent %v, want one interrupt", after)
	}
	if !reflect.DeepEqual(out.Tools, []string{"Read", "mcp__t12__done"}) {
		t.Errorf("tools %v, want those of system/init", out.Tools)
	}
	wantUsage := []omprpc.ModelUsage{{Model: "claude-opus-5-5", Input: 10, Output: 5, CacheRead: 100, CacheWrite: 20, CostUSD: 0.25}}
	if !reflect.DeepEqual(out.Usage, wantUsage) {
		t.Errorf("usage %+v, want %+v", out.Usage, wantUsage)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestARefusedCallIsAnsweredWithIsErrorAndTheModelMayTryAgain(t *testing.T) {
	t.Parallel()
	var first, second obj
	out, _ := run(t, func(p *fake) {
		p.start()
		first = p.call(obj{"wrong": 1})
		second = p.call(obj{"x": 1})
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusAccepted || len(out.Calls) != 2 || out.Calls[0].OK || !out.Calls[1].OK {
		t.Fatalf("outcome %s calls %+v, want accepted on the second call", out.Status, out.Calls)
	}
	if first["isError"] != true || first["content"].([]any)[0].(obj)["text"] != "unexpected argument: wrong" {
		t.Errorf("refused call answered %v", first)
	}
	if second["isError"] != nil {
		t.Errorf("accepted call answered %v", second)
	}
}

func TestAResultWithoutACallGetsTheNudgeOnceThenEndsAsNoCall(t *testing.T) {
	t.Parallel()
	var nudge obj
	out, _ := run(t, func(p *fake) {
		p.start()
		p.call(obj{"wrong": 1})
		p.result(nil)
		nudge = p.next()
		p.result(nil)
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusNoCall ||
		out.Detail != "no tool call after the follow-up prompt; last rejection: unexpected argument: wrong" {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
	if nudge["type"] != "user" || nudge["message"].(obj)["content"] != omprpc.DefaultNudge {
		t.Errorf("nudge %v", nudge)
	}
}

func TestMoreAssistantMessagesThanMaxTurnsEndTheSessionAtTheTurnCap(t *testing.T) {
	t.Parallel()
	var after []obj
	out, _ := run(t, func(p *fake) {
		p.start()
		for _, id := range []string{"a", "b", "c"} {
			p.assistant(id)
		}
		after = p.rest()
	}, func(s *omprpc.Spec) { s.MaxTurns = 2 })
	if out.Status != omprpc.StatusTurnCap || out.Detail != "more than 2 turns without an accepted call" {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
	if len(after) != 1 || after[0]["request"].(obj)["subtype"] != "interrupt" {
		t.Errorf("after the cap the driver sent %v, want an interrupt", after)
	}
}

func TestTheBudgetFlagEndingTheSessionIsTheCostCap(t *testing.T) {
	t.Parallel()
	limit := 0.5
	out, _ := run(t, func(p *fake) {
		p.start()
		p.result(obj{"subtype": "error_max_budget_usd", "is_error": true, "total_cost_usd": 0.7})
		p.rest()
	}, func(s *omprpc.Spec) { s.MaxCost = &limit })
	if out.Status != omprpc.StatusCostCap || out.Detail != "spent $0.7000, over the --max-budget-usd cap of $0.5" {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
}

func TestARefusalForLoadIsRateLimitedNotAnError(t *testing.T) {
	t.Parallel()
	out, _ := run(t, func(p *fake) {
		p.start()
		p.emit(obj{"type": "system", "subtype": "api_retry", "attempt": 1, "error_status": 529, "error": "overloaded"})
		p.result(obj{"subtype": "success", "is_error": true, "result": "API Error: Repeated 529 Overloaded errors"})
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome %s %q, want rate-limited", out.Status, out.Detail)
	}
}

func TestAnotherErrorResultIsAnError(t *testing.T) {
	t.Parallel()
	out, _ := run(t, func(p *fake) {
		p.start()
		p.result(obj{"is_error": true, "result": "Not logged in"})
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusError || out.Detail != "claude reported an error: Not logged in" {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
}

// At the deadline claude is interrupted and its stdin closed, so it exits on its own (and sends its last
// result, whose usage counts); one that keeps running past DrainGrace is killed.
func TestASessionPastTheWallClockIsInterruptedThenKilledAsATimeout(t *testing.T) {
	t.Parallel()
	for name, exits := range map[string]bool{"exits": true, "hangs": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clock := fakeomp.NewClock()
			var after []obj
			out, s := run(t, func(p *fake) {
				p.start()
				clock.Advance(11 * time.Second)
				after = p.rest()
				if exits {
					p.result(nil)
				}
				if !exits {
					for !p.killed.Load() {
						clock.Advance(omprpc.DrainGrace)
						time.Sleep(time.Millisecond)
					}
				}
			}, func(s *omprpc.Spec) { s.Clock = clock })
			if out.Status != omprpc.StatusTimeout || out.Detail != "no outcome within 10s" {
				t.Fatalf("outcome %s %q", out.Status, out.Detail)
			}
			if len(after) != 1 || after[0]["request"].(obj)["subtype"] != "interrupt" {
				t.Errorf("frames after the deadline %v, want an interrupt", after)
			}
			if s.proc.killed.Load() == exits {
				t.Errorf("killed %v, want %v", s.proc.killed.Load(), !exits)
			}
			if exits && (len(out.Usage) != 1 || out.Usage[0].CostUSD != 0.25) {
				t.Errorf("usage %+v, want the last result's", out.Usage)
			}
		})
	}
}

// system/api_retry alone marks the session: an error result whose own text names no load is still rate-limited.
func TestAnAPIRetryForLoadMakesTheNextErrorResultRateLimited(t *testing.T) {
	t.Parallel()
	out, _ := run(t, func(p *fake) {
		p.start()
		p.emit(obj{"type": "system", "subtype": "api_retry", "attempt": 1, "error_status": 429, "error": "rate_limit_error"})
		p.result(obj{"subtype": "error_during_execution", "is_error": true, "result": "request failed"})
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusRateLimited || !strings.HasPrefix(out.Detail, "claude was retrying a refused request: 429 rate_limit_error") {
		t.Fatalf("outcome %s %q, want rate-limited from the retry", out.Status, out.Detail)
	}
}

func TestMoreRefusalsThanMaxRejectionsEndTheSessionAsRejected(t *testing.T) {
	t.Parallel()
	var after []obj
	out, _ := run(t, func(p *fake) {
		p.start()
		for range 3 {
			p.call(obj{"wrong": 1})
		}
		after = p.rest()
	}, func(s *omprpc.Spec) { s.MaxRejections = 2 })
	if out.Status != omprpc.StatusRejected || out.Detail != "unexpected argument: wrong" || len(out.Calls) != 3 {
		t.Fatalf("outcome %s %q calls %d, want rejected after the third refusal", out.Status, out.Detail, len(out.Calls))
	}
	if len(after) != 1 || after[0]["request"].(obj)["subtype"] != "interrupt" {
		t.Errorf("after the last refusal the driver sent %v, want an interrupt", after)
	}
}

func TestARefusedInitializeIsAnError(t *testing.T) {
	t.Parallel()
	out, _ := run(t, func(p *fake) {
		p.next()
		p.emit(obj{"type": "control_response", "response": obj{"subtype": "error", "request_id": "init", "error": "no such server"}})
		p.rest()
	}, nil)
	if out.Status != omprpc.StatusError || out.Detail != "claude refused initialize: no such server" {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
}

func TestClaudeExitingBeforeACallIsAnError(t *testing.T) {
	t.Parallel()
	out, _ := run(t, func(p *fake) {
		p.next()
		_, _ = p.errW.Write([]byte("boom\n"))
	}, nil)
	if out.Status != omprpc.StatusError || !strings.HasPrefix(out.Detail, "claude exited with code 0 before a tool call was accepted") || !strings.Contains(out.Detail, ": boom") {
		t.Fatalf("outcome %s %q", out.Status, out.Detail)
	}
}

// Every tool_use block is a tool call, built-in or host, matched to its tool_result by id: is_error is a failed
// call, it starts when the tool_use arrived and lasts until its result. A host tool loses its mcp__t12__ prefix;
// a call with no result has no duration. A session that ran no tool has an empty list, not nil.
func TestToolCallsAreTheToolUseBlocksTimedToTheirResults(t *testing.T) {
	t.Parallel()
	clock := fakeomp.NewClock()
	t0 := clock.Now()
	// A tools/list round trip after each frame: the driver has handled the frame before the clock moves.
	use := func(p *fake, msg string, blocks ...any) {
		p.emit(obj{"type": "assistant", "message": obj{"id": msg, "role": "assistant", "content": blocks}})
		p.mcp("tools/list", nil)
	}
	result := func(p *fake, id string, failed bool) {
		p.emit(obj{"type": "user", "message": obj{"role": "user", "content": []any{
			obj{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": "x"}}}})
		p.mcp("tools/list", nil)
	}
	out, _ := run(t, func(p *fake) {
		p.start()
		use(p, "m1", obj{"type": "text", "text": "reading"}, obj{"type": "tool_use", "id": "u1", "name": "Read", "input": obj{}},
			obj{"type": "tool_use", "id": "u2", "name": "Bash", "input": obj{}})
		clock.Advance(2 * time.Second)
		result(p, "u2", true)
		clock.Advance(time.Second)
		result(p, "u1", false)
		result(p, "nope", false)
		use(p, "m2", obj{"type": "tool_use", "id": "u3", "name": "mcp__t12__done", "input": obj{"x": 1}})
		clock.Advance(time.Second)
		p.call(obj{"x": 1})
		p.rest()
	}, func(s *omprpc.Spec) { s.Clock = clock })
	want := []omprpc.ToolCall{
		{Name: "Read", Started: t0, Duration: 3 * time.Second},
		{Name: "Bash", Failed: true, Started: t0, Duration: 2 * time.Second},
		{Name: "done", Started: t0.Add(3 * time.Second), Duration: time.Second},
	}
	if out.Status != omprpc.StatusAccepted || !reflect.DeepEqual(out.ToolCalls, want) {
		t.Fatalf("outcome %s tool calls %+v, want %+v", out.Status, out.ToolCalls, want)
	}
	if len(out.Calls) != 1 || out.Calls[0].Tool != "done" || !out.Calls[0].OK {
		t.Errorf("host calls %+v, want the accepted final answer", out.Calls)
	}
	none, _ := run(t, func(p *fake) {
		p.start()
		p.call(obj{"x": 1})
		p.rest()
	}, nil)
	if none.ToolCalls == nil || len(none.ToolCalls) != 0 {
		t.Errorf("tool calls %#v, want an empty list", none.ToolCalls)
	}
}
