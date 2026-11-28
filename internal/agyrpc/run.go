package agyrpc

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

const (
	defaultAgyNudge = "Finish by calling the `finish` tool with {\"tool\": ..., \"args\": {...}}."
	deniedNudge     = "That command was not run: this session does not allow it, so it ended your turn with no output. " +
		"Read the code with your file tools instead (and run only the commands your instructions name), " +
		"then finish by calling the `finish` tool with {\"tool\": ..., \"args\": {...}}."
	maxDenied            = 3
	fallbackTokensPerUSD = 500_000
)

type agySession struct {
	spec          omprpc.Spec
	wp            *omprpc.WorkerProcess
	model         string
	nudge         string
	nudged        bool
	denied        int
	stepTurns     int
	turns         int
	rejections    int
	lastRejection string
	calls         []omprpc.Call
	tools         []string
	toolCalls     []omprpc.ToolCall
	toolIndex     map[int]int
	stepUsage     omprpc.ModelUsage
	resultUsage   omprpc.ModelUsage
	sawUsage      bool
}

func modelFromArgv(argv []string) string {
	for i := range argv {
		if argv[i] == "--model" && i+1 < len(argv) && argv[i+1] != "" {
			return argv[i+1]
		}
		if v, ok := strings.CutPrefix(argv[i], "--model="); ok && v != "" {
			return v
		}
	}
	return "unknown"
}

// RunWorker drives one agy stream-json worker session and returns an omprpc.Outcome.
func RunWorker(spec omprpc.Spec) omprpc.Outcome {
	if len(spec.Images) > 0 {
		return omprpc.Outcome{
			Status:    omprpc.StatusError,
			Detail:    "the agy harness does not support image input; switch to omp or claude to attach images",
			Calls:     []omprpc.Call{},
			ToolCalls: []omprpc.ToolCall{},
		}
	}
	if spec.Nudge == "" {
		spec.Nudge = defaultAgyNudge
	}
	wp, err := omprpc.StartWorkerProcess(spec, "agy")
	if err != nil {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: err.Error(), Calls: []omprpc.Call{}, ToolCalls: []omprpc.ToolCall{}}
	}
	defer wp.Close()

	s := &agySession{
		spec: spec, wp: wp, model: modelFromArgv(spec.Argv), nudge: spec.Nudge, calls: []omprpc.Call{},
		toolCalls: []omprpc.ToolCall{}, toolIndex: map[int]int{},
	}
	return s.run()
}

func asInt(v any) int {
	n, _ := asIntOK(v)
	return n
}

