package omprpc

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const extensionErrorTag = "; extension_error: "

var cancelMethods = []string{"select", "confirm", "input", "editor", "ask"}

type frame = map[string]any

type verdict struct {
	status, detail string
	abort          bool
}

type session struct {
	spec          Spec
	wp            *WorkerProcess
	hostTools     []map[string]any
	nudge         string
	stage         string
	promptID      string
	nudged        bool
	turns         int
	rejections    int
	lastRejection string
	calls         []Call
	extErrors     []string
	systemPrompt  []any
	tools         []string
	retrying      bool
	rateError     string
	spent         float64
	usage         []ModelUsage
	toolCalls     []ToolCall
	toolIndex     map[string]int
	// startup is the worker's silence limit until its first line arrives.
	startup <-chan time.Time
}

// RunWorker runs one worker session and returns how it ended; it never fails for model
// behaviour. A transcript or process that cannot be opened ends it as "error".
func RunWorker(spec Spec) Outcome {
	if err := CheckImages(spec.Images); err != nil {
		return Outcome{Status: StatusError, Detail: err.Error(), Calls: []Call{}, ToolCalls: []ToolCall{}}
	}
	if spec.Nudge == "" {
		spec.Nudge = DefaultNudge
	}
	hostTools := make([]map[string]any, len(spec.HostTools))
	for i, tool := range spec.HostTools {
		hostTools[i] = map[string]any{}
		maps.Copy(hostTools[i], tool)
		hostTools[i]["loadMode"] = "essential"
	}
	if _, err := store.Canonical(hostTools); err != nil {
		return Outcome{Status: StatusError, Detail: "host tools are not JSON: " + err.Error(), Calls: []Call{}, ToolCalls: []ToolCall{}}
	}
	wp, err := StartWorkerProcess(spec, "omp")
	if err != nil {
		return Outcome{Status: StatusError, Detail: err.Error(), Calls: []Call{}, ToolCalls: []ToolCall{}}
	}
	defer wp.Close()
	wp.Note("Starting %s...", wp.Label)

	s := &session{
		spec: spec, wp: wp, hostTools: hostTools, nudge: spec.Nudge, stage: "starting",
		calls: []Call{}, toolCalls: []ToolCall{}, toolIndex: map[string]int{}, startup: wp.Startup,
	}
	return s.run()
}

func (s *session) sendPrompt(id, message string) {
	s.promptID = id
	f := frame{"id": id, "type": "prompt", "message": message}
	if id == "p1" && len(s.spec.Images) > 0 {
		imgs := make([]map[string]any, 0, len(s.spec.Images))
		for _, img := range s.spec.Images {
			imgs = append(imgs, map[string]any{
				"type":     "image",
				"data":     base64.StdEncoding.EncodeToString(img.Data),
				"mimeType": img.MIMEType,
			})
		}
		f["images"] = imgs
	}
	s.wp.Send(f)
}

func (s *session) outcome(status, detail string) Outcome {
	if len(s.extErrors) > 0 {
		detail += extensionErrorTag + strings.Join(s.extErrors, "; ")
	}
	return Outcome{Status: status, Detail: detail, Turns: s.turns, Calls: s.calls,
		SystemPrompt: s.systemPrompt, Tools: s.tools, Usage: s.usage, ToolCalls: s.toolCalls}
}

type readState int

const (
	gotFrame readState = iota
	endOfOutput
	pastDeadline
	silentStart
)

func (s *session) readFrame() (frame, readState) {
	for {
		var line string
		select {
		case l, ok := <-s.wp.Lines:
			if !ok {
				return nil, endOfOutput
			}
			line = l
		case <-s.wp.Timeout:
			return nil, pastDeadline
		case <-s.startup:
			return nil, silentStart
		}
		s.startup = nil
		if v, ok := s.wp.RecordOut(line); ok {
			if f, isObject := v.(map[string]any); isObject {
				return f, gotFrame
			}
		}
	}
}

func (s *session) conclude(v verdict) Outcome {
	if v.abort {
		s.wp.Send(frame{"id": "a1", "type": "abort"})
	}
	s.wp.CloseStdin()
	s.wp.DrainLines(DrainGrace, nil)
	return s.outcome(v.status, v.detail)
}

