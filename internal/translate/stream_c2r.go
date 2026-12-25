package translate

import (
	"strings"

	"providergateway/internal/registry"
)

// OpenAI Chat SSE -> OpenAI Responses SSE

type c2rTool struct {
	chatIdx int64
	outIdx  int64
	id      string
	callID  string
	name    string
	args    strings.Builder
}

type c2rItem struct {
	kind   string
	outIdx int64
	id     string
	tool   *c2rTool
	text   strings.Builder
}

type chatToResponsesStream struct {
	m             *registry.Model
	clientModel   string
	respID        string
	created       int64
	started       bool
	finished      bool
	nextOut       int64
	items         []*c2rItem
	reasoning     *c2rItem
	message       *c2rItem
	messageText   strings.Builder
	tools         map[int64]*c2rTool
	finishReason  string
	promptTok     int64
	completionTok int64
	cacheRead     int64
	reasoningTok  int64
}

func newChatToResponsesStream(m *registry.Model, clientModel string) *chatToResponsesStream {
	return &chatToResponsesStream{m: m, clientModel: clientModel, respID: genID("resp_"), created: nowUnix(), tools: map[int64]*c2rTool{}}
}

func (s *chatToResponsesStream) baseResponse(status string, output []any, usage map[string]any) map[string]any {
	r := map[string]any{"id": s.respID, "object": "response", "created_at": s.created, "status": status, "model": s.clientModel, "output": output, "parallel_tool_calls": true}
	if usage != nil {
		r["usage"] = usage
	}
	return r
}

func (s *chatToResponsesStream) usageMap() map[string]any {
	u := map[string]any{"input_tokens": s.promptTok, "output_tokens": s.completionTok, "total_tokens": s.promptTok + s.completionTok}
	if s.cacheRead > 0 || s.reasoningTok > 0 {
		u["input_tokens_details"] = map[string]any{"cached_tokens": s.cacheRead}
		u["output_tokens_details"] = map[string]any{"reasoning_tokens": s.reasoningTok}
	}
	return u
}

func (s *chatToResponsesStream) ensureStarted() []OutEvent {
	if s.started {
		return nil
	}
	s.started = true
	return []OutEvent{{Name: "response.created", Data: map[string]any{"type": "response.created", "response": s.baseResponse("in_progress", []any{}, nil)}}}
}

func (s *chatToResponsesStream) closeReasoning() []OutEvent {
	if s.reasoning == nil {
		return nil
	}
	it := s.reasoning
	s.reasoning = nil
	text := it.text.String()
	part := map[string]any{"type": "summary_text", "text": text}
	content := map[string]any{"type": "reasoning_text", "text": text}
	item := map[string]any{"type": "reasoning", "id": it.id, "summary": []any{part}, "content": []any{content}}
	return []OutEvent{
		{Name: "response.reasoning_summary_text.done", Data: map[string]any{"type": "response.reasoning_summary_text.done", "item_id": it.id, "output_index": it.outIdx, "summary_index": 0, "text": text}},
		{Name: "response.reasoning_summary_part.done", Data: map[string]any{"type": "response.reasoning_summary_part.done", "item_id": it.id, "output_index": it.outIdx, "summary_index": 0, "part": part}},
		{Name: "response.output_item.done", Data: map[string]any{"type": "response.output_item.done", "output_index": it.outIdx, "item": item}},
	}
}

func (s *chatToResponsesStream) closeMessage() []OutEvent {
	if s.message == nil {
		return nil
	}
	it := s.message
	s.message = nil
	text := s.messageText.String()
	part := map[string]any{"type": "output_text", "text": text, "annotations": []any{}}
	item := map[string]any{"type": "message", "id": it.id, "status": "completed", "role": "assistant", "content": []any{part}}
	return []OutEvent{
		{Name: "response.output_text.done", Data: map[string]any{"type": "response.output_text.done", "item_id": it.id, "output_index": it.outIdx, "content_index": 0, "text": text}},
		{Name: "response.content_part.done", Data: map[string]any{"type": "response.content_part.done", "item_id": it.id, "output_index": it.outIdx, "content_index": 0, "part": part}},
		{Name: "response.output_item.done", Data: map[string]any{"type": "response.output_item.done", "output_index": it.outIdx, "item": item}},
	}
}

