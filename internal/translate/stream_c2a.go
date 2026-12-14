package translate

import "providergateway/internal/registry"

// OpenAI Chat SSE -> Anthropic SSE

type chatToAnthropicStream struct {
	m             *registry.Model
	clientModel   string
	id            string
	started       bool
	finished      bool
	nextBlock     int64
	openKind      string
	openIndex     int64
	openToolChat  int64
	toolByChatIdx map[int64]int64
	finishReason  string
	promptTok     int64
	completionTok int64
	cacheRead     int64
}

func newChatToAnthropicStream(m *registry.Model, clientModel string) *chatToAnthropicStream {
	return &chatToAnthropicStream{m: m, clientModel: clientModel, openToolChat: -1, toolByChatIdx: map[int64]int64{}}
}

func (s *chatToAnthropicStream) ensureStarted() []OutEvent {
	if s.started {
		return nil
	}
	s.started = true
	if s.id == "" {
		s.id = genID("msg_")
	}
	msg := map[string]any{"id": s.id, "type": "message", "role": "assistant", "model": s.clientModel, "content": []any{}, "stop_reason": nil, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0}}
	return []OutEvent{{Name: "message_start", Data: map[string]any{"type": "message_start", "message": msg}}}
}

func (s *chatToAnthropicStream) closeOpen() []OutEvent {
	if s.openKind == "" {
		return nil
	}
	idx := s.openIndex
	s.openKind = ""
	s.openToolChat = -1
	return []OutEvent{{Name: "content_block_stop", Data: map[string]any{"type": "content_block_stop", "index": idx}}}
}

func (s *chatToAnthropicStream) openBlock(kind string, block map[string]any) []OutEvent {
	var out []OutEvent
	out = append(out, s.ensureStarted()...)
	out = append(out, s.closeOpen()...)
	idx := s.nextBlock
	s.nextBlock++
	s.openKind = kind
	s.openIndex = idx
	out = append(out, OutEvent{Name: "content_block_start", Data: map[string]any{"type": "content_block_start", "index": idx, "content_block": block}})
	return out
}

func (s *chatToAnthropicStream) deltaEvent(delta map[string]any) OutEvent {
	return OutEvent{Name: "content_block_delta", Data: map[string]any{"type": "content_block_delta", "index": s.openIndex, "delta": delta}}
}

func (s *chatToAnthropicStream) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	if data == nil {
		return nil, nil
	}
	var out []OutEvent
	if u := sgetMap(data, "usage"); u != nil {
		p, c, cached, _ := usageNums(u)
		s.promptTok = p
		s.completionTok = c
		s.cacheRead = cached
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
		if s.openKind != "thinking" {
			out = append(out, s.openBlock("thinking", map[string]any{"type": "thinking", "thinking": "", "signature": ""})...)
		}
		out = append(out, s.deltaEvent(map[string]any{"type": "thinking_delta", "thinking": reasoning}))
	}
	if content, ok := delta["content"].(string); ok && content != "" {
		if s.openKind != "text" {
			out = append(out, s.openBlock("text", map[string]any{"type": "text", "text": ""})...)
		}
		out = append(out, s.deltaEvent(map[string]any{"type": "text_delta", "text": content}))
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
		if s.openKind != "tool" || s.openToolChat != ci {
			if bi, exists := s.toolByChatIdx[ci]; exists {
				out = append(out, s.closeOpen()...)
				s.openKind = "tool"
				s.openIndex = bi
				s.openToolChat = ci
			} else {
				block := map[string]any{"type": "tool_use", "id": sgetStr(tm, "id"), "name": name, "input": map[string]any{}}
				out = append(out, s.openBlock("tool", block)...)
				s.toolByChatIdx[ci] = s.openIndex
				s.openToolChat = ci
			}
		}
		if args != "" {
			out = append(out, s.deltaEvent(map[string]any{"type": "input_json_delta", "partial_json": args}))
		}
	}
	if fr := sgetStr(choice, "finish_reason"); fr != "" {
		s.finishReason = fr
		out = append(out, s.closeOpen()...)
	}
	return out, nil
}

func (s *chatToAnthropicStream) Finish() ([]OutEvent, error) {
	if s.finished {
		return nil, nil
	}
	s.finished = true
	var out []OutEvent
	out = append(out, s.ensureStarted()...)
	out = append(out, s.closeOpen()...)
	usage := map[string]any{"input_tokens": s.promptTok, "output_tokens": s.completionTok}
	if s.cacheRead > 0 {
		usage["cache_read_input_tokens"] = s.cacheRead
	}
	out = append(out, OutEvent{Name: "message_delta", Data: map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": finishToAnthropicStop(s.finishReason)}, "usage": usage}})
	out = append(out, OutEvent{Name: "message_stop", Data: map[string]any{"type": "message_stop"}})
	return out, nil
}