func (s *session) timedOut() Outcome {
	s.wp.Proc.Kill()
	s.wp.CloseStdin()
	s.wp.DrainLines(DrainGrace, nil)
	if s.retrying || s.rateError != "" {
		return s.rateLimitedOutcome()
	}
	seconds := strconv.FormatFloat(s.spec.Timeout.Seconds(), 'f', -1, 64)
	return s.outcome(StatusTimeout, "no outcome within "+seconds+"s")
}

func (s *session) rateLimitedOutcome() Outcome {
	detail := s.rateError
	if detail == "" {
		detail = "omp was still retrying a refused request"
	}
	return s.outcome(StatusRateLimited, detail)
}

func (s *session) died() Outcome {
	code := s.wp.WaitExit(KillGrace)
	tail := s.wp.WaitStderr(KillGrace)
	if s.rateError != "" {
		return s.rateLimitedOutcome()
	}
	if RateLimited.MatchString(tail) {
		return s.outcome(StatusRateLimited, tail)
	}
	detail := fmt.Sprintf("omp exited with code %d before a tool call was accepted", code)
	if tail != "" {
		detail += ": " + tail
	}
	return s.outcome(StatusError, detail)
}

func (s *session) run() Outcome {
	for {
		f, state := s.readFrame()
		switch state {
		case pastDeadline:
			return s.timedOut()
		case silentStart:
			return s.outcome(StatusError, s.wp.StopSilent())
		case endOfOutput:
			return s.died()
		}
		if v := s.onFrame(f); v != nil {
			return s.conclude(*v)
		}
	}
}

func (s *session) noteAssistantStop(f frame) {
	var messages []any
	if f["type"] == "agent_end" {
		messages, _ = f["messages"].([]any)
	} else {
		messages = []any{f["message"]}
	}
	for _, m := range messages {
		message, ok := m.(map[string]any)
		if !ok || message["role"] != "assistant" {
			continue
		}
		var text string
		if v := message["errorMessage"]; v != nil {
			text = Show(v)
		}
		if message["stopReason"] == "error" && RateLimited.MatchString(text) {
			s.rateError = text
		} else {
			s.rateError = ""
		}
	}
}

func (s *session) onFrame(f frame) *verdict {
	kind, _ := f["type"].(string)
	switch kind {
	case "ready":
		if s.stage == "starting" {
			s.wp.Note("%s is ready", s.wp.Label)
			s.stage = "tools"
			s.wp.Send(frame{"id": "h1", "type": "set_host_tools", "tools": s.hostTools})
		}
	case "response":
		return s.onResponse(f)
	case "turn_end":
		s.noteAssistantStop(f)
		s.turns++
		if s.spec.MaxTurns > 0 && s.turns > s.spec.MaxTurns {
			return &verdict{StatusTurnCap, fmt.Sprintf("more than %d turns without an accepted call", s.spec.MaxTurns), true}
		}
	case "message_end":
		s.noteAssistantStop(f)
		if message, _ := f["message"].(map[string]any); message["role"] == "assistant" {
			s.addUsage(message["model"], message["usage"])
		}
		return s.spend(messageCost(f["message"]))
	case "agent_end":
		s.noteAssistantStop(f)
	case "cache_warming_end":
		s.addUsage(f["model"], f["usage"])
		return s.spend(usageCost(f["usage"]))
	case "auto_retry_start":
		s.retrying = true
		s.wp.Note("omp: a model request failed; retrying")
	case "auto_retry_end":
		s.retrying = false
		if success, ok := f["success"].(bool); ok && !success {
			reason := "no reason given"
			if final := f["finalError"]; final != nil && final != "" {
				reason = Show(final)
			}
			return &verdict{StatusRateLimited, "omp gave up retrying: " + reason, true}
		}
		s.rateError = ""
	case "tool_execution_start":
		name, _ := f["toolName"].(string)
		s.wp.Note("omp: running %s", name)
		s.startTool(f["toolCallId"], name)
	case "tool_execution_end":
		if i, ok := s.toolIndex[Show(f["toolCallId"])]; ok {
			call := &s.toolCalls[i]
			call.Duration = s.wp.Clock.Now().Sub(call.Started)
			call.Failed, _ = f["isError"].(bool)
		}
	case "host_tool_call":
		return s.onHostToolCall(f)
	case "prompt_result":
		if f["id"] == s.promptID {
			return s.onPromptResult(f)
		}
	case "extension_ui_request":
		if method, _ := f["method"].(string); slices.Contains(cancelMethods, method) {
			s.wp.Send(frame{"type": "extension_ui_response", "id": f["id"], "cancelled": true})
		}
	case "extension_error":
		s.extErrors = append(s.extErrors, fmt.Sprintf("%s in %s: %s",
			orQuestion(f["event"]), orQuestion(f["extensionPath"]), orQuestion(f["error"])))
	}
	return nil
}

