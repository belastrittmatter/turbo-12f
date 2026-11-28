// Package ccrpc drives one Claude Code worker session (`claude -p`, stream-json both ways) the way omprpc
// drives omp, with omprpc's Spec, Outcome, Call and statuses.
package ccrpc

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Server is the name of the SDK MCP server; Claude Code shows its tools as mcp__t12__<name>.
const Server = "t12"

type frame = map[string]any

type verdict struct {
	status, detail string
	interrupt      bool
}

type session struct {
	spec          omprpc.Spec
	wp            *omprpc.WorkerProcess
	mcpTools      []map[string]any
	nudged        bool
	turns         int
	messages      map[string]bool
	rejections    int
	lastRejection string
	calls         []omprpc.Call
	tools         []string
	rateError     string
	usage         []omprpc.ModelUsage
	toolCalls     []omprpc.ToolCall
	open          map[string]int
}

// RunWorker runs one Claude Code worker session; see omprpc.RunWorker for the contract.
func RunWorker(spec omprpc.Spec) omprpc.Outcome {
	if err := omprpc.CheckImages(spec.Images); err != nil {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: err.Error(), Calls: []omprpc.Call{}}
	}
	if spec.Nudge == "" {
		spec.Nudge = omprpc.DefaultNudge
	}
	mcpTools := make([]map[string]any, len(spec.HostTools))
	for i, tool := range spec.HostTools {
		schema := tool["parameters"]
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		mcpTools[i] = map[string]any{"name": tool["name"], "description": tool["description"], "inputSchema": schema}
	}
	if _, err := store.Canonical(mcpTools); err != nil {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: "host tools are not JSON: " + err.Error(), Calls: []omprpc.Call{}}
	}
	wp, err := omprpc.StartWorkerProcess(spec, Harness)
	if err != nil {
		return omprpc.Outcome{Status: omprpc.StatusError, Detail: err.Error(), Calls: []omprpc.Call{}}
	}
	defer wp.Close()

	s := &session{
		spec: spec, wp: wp, mcpTools: mcpTools, messages: map[string]bool{},
		calls: []omprpc.Call{}, toolCalls: []omprpc.ToolCall{}, open: map[string]int{},
	}
	wp.Send(frame{"type": "control_request", "request_id": "init",
		"request": frame{"subtype": "initialize", "sdkMcpServers": []any{Server}}})
	return s.run()
}

func (s *session) recordOut(line string) frame {
	v, ok := s.wp.RecordOut(line)
	if !ok {
		return nil
	}
	f, _ := v.(map[string]any)
	return f
}

func (s *session) sendUser(text string, images []omprpc.Image) {
	var content any = text
	if len(images) > 0 {
		blocks := make([]any, 0, len(images)+1)
		for _, img := range images {
			blocks = append(blocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": img.MIMEType,
					"data":       base64.StdEncoding.EncodeToString(img.Data),
				},
			})
		}
		if text != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": text})
		}
		content = blocks
	}
	s.wp.Send(frame{"type": "user", "message": frame{"role": "user", "content": content}, "parent_tool_use_id": nil})
}

func (s *session) outcome(status, detail string) omprpc.Outcome {
	return omprpc.Outcome{Status: status, Detail: detail, Turns: s.turns, Calls: s.calls, Tools: s.tools, Usage: s.usage,
		ToolCalls: s.toolCalls}
}

func (s *session) run() omprpc.Outcome {
	for {
		select {
		case line, ok := <-s.wp.Lines:
			if !ok {
				return s.died()
			}
			if f := s.recordOut(line); f != nil {
				if v := s.onFrame(f); v != nil {
					return s.conclude(*v)
				}
			}
		case <-s.wp.Timeout:
			s.interrupt()
			s.end()
			if s.rateError != "" {
				return s.outcome(omprpc.StatusRateLimited, s.rateError)
			}
			return s.outcome(omprpc.StatusTimeout,
				"no outcome within "+strconv.FormatFloat(s.spec.Timeout.Seconds(), 'f', -1, 64)+"s")
		}
	}
}

func (s *session) end() {
	s.wp.CloseStdin()
	s.wp.DrainLines(omprpc.DrainGrace, func(f map[string]any) {
		if f["type"] == "result" {
			s.addUsage(f["modelUsage"])
		}
	})
}

func (s *session) interrupt() {
	s.wp.Send(frame{"type": "control_request", "request_id": "stop", "request": frame{"subtype": "interrupt"}})
}

