package translate

import "providergateway/internal/registry"

// Anthropic SSE -> OpenAI Chat SSE

type anthropicToChatStream struct {
	m           *registry.Model
	clientModel string
	id          string
	created     int64
	started     bool
	finished    bool
	inputTok    int64
	outputTok   int64
	cacheRead   int64
	stopReason  string
	toolByBlock map[int64]int64
	nextTool    int64
}

func newAnthropicToChatStream(m *registry.Model, clientModel string) *anthropicToChatStream {
	return &anthropicToChatStream{m: m, clientModel: clientModel, created: nowUnix(), toolByBlock: map[int64]int64{}}
}

func (s *anthropicToChatStream) chunk(delta map[string]any) OutEvent {
	if s.id == "" {
		s.id = genID("chatcmpl-")
	}
	return OutEvent{Data: map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.clientModel,
		"choices": []any{map[string]any{"index": 0, "delta": delta}},
	}}
}

func (s *anthropicToChatStream) finalChunk() OutEvent {
	usage := map[string]any{"prompt_tokens": s.inputTok, "completion_tokens": s.outputTok, "total_tokens": s.inputTok + s.outputTok}
	if s.cacheRead > 0 {
		usage["prompt_tokens_details"] = map[string]any{"cached_tokens": s.cacheRead}
	}
	return OutEvent{Data: map[string]any{
		"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.clientModel,
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": anthropicStopToFinish(s.stopReason)}},
		"usage":   usage,
	}}
}

func (s *anthropicToChatStream) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	if data == nil {
		return nil, nil
	}
	switch eventName {
	case "message_start":
		msg := sgetMap(data, "message")
		if msg != nil {
			if id := sgetStr(msg, "id"); id != "" {
				s.id = id
			}
			p, c, cached, _ := usageNums(sgetMap(msg, "usage"))
			s.inputTok = p
			s.outputTok = c
			s.cacheRead = cached
		}
		s.started = true
		return []OutEvent{s.chunk(map[string]any{"role": "assistant", "content": ""})}, nil
	case "content_block_start":
		block := sgetMap(data, "content_block")
		if block == nil {
			return nil, nil
		}
		bidx, _ := sgetNum(data, "index")
		switch sgetStr(block, "type") {
		case "tool_use":
			ti := s.nextTool
			s.nextTool++
			s.toolByBlock[bidx] = ti
			return []OutEvent{s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": ti, "id": sgetStr(block, "id"), "type": "function", "function": map[string]any{"name": sgetStr(block, "name"), "arguments": ""}}}})}, nil
		case "thinking":
			if t := sgetStr(block, "thinking"); t != "" {
				return []OutEvent{s.chunk(map[string]any{"reasoning_content": t})}, nil
			}
		case "text":
			if t := sgetStr(block, "text"); t != "" {
				return []OutEvent{s.chunk(map[string]any{"content": t})}, nil
			}
		}
		return nil, nil
	case "content_block_delta":
		delta := sgetMap(data, "delta")
		if delta == nil {
			return nil, nil
		}
		bidx, _ := sgetNum(data, "index")
		switch sgetStr(delta, "type") {
		case "text_delta":
			return []OutEvent{s.chunk(map[string]any{"content": sgetStr(delta, "text")})}, nil
		case "thinking_delta":
			return []OutEvent{s.chunk(map[string]any{"reasoning_content": sgetStr(delta, "thinking")})}, nil
		case "input_json_delta":
			ti, ok := s.toolByBlock[bidx]
			if !ok {
				ti = s.nextTool
				s.nextTool++
				s.toolByBlock[bidx] = ti
			}
			return []OutEvent{s.chunk(map[string]any{"tool_calls": []any{map[string]any{"index": ti, "function": map[string]any{"arguments": sgetStr(delta, "partial_json")}}}})}, nil
		}
		return nil, nil
	case "message_delta":
		if d := sgetMap(data, "delta"); d != nil {
			if r := sgetStr(d, "stop_reason"); r != "" {
				s.stopReason = r
			}
		}
		if u := sgetMap(data, "usage"); u != nil {
			p, c, cached, _ := usageNums(u)
			if p > 0 {
				s.inputTok = p
			}
			if c > 0 {
				s.outputTok = c
			}
			if cached > 0 {
				s.cacheRead = cached
			}
		}
		return nil, nil
	case "message_stop":
		s.finished = true
		return []OutEvent{s.finalChunk(), {Raw: "[DONE]"}}, nil
	case "error":
		errObj := sgetMap(data, "error")
		msg := "upstream stream error"
		typ := "upstream_error"
		if errObj != nil {
			if sgetStr(errObj, "message") != "" {
				msg = sgetStr(errObj, "message")
			}
			if sgetStr(errObj, "type") != "" {
				typ = sgetStr(errObj, "type")
			}
		}
		return []OutEvent{{Data: map[string]any{"error": map[string]any{"message": msg, "type": typ}}}}, nil
	}
	return nil, nil
}

func (s *anthropicToChatStream) Finish() ([]OutEvent, error) {
	if s.finished {
		return nil, nil
	}
	s.finished = true
	if !s.started {
		return []OutEvent{{Raw: "[DONE]"}}, nil
	}
	return []OutEvent{s.finalChunk(), {Raw: "[DONE]"}}, nil
}