func orQuestion(v any) string {
	if v == nil {
		return "?"
	}
	return Show(v)
}

func (s *session) spend(cost float64) *verdict {
	s.spent += cost
	if s.spec.MaxCost == nil || s.spent <= *s.spec.MaxCost {
		return nil
	}
	return &verdict{StatusCostCap, fmt.Sprintf("spent $%.4f, over the --omp-max-cost cap of $%s", s.spent,
		strconv.FormatFloat(*s.spec.MaxCost, 'f', -1, 64)), true}
}

func messageCost(v any) float64 {
	message, _ := v.(map[string]any)
	if message["role"] != "assistant" {
		return 0
	}
	return usageCost(message["usage"])
}

func usageCost(v any) float64 {
	usage, _ := v.(map[string]any)
	cost, _ := usage["cost"].(map[string]any)
	total, _ := cost["total"].(json.Number)
	f, err := total.Float64()
	if err != nil || f < 0 {
		return 0
	}
	return f
}

func count(v any) int {
	n, ok := v.(json.Number)
	if !ok {
		return 0
	}
	if i, err := n.Int64(); err == nil {
		return int(max(i, 0))
	}
	f, err := n.Float64()
	if err != nil || f < 0 {
		return 0
	}
	return int(f)
}

func (s *session) addUsage(modelName, usage any) {
	name, _ := modelName.(string)
	u, _ := usage.(map[string]any)
	if name == "" || u == nil {
		return
	}
	orchestration, _ := u["orchestration"].(map[string]any)
	call := ModelUsage{
		Model:      name,
		Input:      count(u["input"]) + count(orchestration["input"]),
		Output:     count(u["output"]) + count(orchestration["output"]),
		CacheRead:  count(u["cacheRead"]) + count(orchestration["cacheRead"]),
		CacheWrite: count(u["cacheWrite"]),
		Reasoning:  count(u["reasoningTokens"]),
		CostUSD:    usageCost(u),
	}
	if call.Input+call.Output+call.CacheRead+call.CacheWrite == 0 && call.CostUSD == 0 {
		return
	}
	i := slices.IndexFunc(s.usage, func(m ModelUsage) bool { return m.Model == name })
	if i < 0 {
		s.usage = append(s.usage, ModelUsage{Model: name})
		i = len(s.usage) - 1
	}
	total := &s.usage[i]
	total.Input += call.Input
	total.Output += call.Output
	total.CacheRead += call.CacheRead
	total.CacheWrite += call.CacheWrite
	total.Reasoning += call.Reasoning
	total.CostUSD += call.CostUSD
}