func (s *chatToResponsesStream) closeTool(t *c2rTool) []OutEvent {
	item := map[string]any{"type": "function_call", "id": t.id, "call_id": t.callID, "name": t.name, "arguments": t.args.String(), "status": "completed"}
	return []OutEvent{
		{Name: "response.function_call_arguments.done", Data: map[string]any{"type": "response.function_call_arguments.done", "item_id": t.id, "output_index": t.outIdx, "arguments": t.args.String()}},
		{Name: "response.output_item.done", Data: map[string]any{"type": "response.output_item.done", "output_index": t.outIdx, "item": item}},
	}
}

func (s *chatToResponsesStream) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	if data == nil {
		return nil, nil
	}
	var out []OutEvent
	out = append(out, s.ensureStarted()...)
	if u := sgetMap(data, "usage"); u != nil {
		p, c, cached, reasoning := usageNums(u)
		s.promptTok = p
		s.completionTok = c
		s.cacheRead = cached
		s.reasoningTok = reasoning
	}
	choices := sgetArr(data, "choices")
	if len(choices) == 0 {
		return out, nil
	}
	choice := smap(choices[0])
	if choice == nil {
		return out, nil
	}
	delta := sgetMap(choice, "delta")
	if delta == nil {
		delta = map[string]any{}
	}
	reasoning := sgetStr(delta, "reasoning_content")
	if reasoning == "" {
		reasoning = sgetStr(delta, "reasoning")
	}
	if reasoning != "" {
		if s.reasoning == nil {
			out = append(out, s.closeMessage()...)
			it := &c2rItem{kind: "reasoning", outIdx: s.nextOut, id: genID("rs_")}
			s.nextOut++
			s.reasoning = it
			s.items = append(s.items, it)
			item := map[string]any{"type": "reasoning", "id": it.id, "summary": []any{}, "content": []any{}}
			out = append(out, OutEvent{Name: "response.output_item.added", Data: map[string]any{"type": "response.output_item.added", "output_index": it.outIdx, "item": item}})
			part := map[string]any{"type": "summary_text", "text": ""}
			out = append(out, OutEvent{Name: "response.reasoning_summary_part.added", Data: map[string]any{"type": "response.reasoning_summary_part.added", "item_id": it.id, "output_index": it.outIdx, "summary_index": 0, "part": part}})
		}
		s.reasoning.text.WriteString(reasoning)
		out = append(out, OutEvent{Name: "response.reasoning_summary_text.delta", Data: map[string]any{"type": "response.reasoning_summary_text.delta", "item_id": s.reasoning.id, "output_index": s.reasoning.outIdx, "summary_index": 0, "delta": reasoning}})
		out = append(out, OutEvent{Name: "response.reasoning_text.delta", Data: map[string]any{"type": "response.reasoning_text.delta", "item_id": s.reasoning.id, "output_index": s.reasoning.outIdx, "content_index": 0, "delta": reasoning}})
	}
	if content, ok := delta["content"].(string); ok && content != "" {
		if s.message == nil {
			out = append(out, s.closeReasoning()...)
			it := &c2rItem{kind: "message", outIdx: s.nextOut, id: genID("msg_")}
			s.nextOut++
			s.message = it
			s.items = append(s.items, it)
			item := map[string]any{"type": "message", "id": it.id, "status": "in_progress", "role": "assistant", "content": []any{}}
			out = append(out, OutEvent{Name: "response.output_item.added", Data: map[string]any{"type": "response.output_item.added", "output_index": it.outIdx, "item": item}})
			part := map[string]any{"type": "output_text", "text": "", "annotations": []any{}}
			out = append(out, OutEvent{Name: "response.content_part.added", Data: map[string]any{"type": "response.content_part.added", "item_id": it.id, "output_index": it.outIdx, "content_index": 0, "part": part}})
		}
		s.messageText.WriteString(content)
		out = append(out, OutEvent{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "item_id": s.message.id, "output_index": s.message.outIdx, "content_index": 0, "delta": content}})
	}
	for _, tv := range sgetArr(delta, "tool_calls") {
		tm := smap(tv)
		if tm == nil {
			continue
		}
		ci, hasIdx := sgetNum(tm, "index")
		if !hasIdx {
			ci = 0
		}
		fn := sgetMap(tm, "function")
		name, args := "", ""
		if fn != nil {
			name = sgetStr(fn, "name")
			args = sgetStr(fn, "arguments")
		}
		t := s.tools[ci]
		if t == nil {
			out = append(out, s.closeReasoning()...)
			out = append(out, s.closeMessage()...)
			t = &c2rTool{chatIdx: ci, outIdx: s.nextOut, id: genID("fc_"), callID: sgetStr(tm, "id"), name: name}
			s.nextOut++
			s.tools[ci] = t
			s.items = append(s.items, &c2rItem{kind: "tool", outIdx: t.outIdx, id: t.id, tool: t})
			item := map[string]any{"type": "function_call", "id": t.id, "call_id": t.callID, "name": t.name, "arguments": "", "status": "in_progress"}
			out = append(out, OutEvent{Name: "response.output_item.added", Data: map[string]any{"type": "response.output_item.added", "output_index": t.outIdx, "item": item}})
		}
		if name != "" && t.name == "" {
			t.name = name
		}
		if args != "" {
			t.args.WriteString(args)
			out = append(out, OutEvent{Name: "response.function_call_arguments.delta", Data: map[string]any{"type": "response.function_call_arguments.delta", "item_id": t.id, "output_index": t.outIdx, "delta": args}})
		}
	}
	if fr := sgetStr(choice, "finish_reason"); fr != "" {
		s.finishReason = fr
	}
	return out, nil
}

