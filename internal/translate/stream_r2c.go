package translate

import (
	"strings"

	"providergateway/internal/registry"
)

// OpenAI Responses SSE -> OpenAI Chat SSE

type responsesToChatStream struct {
	m             *registry.Model
	clientModel   string
	id            string
	created       int64
	started       bool
	finished      bool
	hasTool       bool
	toolByOut     map[int64]int64
	nextTool      int64
	promptTok     int64
	completionTok int64
	cacheRead     int64
	reasoningTok  int64
}

func newResponsesToChatStream(m *registry.Model, clientModel string) *responsesToChatStream {
	return &responsesToChatStream{m: m, clientModel: clientModel, created: nowUnix(), toolByOut: map[int64]int64{}}
}

func (s *responsesToChatStream) chunk(delta map[string]any) OutEvent {
	if s.id == "" {
		s.id = genID("chatcmpl-")
	}
	return OutEvent{Data: map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.clientModel,
		"choices": []any{map[string]any{"index": 0, "delta": delta}},
	}}
}

func (s *responsesToChatStream) finalEvents(finish string) []OutEvent {
	usage := map[string]any{"prompt_tokens": s.promptTok, "completion_tokens": s.completionTok, "total_tokens": s.promptTok + s.completionTok}
	if s.cacheRead > 0 {
		usage["prompt_tokens_details"] = map[string]any{"cached_tokens": s.cacheRead}
	}
	if s.reasoningTok > 0 {
		usage["completion_tokens_details"] = map[string]any{"reasoning_tokens": s.reasoningTok}
	}
	return []OutEvent{
		{Data: map[string]any{"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.clientModel, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}, "usage": usage}},
		{Raw: "[DONE]"},
	}
}

func (s *responsesToChatStream) captureUsage(resp map[string]any) {
	p, c, cached, reasoning := usageNums(sgetMap(resp, "usage"))
	s.promptTok = p
	s.completionTok = c
	s.cacheRead = cached
	s.reasoningTok = reasoning
}

func (s *responsesToChatStream) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	if data == nil {
		return nil, nil
	}
	switch eventName {
	case "response.created", "response.in_progress", "response.queued":
		if resp := sgetMap(data, "response"); resp != nil {
			if id := sgetStr(resp, "id"); id != "" {
				s.id = id
			}
		}
		if s.started {
			return nil, nil
		}
		s.started = true
		return []OutEvent{s.chunk(map[string]any{"role": "assistant", "content": ""})}, nil
	case "response.output_item.added":
		item := sgetMap(data, "item")
		if item == nil || sgetStr(item, "type") != "function_call" {
			return nil, nil
		}
		s.hasTool = true
		oidx, _ := sgetNum(data, "output_index")
		ti := s.nextTool
		s.nextTool++
		s.toolByOut[oidx] = ti
		return []OutEvent{s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": ti, "id": sgetStr(item, "call_id"), "type": "function", "function": map[string]any{"name": sgetStr(item, "name"), "arguments": ""}}}})}, nil
	case "response.output_text.delta":
		return []OutEvent{s.chunk(map[string]any{"content": sgetStr(data, "delta")})}, nil
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta", "response.reasoning.delta":
		return []OutEvent{s.chunk(map[string]any{"reasoning_content": sgetStr(data, "delta")})}, nil
	case "response.function_call_arguments.delta":
		oidx, _ := sgetNum(data, "output_index")
		ti, ok := s.toolByOut[oidx]
		if !ok {
			ti = s.nextTool
			s.nextTool++
			s.toolByOut[oidx] = ti
			s.hasTool = true
		}
		return []OutEvent{s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": ti, "function": map[string]any{"arguments": sgetStr(data, "delta")}}}})}, nil
	case "response.completed":
		if resp := sgetMap(data, "response"); resp != nil {
			s.captureUsage(resp)
		}
		s.finished = true
		finish := "stop"
		if s.hasTool {
			finish = "tool_calls"
		}
		return s.finalEvents(finish), nil
	case "response.incomplete":
		if resp := sgetMap(data, "response"); resp != nil {
			s.captureUsage(resp)
		}
		s.finished = true
		return s.finalEvents("length"), nil
	case "response.failed", "response.error", "error":
		s.finished = true
		msg := "upstream stream failed"
		if resp := sgetMap(data, "response"); resp != nil {
			if e := sgetMap(resp, "error"); e != nil && sgetStr(e, "message") != "" {
				msg = sgetStr(e, "message")
			}
		}
		if sgetStr(data, "message") != "" {
			msg = sgetStr(data, "message")
		}
		return []OutEvent{{Data: map[string]any{"error": map[string]any{"message": msg, "type": "upstream_error"}}}, {Raw: "[DONE]"}}, nil
	}
	return nil, nil
}

func (s *responsesToChatStream) Finish() ([]OutEvent, error) {
	if s.finished {
		return nil, nil
	}
	s.finished = true
	if !s.started {
		return []OutEvent{{Raw: "[DONE]"}}, nil
	}
	finish := "stop"
	if s.hasTool {
		finish = "tool_calls"
	}
	return s.finalEvents(finish), nil
}

// ---- ChatCollector: 把强制流式的上游 chunks 聚合成完整的 chat.completion ----

type collectTool struct {
	id   string
	name string
	args strings.Builder
}

type ChatCollector struct {
	id        string
	created   int64
	content   strings.Builder
	reasoning strings.Builder
	tools     map[int64]*collectTool
	order     []int64
	finish    string
	sawFinish bool
	errMsg    string
	usage     map[string]any
}

func NewChatCollector() *ChatCollector {
	return &ChatCollector{created: nowUnix(), tools: map[int64]*collectTool{}, finish: "stop"}
}

func (c *ChatCollector) Push(data map[string]any) {
	if data == nil {
		return
	}
	if c.errMsg != "" {
		return
	}
	if msg := UpstreamErrorMessage(data); msg != "" {
		c.errMsg = msg
		return
	}
	if id := sgetStr(data, "id"); id != "" {
		c.id = id
	}
	if u := sgetMap(data, "usage"); u != nil {
		c.usage = u
	}
	choices := sgetArr(data, "choices")
	if len(choices) == 0 {
		return
	}
	choice := smap(choices[0])
	if choice == nil {
		return
	}
	if fr := sgetStr(choice, "finish_reason"); fr != "" {
		c.finish = fr
		c.sawFinish = true
	}
	delta := sgetMap(choice, "delta")
	if delta == nil {
		return
	}
	if s, ok := delta["content"].(string); ok {
		c.content.WriteString(s)
	}
	rc := sgetStr(delta, "reasoning_content")
	if rc == "" {
		rc = sgetStr(delta, "reasoning")
	}
	c.reasoning.WriteString(rc)
	for _, tv := range sgetArr(delta, "tool_calls") {
		tm := smap(tv)
		if tm == nil {
			continue
		}
		ci, hasIdx := sgetNum(tm, "index")
		if !hasIdx {
			ci = int64(len(c.order))
		}
		t := c.tools[ci]
		if t == nil {
			t = &collectTool{id: sgetStr(tm, "id")}
			c.tools[ci] = t
			c.order = append(c.order, ci)
		}
		if id := sgetStr(tm, "id"); id != "" {
			t.id = id
		}
		if fn := sgetMap(tm, "function"); fn != nil {
			if n := sgetStr(fn, "name"); n != "" {
				t.name = n
			}
			t.args.WriteString(sgetStr(fn, "arguments"))
		}
	}
}

// Error 返回上游流内错误文本；无错误时为空串。
func (c *ChatCollector) Error() string {
	return c.errMsg
}

// SawFinish 表示是否收到过 finish_reason，用于区分正常结束与截断。
func (c *ChatCollector) SawFinish() bool {
	return c.sawFinish
}

func (c *ChatCollector) Result(clientModel string) map[string]any {
	id := c.id
	if id == "" {
		id = genID("chatcmpl-")
	}
	msg := map[string]any{"role": "assistant", "content": c.content.String()}
	if c.reasoning.Len() > 0 {
		msg["reasoning_content"] = c.reasoning.String()
	}
	if len(c.order) > 0 {
		var toolCalls []any
		for _, ci := range c.order {
			t := c.tools[ci]
			toolCalls = append(toolCalls, map[string]any{"id": t.id, "type": "function", "function": map[string]any{"name": t.name, "arguments": t.args.String()}})
		}
		msg["tool_calls"] = toolCalls
		if c.content.Len() == 0 {
			msg["content"] = nil
		}
	}
	usage := c.usage
	if usage == nil {
		usage = map[string]any{"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
	}
	return map[string]any{
		"id": id, "object": "chat.completion", "created": c.created, "model": clientModel,
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": c.finish}},
		"usage":   usage,
	}
}