func (s *session) conclude(v verdict) omprpc.Outcome {
	if v.interrupt {
		s.interrupt()
	}
	s.end()
	return s.outcome(v.status, v.detail)
}

func (s *session) died() omprpc.Outcome {
	code := s.wp.WaitExit(omprpc.KillGrace)
	tail := s.wp.WaitStderr(omprpc.KillGrace)
	if s.rateError != "" {
		return s.outcome(omprpc.StatusRateLimited, s.rateError)
	}
	if tail != "" && omprpc.RateLimited.MatchString(tail) {
		return s.outcome(omprpc.StatusRateLimited, tail)
	}
	detail := fmt.Sprintf("claude exited with code %d before a tool call was accepted", code)
	if tail != "" {
		detail += ": " + tail
	}
	return s.outcome(omprpc.StatusError, detail)
}

func (s *session) onFrame(f frame) *verdict {
	switch f["type"] {
	case "control_request":
		request, _ := f["request"].(map[string]any)
		if request["subtype"] == "mcp_message" {
			return s.onMCP(f["request_id"], request)
		}
		s.wp.Send(frame{"type": "control_response", "response": frame{"subtype": "error",
			"request_id": f["request_id"], "error": "not supported by the factory"}})
	case "control_response":
		response, _ := f["response"].(map[string]any)
		if response["request_id"] != "init" {
			return nil
		}
		if response["subtype"] != "success" {
			return &verdict{omprpc.StatusError, "claude refused initialize: " + omprpc.Show(response["error"]), false}
		}
		s.sendUser(s.spec.Prompt, s.spec.Images)
	case "system":
		switch f["subtype"] {
		case "init":
			s.tools = []string{}
			list, _ := f["tools"].([]any)
			for _, t := range list {
				if name, ok := t.(string); ok {
					s.tools = append(s.tools, name)
				}
			}
		case "api_retry":
			text := strings.TrimSpace(omprpc.Show(f["error_status"]) + " " + omprpc.Show(f["error"]))
			if omprpc.RateLimited.MatchString(text) {
				s.rateError = "claude was retrying a refused request: " + text
			}
		}
	case "assistant":
		message, _ := f["message"].(map[string]any)
		id, _ := message["id"].(string)
		if f["error"] == nil {
			s.rateError = ""
		}
		s.onBlocks(message, "tool_use")
		if id == "" || !s.messages[id] {
			s.messages[id] = true
			s.turns++
			if s.spec.MaxTurns > 0 && s.turns > s.spec.MaxTurns {
				return &verdict{omprpc.StatusTurnCap, fmt.Sprintf("more than %d turns without an accepted call", s.spec.MaxTurns), true}
			}
		}
	case "user":
		message, _ := f["message"].(map[string]any)
		s.onBlocks(message, "tool_result")
	case "result":
		return s.onResult(f)
	}
	return nil
}

func (s *session) onBlocks(message map[string]any, kind string) {
	blocks, _ := message["content"].([]any)
	for _, b := range blocks {
		block, _ := b.(map[string]any)
		if block["type"] != kind {
			continue
		}
		if kind == "tool_use" {
			id, _ := block["id"].(string)
			name, _ := block["name"].(string)
			s.open[id] = len(s.toolCalls)
			s.toolCalls = append(s.toolCalls, omprpc.ToolCall{Name: strings.TrimPrefix(name, "mcp__"+Server+"__"), Started: s.wp.Clock.Now()})
			continue
		}
		id, _ := block["tool_use_id"].(string)
		if i, ok := s.open[id]; ok {
			delete(s.open, id)
			failed, _ := block["is_error"].(bool)
			s.toolCalls[i].Failed, s.toolCalls[i].Duration = failed, s.wp.Clock.Now().Sub(s.toolCalls[i].Started)
		}
	}
}

