package omprpc_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// toolCalls runs one session whose first turn streams the given built-in tool frames, then calls
// done; the clock moves 1s on every read, so a duration is the number of reads in between.
func toolCalls(t *testing.T, mode, tools string) omprpc.Outcome {
	t.Helper()
	o := defaults()
	o.mode, o.tick, o.timeout = mode, time.Second, time.Hour
	o.steps = []map[string]any{step(map[string]any{"x": 1})}
	if tools != "" {
		o.env = map[string]string{"FAKE_OMP_TOOLS": tools}
	}
	return newRig(t).run(o)
}

type call struct {
	name     string
	failed   bool
	at, secs int64 // start after the first call and duration, in seconds
}

func calls(out omprpc.Outcome) []call {
	got := []call{}
	if len(out.ToolCalls) == 0 {
		return got
	}
	first := out.ToolCalls[0].Started
	for _, c := range out.ToolCalls {
		got = append(got, call{c.Name, c.Failed, int64(c.Started.Sub(first) / time.Second), int64(c.Duration / time.Second)})
	}
	return got
}

func TestToolCallsKeepStartOrderDurationAndFailure(t *testing.T) {
	t.Parallel()
	out := toolCalls(t, "", `[{"start":"a","tool":"read"},{"end":"a"},{"start":"b","tool":"bash"},{"end":"b","error":true}]`)
	// reads: start a 1, end a 2, start b 3, end b 4, the host call's start 5 and its answer 6
	want := []call{{"read", false, 0, 1}, {"bash", true, 2, 1}, {"done", false, 4, 1}}
	if got := calls(out); out.Status != omprpc.StatusAccepted || !reflect.DeepEqual(got, want) {
		t.Errorf("outcome %s, tool calls %+v, want %+v", out.Status, got, want)
	}
}

func TestAToolThatNeverEndedKeepsNoDuration(t *testing.T) {
	t.Parallel()
	out := toolCalls(t, "", `[{"start":"a","tool":"bash"}]`)
	want := []call{{"bash", false, 0, 0}, {"done", false, 1, 1}}
	if got := calls(out); !reflect.DeepEqual(got, want) {
		t.Errorf("tool calls %+v, want %+v", got, want)
	}
}

func TestInterleavedToolCallsAreMatchedByID(t *testing.T) {
	t.Parallel()
	out := toolCalls(t, "", `[{"start":"a","tool":"read"},{"start":"b","tool":"grep"},{"end":"b","error":true},{"end":"a"}]`)
	want := []call{{"read", false, 0, 3}, {"grep", true, 1, 1}, {"done", false, 4, 1}}
	if got := calls(out); !reflect.DeepEqual(got, want) {
		t.Errorf("tool calls %+v, want %+v", got, want)
	}
}

func TestAHostToolCallIsCountedOnceThoughOmpAlsoStreamsIt(t *testing.T) {
	t.Parallel()
	// bad-then-good: the first done is refused; like omp, each host call's tool_execution_start comes
	// before its host_tool_call and its end after the answer (same toolCallId); the second is accepted.
	out := toolCalls(t, "bad-then-good", "")
	// reads: call 1's start 0, its answer 1, its end 2; call 2's start 3, its answer 4
	want := []call{{"done", true, 0, 2}, {"done", false, 3, 1}}
	if got := calls(out); out.Status != omprpc.StatusAccepted || !reflect.DeepEqual(got, want) {
		t.Errorf("outcome %s, tool calls %+v, want %+v", out.Status, got, want)
	}
}

func TestASessionWithNoToolCallsReadsAnEmptyListNotNil(t *testing.T) {
	t.Parallel()
	out := toolCalls(t, "never", "")
	if out.ToolCalls == nil || len(out.ToolCalls) != 0 {
		t.Errorf("tool calls %#v, want an empty list (omprpc reads tools)", out.ToolCalls)
	}
}