func (s *chatToResponsesStream) finalOutput() []any {
	var out []any
	for _, it := range s.items {
		switch it.kind {
		case "reasoning":
			text := it.text.String()
			out = append(out, map[string]any{
				"type":    "reasoning",
				"id":      it.id,
				"summary": []any{map[string]any{"type": "summary_text", "text": text}},
				"content": []any{map[string]any{"type": "reasoning_text", "text": text}},
			})
		case "message":
			out = append(out, map[string]any{"type": "message", "id": it.id, "status": "completed", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": s.messageText.String(), "annotations": []any{}}}})
		case "tool":
			out = append(out, map[string]any{"type": "function_call", "id": it.tool.id, "call_id": it.tool.callID, "name": it.tool.name, "arguments": it.tool.args.String(), "status": "completed"})
		}
	}
	if out == nil {
		out = []any{}
	}
	return out
}

func (s *chatToResponsesStream) Finish() ([]OutEvent, error) {
	if s.finished {
		return nil, nil
	}
	s.finished = true
	var out []OutEvent
	out = append(out, s.ensureStarted()...)
	out = append(out, s.closeReasoning()...)
	out = append(out, s.closeMessage()...)
	for _, it := range s.items {
		if it.kind == "tool" {
			out = append(out, s.closeTool(it.tool)...)
		}
	}
	status := "completed"
	eventName := "response.completed"
	resp := s.baseResponse(status, s.finalOutput(), s.usageMap())
	if s.finishReason == "length" {
		status = "incomplete"
		eventName = "response.incomplete"
		resp = s.baseResponse(status, s.finalOutput(), s.usageMap())
		resp["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
	}
	out = append(out, OutEvent{Name: eventName, Data: map[string]any{"type": eventName, "response": resp}})
	return out, nil
}
