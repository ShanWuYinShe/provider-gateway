package translate

import (
	"strings"

	"providergateway/internal/registry"
)

func anthropicImageToChatPart(block map[string]any) map[string]any {
	src := sgetMap(block, "source")
	url := ""
	if src != nil {
		if sgetStr(src, "type") == "base64" {
			media := sgetStr(src, "media_type")
			if media == "" {
				media = "image/png"
			}
			url = "data:" + media + ";base64," + sgetStr(src, "data")
		} else {
			url = sgetStr(src, "url")
		}
	}
	return map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}}
}

func anthropicBlocksToChatParts(blocks []any) any {
	var parts []any
	allText := true
	var text strings.Builder
	for _, bv := range blocks {
		bm := smap(bv)
		if bm == nil {
			continue
		}
		switch sgetStr(bm, "type") {
		case "text":
			parts = append(parts, map[string]any{"type": "text", "text": sgetStr(bm, "text")})
			text.WriteString(sgetStr(bm, "text"))
		case "image":
			allText = false
			parts = append(parts, anthropicImageToChatPart(bm))
		}
	}
	if allText {
		return text.String()
	}
	return parts
}

func anthropicToChat(req map[string]any, m *registry.Model) (map[string]any, error) {
	out := map[string]any{}
	var messages []any
	sysText := ""
	switch s := req["system"].(type) {
	case string:
		sysText = s
	case []any:
		sysText = textOfContent(s)
	}
	if sysText != "" {
		messages = append(messages, map[string]any{"role": "system", "content": sysText})
	}
	for _, mv := range sgetArr(req, "messages") {
		mm := smap(mv)
		if mm == nil {
			continue
		}
		role := sgetStr(mm, "role")
		blocks := sgetArr(mm, "content")
		if blocks == nil && mm["content"] != nil {
			blocks = []any{map[string]any{"type": "text", "text": textOfContent(mm["content"])}}
		}
		if role == "system" {
			messages = append(messages, map[string]any{"role": "system", "content": textOfContent(mm["content"])})
			continue
		}
		if role == "assistant" {
			var textB strings.Builder
			var thinkB strings.Builder
			var toolCalls []any
			for _, bv := range blocks {
				bm := smap(bv)
				if bm == nil {
					continue
				}
				switch sgetStr(bm, "type") {
				case "text":
					textB.WriteString(sgetStr(bm, "text"))
				case "thinking":
					thinkB.WriteString(sgetStr(bm, "thinking"))
				case "tool_use":
					toolCalls = append(toolCalls, map[string]any{"id": sgetStr(bm, "id"), "type": "function", "function": map[string]any{"name": sgetStr(bm, "name"), "arguments": marshalArgs(bm["input"])}})
				}
			}
			msg := map[string]any{"role": "assistant", "content": textB.String(), "reasoning_content": thinkB.String()}
			if len(toolCalls) > 0 {
				msg["tool_calls"] = toolCalls
			}
			messages = append(messages, msg)
			continue
		}
		var toolMsgs []any
		var userBlocks []any
		for _, bv := range blocks {
			bm := smap(bv)
			if bm == nil {
				continue
			}
			if sgetStr(bm, "type") == "tool_result" {
				content := bm["content"]
				var outContent any
				if sarr(content) != nil {
					outContent = anthropicBlocksToChatParts(sarr(content))
				} else {
					outContent = textOfContent(content)
				}
				toolMsgs = append(toolMsgs, map[string]any{"role": "tool", "tool_call_id": sgetStr(bm, "tool_use_id"), "content": outContent})
			} else {
				userBlocks = append(userBlocks, bv)
			}
		}
		messages = append(messages, toolMsgs...)
		if len(userBlocks) > 0 {
			messages = append(messages, map[string]any{"role": "user", "content": anthropicBlocksToChatParts(userBlocks)})
		}
	}
	out["messages"] = messages
	var tools []any
	for _, tv := range sgetArr(req, "tools") {
		tm := smap(tv)
		if tm == nil {
			continue
		}
		schema := tm["input_schema"]
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": sgetStr(tm, "name"), "description": sgetStr(tm, "description"), "parameters": schema}})
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}
	if tc := sgetMap(req, "tool_choice"); tc != nil {
		switch sgetStr(tc, "type") {
		case "auto":
			out["tool_choice"] = "auto"
		case "none":
			out["tool_choice"] = "none"
		case "any":
			out["tool_choice"] = "required"
		case "tool":
			out["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": sgetStr(tc, "name")}}
		}
	}
	if v, ok := sgetNum(req, "max_tokens"); ok {
		out["max_tokens"] = v
	}
	if th := sgetMap(req, "thinking"); th != nil {
		if sgetStr(th, "type") == "enabled" {
			if b, ok := sgetNum(th, "budget_tokens"); ok {
				out["reasoning_effort"] = budgetToEffort(int(b))
			}
		} else if sgetStr(th, "type") == "adaptive" {
			if oc := sgetMap(req, "output_config"); oc != nil {
				if e := sgetStr(oc, "effort"); e != "" {
					out["reasoning_effort"] = e
				}
			}
		}
	}
	if v, ok := req["temperature"]; ok {
		out["temperature"] = v
	}
	if v, ok := req["top_p"]; ok {
		out["top_p"] = v
	}
	if v, ok := req["stop_sequences"]; ok {
		out["stop"] = v
	}
	if v, ok := req["stream"]; ok {
		out["stream"] = v
	}
	if rf, ok := anthropicOutputFormatToChat(req); ok {
		out["response_format"] = rf
	}
	return out, nil
}

func anthropicStopToFinish(reason string) string {
	switch reason {
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		return "stop"
	}
}

func anthropicRespToChat(resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	var textB strings.Builder
	var thinkB strings.Builder
	var toolCalls []any
	for _, bv := range sgetArr(resp, "content") {
		bm := smap(bv)
		if bm == nil {
			continue
		}
		switch sgetStr(bm, "type") {
		case "text":
			textB.WriteString(sgetStr(bm, "text"))
		case "thinking":
			thinkB.WriteString(sgetStr(bm, "thinking"))
		case "tool_use":
			toolCalls = append(toolCalls, map[string]any{"id": sgetStr(bm, "id"), "type": "function", "function": map[string]any{"name": sgetStr(bm, "name"), "arguments": marshalArgs(bm["input"])}})
		}
	}
	msg := map[string]any{"role": "assistant"}
	if textB.Len() == 0 && len(toolCalls) > 0 {
		msg["content"] = nil
	} else {
		msg["content"] = textB.String()
	}
	if thinkB.Len() > 0 {
		msg["reasoning_content"] = thinkB.String()
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}
	finish := anthropicStopToFinish(sgetStr(resp, "stop_reason"))
	prompt, completion, cached, reasoning := usageNums(sgetMap(resp, "usage"))
	usage := map[string]any{"prompt_tokens": prompt, "completion_tokens": completion, "total_tokens": prompt + completion}
	if cached > 0 {
		usage["prompt_tokens_details"] = map[string]any{"cached_tokens": cached}
	}
	if reasoning > 0 {
		usage["completion_tokens_details"] = map[string]any{"reasoning_tokens": reasoning}
	}
	id := sgetStr(resp, "id")
	if id == "" {
		id = genID("chatcmpl-")
	}
	return map[string]any{
		"id": id, "object": "chat.completion", "created": nowUnix(), "model": clientModel,
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
		"usage":   usage,
	}, nil
}