func asIntOK(v any) (int, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case string:
		i, err := strconv.Atoi(n)
		return i, err == nil
	default:
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func (s *agySession) sendUser(message string) {
	s.wp.Send(map[string]any{"event": "user", "message": map[string]any{"content": message}})
}

func (s *agySession) usageSlice() []omprpc.ModelUsage {
	if !s.sawUsage {
		return nil
	}
	u := omprpc.ModelUsage{
		Model:     s.model,
		Input:     max(s.stepUsage.Input, s.resultUsage.Input),
		Output:    max(s.stepUsage.Output, s.resultUsage.Output),
		CacheRead: max(s.stepUsage.CacheRead, s.resultUsage.CacheRead),
		Reasoning: max(s.stepUsage.Reasoning, s.resultUsage.Reasoning),
	}
	return []omprpc.ModelUsage{u}
}

func (s *agySession) outcome(status, detail string) omprpc.Outcome {
	turns := max(s.turns, s.stepTurns)
	return omprpc.Outcome{
		Status: status, Detail: detail, Turns: turns,
		Calls: s.calls, Tools: s.tools, Usage: s.usageSlice(), ToolCalls: s.toolCalls,
	}
}

func (s *agySession) recordToolStep(su map[string]any) {
	toolInfo, _ := su["tool_info"].(map[string]any)
	name, _ := su["tool_name"].(string)
	if name == "" && toolInfo != nil {
		name, _ = toolInfo["name"].(string)
	}
	if name == "" {
		return
	}
	state, _ := su["state"].(string)
	stepIdx, hasIdx := asIntOK(su["step_index"])
	if state == "ACTIVE" {
		if hasIdx {
			if _, exists := s.toolIndex[stepIdx]; exists {
				return
			}
		}
		idx := len(s.toolCalls)
		s.toolCalls = append(s.toolCalls, omprpc.ToolCall{Name: name, Started: s.spec.Clock.Now()})
		if hasIdx {
			s.toolIndex[stepIdx] = idx
		}
		return
	}
	if state == "" || state == "PENDING" {
		return
	}
	idx := -1
	if hasIdx {
		if existing, ok := s.toolIndex[stepIdx]; ok {
			idx = existing
		}
	}
	if idx < 0 {
		idx = len(s.toolCalls)
		s.toolCalls = append(s.toolCalls, omprpc.ToolCall{Name: name, Started: s.spec.Clock.Now()})
	}
	if durSec, ok := asFloat(su["duration_seconds"]); ok && durSec >= 0 {
		s.toolCalls[idx].Duration = time.Duration(durSec * float64(time.Second))
	} else if !s.toolCalls[idx].Started.IsZero() {
		s.toolCalls[idx].Duration = max(0, s.spec.Clock.Now().Sub(s.toolCalls[idx].Started))
	}
	s.toolCalls[idx].Failed = state == "ERROR" || state == "FAILED" || state == "CANCELLED" || (toolInfo != nil && toolInfo["error"] != nil)
	if hasIdx {
		delete(s.toolIndex, stepIdx)
	}
}

func (s *agySession) addStepUsage(u map[string]any) {
	if len(u) == 0 {
		return
	}
	in, out, think, cache := asInt(u["input_tokens"]), asInt(u["output_tokens"]), asInt(u["thinking_tokens"]), asInt(u["cache_read_tokens"])
	if in == 0 && out == 0 && think == 0 && cache == 0 {
		return
	}
	s.sawUsage = true
	s.stepUsage.Input += in
	s.stepUsage.Output += out
	s.stepUsage.Reasoning += think
	s.stepUsage.CacheRead += cache
}

func (s *agySession) setResultUsage(u map[string]any) {
	if len(u) == 0 {
		return
	}
	in, out, think, cache := asInt(u["input_tokens"]), asInt(u["output_tokens"]), asInt(u["thinking_tokens"]), asInt(u["cache_read_tokens"])
	if in == 0 && out == 0 && think == 0 && cache == 0 {
		return
	}
	s.sawUsage = true
	s.resultUsage = omprpc.ModelUsage{
		Input: in, Output: out, Reasoning: think, CacheRead: cache,
	}
}

func (s *agySession) totalTokens() int {
	var total int
	for _, u := range s.usageSlice() {
		total += u.Input + u.Output + u.CacheRead + u.CacheWrite
	}
	return total
}

func (s *agySession) tokenCapHit() (string, bool) {
	total := s.totalTokens()
	if s.spec.MaxTokens > 0 {
		if total > s.spec.MaxTokens {
			return fmt.Sprintf("used %d tokens, over the cap of %d", total, s.spec.MaxTokens), true
		}
		return "", false
	}
	if s.spec.MaxCost != nil {
		limit := max(1, int(*s.spec.MaxCost*fallbackTokensPerUSD))
		if *s.spec.MaxCost <= 0 {
			limit = 0
		}
		if total > limit {
			return fmt.Sprintf("used %d tokens, over the derived token cap of %d ($%s budget)",
				total, limit, strconv.FormatFloat(*s.spec.MaxCost, 'f', -1, 64)), true
		}
	}
	return "", false
}

func deniedAction(result map[string]any) bool {
	denied, _ := result["denied_actions"].([]any)
	for _, d := range denied {
		if a, _ := d.(map[string]any); a["action"] == "command" {
			return true
		}
	}
	return false
}

func extractToolCall(result map[string]any) (string, map[string]any, bool) {
	if so, ok := result["structured_output"].(map[string]any); ok {
		if tool, args, ok := splitCallObj(so); ok {
			return tool, args, true
		}
	}
	if resp, ok := result["response"].(string); ok && strings.TrimSpace(resp) != "" {
		if v, ok := omprpc.DecodeJSON(strings.TrimSpace(resp)); ok {
			if m, ok := v.(map[string]any); ok {
				if tool, args, ok := splitCallObj(m); ok {
					return tool, args, true
				}
			}
		}
	}
	return "", nil, false
}

func splitCallObj(m map[string]any) (string, map[string]any, bool) {
	tool, ok := m["tool"].(string)
	if !ok || strings.TrimSpace(tool) == "" {
		return "", nil, false
	}
	args, ok := m["args"].(map[string]any)
	if !ok {
		args = map[string]any{}
	}
	return tool, args, true
}

func (s *agySession) run() omprpc.Outcome {
	s.sendUser(s.spec.Prompt)
	for {
		var line string
		select {
		case l, ok := <-s.wp.Lines:
			if !ok {
				code := s.wp.WaitExit(omprpc.KillGrace)
				tail := s.wp.WaitStderr(omprpc.KillGrace)
				if omprpc.RateLimited.MatchString(tail) {
					return s.outcome(omprpc.StatusRateLimited, tail)
				}
				if s.lastRejection != "" {
					return s.outcome(omprpc.StatusRejected, s.lastRejection)
				}
				if tail != "" {
					return s.outcome(omprpc.StatusError, fmt.Sprintf("agy exited %d: %s", code, tail))
				}
				return s.outcome(omprpc.StatusError, fmt.Sprintf("agy exited %d before finishing", code))
			}
			line = l
		case <-s.wp.Timeout:
			_, tail := s.wp.StopAndWait(omprpc.KillGrace)
			if omprpc.RateLimited.MatchString(tail) {
				return s.outcome(omprpc.StatusRateLimited, tail)
			}
			return s.outcome(omprpc.StatusTimeout, fmt.Sprintf("worker session exceeded %s", s.spec.Timeout))
		}

		v, ok := s.wp.RecordOut(line)
		if !ok {
			continue
		}
		f, ok := v.(map[string]any)
		if !ok {
			continue
		}

		switch f["event"] {
		case "init":
			if initObj, ok := f["init"].(map[string]any); ok {
				if m, ok := initObj["model"].(string); ok && m != "" {
					s.model = m
				}
				if rawTools, ok := initObj["tools"].([]any); ok {
					s.tools = make([]string, 0, len(rawTools))
					for _, item := range rawTools {
						if name, ok := item.(string); ok {
							s.tools = append(s.tools, name)
						}
					}
				}
			}

		case "step_update":
			su, _ := f["step_update"].(map[string]any)
			switch su["step_type"] {
			case "tool":
				s.recordToolStep(su)
			case "agent_response":
				if su["state"] == "DONE" {
					s.stepTurns++
					if u, ok := su["usage"].(map[string]any); ok {
						s.addStepUsage(u)
						if detail, capped := s.tokenCapHit(); capped {
							s.wp.StopAndWait(omprpc.KillGrace)
							return s.outcome(omprpc.StatusCostCap, detail)
						}
					}
					if s.spec.MaxTurns > 0 && s.stepTurns > s.spec.MaxTurns {
						s.wp.StopAndWait(omprpc.KillGrace)
						return s.outcome(omprpc.StatusTurnCap, fmt.Sprintf("reached %d turns", s.stepTurns))
					}
				}
			}

		case "result":
			res, _ := f["result"].(map[string]any)
			if n := asInt(res["num_turns"]); n > s.turns {
				s.turns = n
			} else if s.turns == 0 {
				s.turns = max(1, s.stepTurns)
			}
			if u, ok := res["usage"].(map[string]any); ok {
				s.setResultUsage(u)
				if detail, capped := s.tokenCapHit(); capped {
					s.wp.StopAndWait(omprpc.KillGrace)
					return s.outcome(omprpc.StatusCostCap, detail)
				}
			}

			status, _ := res["status"].(string)
			errMsg, _ := res["error"].(string)
			if status == "ERROR" {
				_, tail := s.wp.StopAndWait(omprpc.KillGrace)
				combined := strings.TrimSpace(errMsg)
				if combined == "" {
					combined = tail
				}
				if omprpc.RateLimited.MatchString(combined) {
					return s.outcome(omprpc.StatusRateLimited, combined)
				}
				return s.outcome(omprpc.StatusError, combined)
			}

			tool, args, hasCall := extractToolCall(res)
			if !hasCall {
				if deniedAction(res) && s.denied < maxDenied {
					s.denied++
					s.sendUser(deniedNudge)
					continue
				}
				if !s.nudged {
					s.nudged = true
					s.sendUser(s.nudge)
					continue
				}
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusNoCall, "worker finished without a valid {tool, args} output")
			}

			accepted, msg, final := s.spec.OnCall(tool, args)
			s.calls = append(s.calls, omprpc.Call{Tool: tool, Args: args, OK: accepted, Message: msg})
			if accepted {
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusAccepted, msg)
			}

			s.lastRejection = msg
			s.rejections++
			if final || s.rejections > s.spec.MaxRejections {
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusRejected, msg)
			}
			if s.spec.MaxTurns > 0 && max(s.turns, s.stepTurns) > s.spec.MaxTurns {
				s.wp.StopAndWait(omprpc.KillGrace)
				return s.outcome(omprpc.StatusTurnCap, msg)
			}
			s.sendUser("Your tool call was rejected by the factory:\n" + msg + "\nFix only that problem and finish again with a valid `finish` call.")
		}
	}
}