func (s *session) onResult(f frame) *verdict {
	s.addUsage(f["modelUsage"])
	if f["subtype"] == "error_max_budget_usd" {
		limit := "?"
		if s.spec.MaxCost != nil {
			limit = strconv.FormatFloat(*s.spec.MaxCost, 'f', -1, 64)
		}
		cost, _ := f["total_cost_usd"].(json.Number)
		spent, _ := cost.Float64()
		return &verdict{omprpc.StatusCostCap, fmt.Sprintf("spent $%.4f, over the --max-budget-usd cap of $%s", spent, limit), false}
	}
	if isError, _ := f["is_error"].(bool); isError || f["subtype"] != "success" {
		text := omprpc.Show(f["result"])
		if f["result"] == nil {
			text = omprpc.Show(f["errors"])
		}
		if s.rateError != "" || omprpc.RateLimited.MatchString(text) {
			return &verdict{omprpc.StatusRateLimited, strings.TrimSpace(s.rateError + " " + text), false}
		}
		return &verdict{omprpc.StatusError, "claude reported an error: " + text, false}
	}
	if s.nudged {
		detail := "no tool call after the follow-up prompt"
		if s.lastRejection != "" {
			detail += "; last rejection: " + s.lastRejection
		}
		return &verdict{omprpc.StatusNoCall, detail, false}
	}
	s.nudged = true
	s.sendUser(s.spec.Nudge, nil)
	return nil
}

func (s *session) onMCP(requestID any, request map[string]any) *verdict {
	message, _ := request["message"].(map[string]any)
	reply := frame{"jsonrpc": "2.0"}
	var v *verdict
	params, _ := message["params"].(map[string]any)
	switch message["method"] {
	case "initialize":
		reply["result"] = frame{"protocolVersion": params["protocolVersion"], "capabilities": frame{"tools": frame{}},
			"serverInfo": frame{"name": Server, "version": "1"}}
	case "tools/list":
		reply["result"] = frame{"tools": s.mcpTools}
	case "tools/call":
		var result frame
		result, v = s.onCall(params)
		reply["result"] = result
	default:
		if message["id"] != nil {
			reply["error"] = frame{"code": -32601, "message": "method not found"}
		} else {
			reply["result"] = frame{}
		}
	}
	if message["id"] != nil {
		reply["id"] = message["id"]
	}
	s.wp.Send(frame{"type": "control_response", "response": frame{"subtype": "success", "request_id": requestID,
		"response": frame{"mcp_response": reply}}})
	return v
}

func (s *session) onCall(params map[string]any) (frame, *verdict) {
	name, _ := params["name"].(string)
	name = strings.TrimPrefix(name, "mcp__"+Server+"__")
	arguments, _ := params["arguments"].(map[string]any)
	if arguments == nil {
		arguments = map[string]any{}
	}
	ok, message, final := s.spec.OnCall(name, arguments)
	s.calls = append(s.calls, omprpc.Call{Tool: name, Args: arguments, OK: ok, Message: message})
	s.closeToolCall(name, !ok)
	result := frame{"content": []any{frame{"type": "text", "text": message}}}
	if !ok {
		result["isError"] = true
	}
	switch {
	case ok && final:
		return result, &verdict{omprpc.StatusAccepted, message, true}
	case !ok && final:
		return result, &verdict{omprpc.StatusRejected, message, true}
	case !ok:
		s.rejections++
		s.lastRejection = message
		if s.rejections > s.spec.MaxRejections {
			return result, &verdict{omprpc.StatusRejected, message, true}
		}
	}
	return result, nil
}

func (s *session) closeToolCall(name string, failed bool) {
	latest, latestID := -1, ""
	for id, i := range s.open {
		if s.toolCalls[i].Name == name && i > latest {
			latest, latestID = i, id
		}
	}
	if latest < 0 {
		return
	}
	delete(s.open, latestID)
	s.toolCalls[latest].Failed, s.toolCalls[latest].Duration = failed, s.wp.Clock.Now().Sub(s.toolCalls[latest].Started)
}

func count(v any) int {
	n, _ := v.(json.Number)
	i, err := n.Int64()
	if err != nil || i < 0 {
		return 0
	}
	return int(i)
}

func (s *session) addUsage(v any) {
	models, _ := v.(map[string]any)
	if len(models) == 0 {
		return
	}
	var usage []omprpc.ModelUsage
	for _, name := range slices.Sorted(maps.Keys(models)) {
		m, _ := models[name].(map[string]any)
		cost, _ := m["costUSD"].(json.Number)
		usd, err := cost.Float64()
		if err != nil || usd < 0 {
			usd = 0
		}
		usage = append(usage, omprpc.ModelUsage{Model: name, Input: count(m["inputTokens"]), Output: count(m["outputTokens"]),
			CacheRead: count(m["cacheReadInputTokens"]), CacheWrite: count(m["cacheCreationInputTokens"]), CostUSD: usd})
	}
	s.usage = usage
}