func (s *session) onResponse(f frame) *verdict {
	id, _ := f["id"].(string)
	if id == "" || (id != "h1" && id != "g1" && id != s.promptID) {
		return nil
	}
	if success, ok := f["success"].(bool); ok && !success {
		command := f["command"]
		if command == nil {
			command = id
		}
		return &verdict{StatusError, fmt.Sprintf("omp rejected %s: %s", Show(command), Show(f["error"])), false}
	}
	switch id {
	case "h1":
		s.stage = "state"
		s.wp.Send(frame{"id": "g1", "type": "get_state"})
	case "g1":
		data, _ := f["data"].(map[string]any)
		s.systemPrompt, _ = data["systemPrompt"].([]any)
		s.tools = []string{}
		dump, _ := data["dumpTools"].([]any)
		for _, t := range dump {
			tool, _ := t.(map[string]any)
			name, _ := tool["name"].(string)
			s.tools = append(s.tools, name)
		}
		if len(s.spec.Images) > 0 {
			if reason := checkModelImages(data["model"]); reason != "" {
				return &verdict{StatusError, reason, false}
			}
		}
		s.stage = "prompting"
		s.sendPrompt("p1", s.spec.Prompt)
	}
	return nil
}

func checkModelImages(raw any) string {
	model, ok := raw.(map[string]any)
	if !ok || model == nil {
		return ""
	}
	name := modelLabel(model)
	if compat, _ := model["compat"].(map[string]any); compat != nil {
		if strip, _ := compat["stripImageInput"].(bool); strip {
			return fmt.Sprintf("model %s does not accept image input (stripImageInput is enabled)", name)
		}
	}
	if inputs, ok := model["input"].([]any); ok {
		for _, v := range inputs {
			if s, _ := v.(string); s == "image" {
				return ""
			}
		}
		return fmt.Sprintf("model %s does not support image input; switch to a vision-capable model", name)
	}
	return ""
}

func modelLabel(model map[string]any) string {
	id, _ := model["id"].(string)
	provider, _ := model["provider"].(string)
	if provider != "" && id != "" {
		return provider + "/" + id
	}
	if id != "" {
		return id
	}
	return "configured model"
}

func (s *session) startTool(id any, name string) *ToolCall {
	key := Show(id)
	if i, seen := s.toolIndex[key]; seen && id != nil {
		return &s.toolCalls[i]
	}
	if id != nil {
		s.toolIndex[key] = len(s.toolCalls)
	}
	s.toolCalls = append(s.toolCalls, ToolCall{Name: name, Started: s.wp.Clock.Now()})
	return &s.toolCalls[len(s.toolCalls)-1]
}

func (s *session) onHostToolCall(f frame) *verdict {
	name, _ := f["toolName"].(string)
	arguments, _ := f["arguments"].(map[string]any)
	if arguments == nil {
		arguments = map[string]any{}
	}
	tool := s.startTool(f["toolCallId"], name)
	ok, message, final := s.spec.OnCall(name, arguments)
	tool.Duration, tool.Failed = s.wp.Clock.Now().Sub(tool.Started), !ok
	s.calls = append(s.calls, Call{Tool: name, Args: arguments, OK: ok, Message: message})
	reply := frame{"type": "host_tool_result", "id": f["id"],
		"result": frame{"content": []any{frame{"type": "text", "text": message}}}}
	if !ok {
		reply["isError"] = true
	}
	s.wp.Send(reply)
	switch {
	case ok && final:
		return &verdict{StatusAccepted, message, true}
	case !ok && final:
		return &verdict{StatusRejected, message, true}
	case !ok:
		s.rejections++
		s.lastRejection = message
		if s.rejections > s.spec.MaxRejections {
			return &verdict{StatusRejected, message, true}
		}
	}
	return nil
}

func (s *session) onPromptResult(f frame) *verdict {
	if f["status"] == "error" {
		failure := f["error"]
		if object, ok := failure.(map[string]any); ok {
			failure = object["message"]
		}
		message := "omp reported an error"
		if failure != nil && failure != "" {
			message = Show(failure)
		}
		if RateLimited.MatchString(message) {
			return &verdict{StatusRateLimited, message, false}
		}
		return &verdict{StatusError, message, false}
	}
	if s.rateError != "" && !s.retrying {
		return &verdict{StatusRateLimited, s.rateError, false}
	}
	if s.nudged {
		detail := "no tool call after the follow-up prompt"
		if s.lastRejection != "" {
			detail += "; last rejection: " + s.lastRejection
		}
		return &verdict{StatusNoCall, detail, false}
	}
	s.nudged = true
	s.sendPrompt("p2", s.nudge)
	return nil
}
