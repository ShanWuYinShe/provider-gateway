package translate

import (
	"fmt"
	"strings"

	"providergateway/internal/registry"
)

func responsesContentToChatParts(content any) any {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []any
		allText := true
		var text strings.Builder
		for _, pv := range c {
			pm := smap(pv)
			if pm == nil {
				continue
			}
			switch sgetStr(pm, "type") {
			case "input_text", "output_text", "text":
				t := sgetStr(pm, "text")
				parts = append(parts, map[string]any{"type": "text", "text": t})
				text.WriteString(t)
			case "input_image":
				allText = false
				url := sgetStr(pm, "image_url")
				if url == "" {
					if iu := sgetMap(pm, "image_url"); iu != nil {
						url = sgetStr(iu, "url")
					}
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			}
		}
		if allText {
			return text.String()
		}
		return parts
	}
	return textOfContent(content)
}

func responsesChatContentNonEmpty(content any) bool {
	switch c := content.(type) {
	case string:
		return c != ""
	case []any:
		for _, pv := range c {
			pm := smap(pv)
			if pm == nil {
				continue
			}
			switch sgetStr(pm, "type") {
			case "text", "input_text", "output_text":
				if sgetStr(pm, "text") != "" {
					return true
				}
			case "image_url", "input_image", "image":
				return true
			}
		}
	}
	return false
}

func responsesReasoningText(im map[string]any) string {
	join := func(v any) string {
		var b strings.Builder
		for _, raw := range sgetArr(map[string]any{"parts": v}, "parts") {
			pm := smap(raw)
			if pm == nil {
				continue
			}
			t := sgetStr(pm, "text")
			if t == "" {
				t = sgetStr(pm, "thinking")
			}
			if t == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(t)
		}
		return b.String()
	}
	if t := join(im["content"]); t != "" {
		return t
	}
	return join(im["summary"])
}

func chatContentParts(content any) []any {
	switch c := content.(type) {
	case []any:
		return c
	case string:
		if c != "" {
			return []any{map[string]any{"type": "text", "text": c}}
		}
	}
	return nil
}

func chatContentFromParts(parts []any) any {
	if len(parts) == 0 {
		return nil
	}
	allText := true
	var b strings.Builder
	for _, pv := range parts {
		pm := smap(pv)
		if pm == nil || sgetStr(pm, "type") != "text" {
			allText = false
			break
		}
		b.WriteString(sgetStr(pm, "text"))
	}
	if allText {
		return b.String()
	}
	return parts
}

func responsesToChat(req map[string]any, m *registry.Model) (map[string]any, error) {
	out, _, err := responsesToChatWithContext(req, m)
	return out, err
}

func responsesToChatWithContext(req map[string]any, m *registry.Model) (map[string]any, *RequestContext, error) {
	out := map[string]any{}
	var messages []any
	pendingToolCalls := map[string]int{}
	pendingCount := 0
	var deferred []any
	addPendingToolCall := func(callID string) {
		if strings.TrimSpace(callID) == "" {
			return
		}
		pendingToolCalls[callID]++
		pendingCount++
	}
	releasePendingToolCall := func(callID string) {
		if strings.TrimSpace(callID) == "" {
			return
		}
		if n := pendingToolCalls[callID]; n > 0 {
			if n == 1 {
				delete(pendingToolCalls, callID)
			} else {
				pendingToolCalls[callID] = n - 1
			}
			pendingCount--
		}
	}
	flushDeferred := func() {
		if pendingCount > 0 || len(deferred) == 0 {
			return
		}
		messages = append(messages, deferred...)
		deferred = nil
	}
	if ins := sgetStr(req, "instructions"); ins != "" {
		messages = append(messages, map[string]any{"role": "system", "content": ins})
	}
	assistantOpen := false
	var assistantParts []any
	var assistantCalls []any
	var assistantReasoning strings.Builder
	flushAssistant := func() {
		if assistantOpen {
			content := chatContentFromParts(assistantParts)
			if !responsesChatContentNonEmpty(content) {
				content = nil
			}
			if content != nil || len(assistantCalls) > 0 {
				msg := map[string]any{"role": "assistant", "content": content}
				if assistantReasoning.Len() > 0 {
					msg["reasoning_content"] = assistantReasoning.String()
				}
				if len(assistantCalls) > 0 {
					msg["tool_calls"] = assistantCalls
				}
				messages = append(messages, msg)
				for _, tv := range assistantCalls {
					if tm, ok := tv.(map[string]any); ok {
						addPendingToolCall(sgetStr(tm, "id"))
					}
				}
			}
		}
		assistantOpen = false
		assistantParts = nil
		assistantCalls = nil
		assistantReasoning.Reset()
	}
	appendAssistantCall := func(callID, name, args string) {
		assistantOpen = true
		assistantCalls = append(assistantCalls, map[string]any{
			"id": callID, "type": "function",
			"function": map[string]any{"name": name, "arguments": args},
		})
	}
	switch input := req["input"].(type) {
	case string:
		messages = append(messages, map[string]any{"role": "user", "content": input})
	case []any:
		for _, iv := range input {
			im := smap(iv)
			if im == nil {
				continue
			}
			switch sgetStr(im, "type") {
			case "message", "":
				role := sgetStr(im, "role")
				if role == "" {
					role = "user"
				}
				if role == "assistant" {
					assistantOpen = true
					assistantParts = append(assistantParts, chatContentParts(responsesContentToChatParts(im["content"]))...)
					rc := sgetStr(im, "reasoning_content")
					if rc == "" {
						rc = sgetStr(im, "reasoning")
					}
					if rc != "" {
						if assistantReasoning.Len() > 0 {
							assistantReasoning.WriteString("\n\n")
						}
						assistantReasoning.WriteString(rc)
					}
					continue
				}
				flushAssistant()
				content := responsesContentToChatParts(im["content"])
				msg := map[string]any{"role": role, "content": content}
				if pendingCount > 0 && (role == "system" || role == "developer") {
					deferred = append(deferred, msg)
					continue
				}
				messages = append(messages, msg)
			case "function_call":
				callID := sgetStr(im, "call_id")
				if callID == "" {
					callID = sgetStr(im, "id")
				}
				name := sgetStr(im, "name")
				if ns := sgetStr(im, "namespace"); ns != "" {
					name = flattenNamespaceToolName(ns, name)
				}
				appendAssistantCall(callID, name, sgetStr(im, "arguments"))
			case "custom_tool_call":
				callID := sgetStr(im, "call_id")
				if callID == "" {
					callID = sgetStr(im, "id")
				}
				name := sgetStr(im, "name")
				if ns := sgetStr(im, "namespace"); ns != "" {
					name = flattenNamespaceToolName(ns, name)
				}
				appendAssistantCall(callID, name, customToolArguments(sgetStr(im, "input")))
			case "function_call_output", "custom_tool_call_output":
				flushAssistant()
				output := im["output"]
				content := output
				if _, isStr := output.(string); !isStr {
					content = responsesContentToChatParts(output)
				}
				callID := sgetStr(im, "call_id")
				if strings.TrimSpace(callID) == "" {
					// Codex 的 additional_context_tool_output（如目标扩展的 goal_objective）
					// 没有 call_id，不是工具调用回执；转成用户上下文消息，避免空 tool_call_id 的非法 tool 消息。
					if !responsesChatContentNonEmpty(content) {
						continue
					}
					msg := map[string]any{"role": "user", "content": content}
					if pendingCount > 0 {
						deferred = append(deferred, msg)
					} else {
						messages = append(messages, msg)
					}
					continue
				}
				messages = append(messages, map[string]any{"role": "tool", "tool_call_id": callID, "content": content})
				releasePendingToolCall(callID)
				flushDeferred()
			case "reasoning":
				if assistantOpen {
					flushAssistant()
				}
				if text := responsesReasoningText(im); text != "" {
					if assistantReasoning.Len() > 0 {
						assistantReasoning.WriteString("\n\n")
					}
					assistantReasoning.WriteString(text)
				}
			}
		}
	}
	flushAssistant()
	messages = append(messages, deferred...)
	out["messages"] = messages
	tools, toolMeta := responsesToolsToChat(req["tools"])
	if len(tools) > 0 {
		out["tools"] = tools
	}
	if tc, ok := req["tool_choice"]; ok {
		if choice := responsesToolChoiceToChat(tc, toolMeta); choice != nil {
			out["tool_choice"] = choice
		}
	}
	if v, ok := sgetNum(req, "max_output_tokens"); ok {
		out["max_tokens"] = v
	}
	if r := sgetMap(req, "reasoning"); r != nil {
		if e := sgetStr(r, "effort"); e != "" {
			out["reasoning_effort"] = e
		}
	}
	if v, ok := req["temperature"]; ok {
		out["temperature"] = v
	}
	if v, ok := req["top_p"]; ok {
		out["top_p"] = v
	}
	if v, ok := req["stream"]; ok {
		out["stream"] = v
	}
	if rf, ok := responsesFormatToChatResponseFormat(req); ok {
		out["response_format"] = rf
	}
	var ctx *RequestContext
	if len(toolMeta) > 0 {
		ctx = &RequestContext{Tools: toolMeta}
	}
	return out, ctx, nil
}

func chatContentToResponsesParts(content any) []any {
	switch c := content.(type) {
	case string:
		if c == "" {
			return nil
		}
		return []any{map[string]any{"type": "output_text", "text": c}}
	case []any:
		var out []any
		for _, pv := range c {
			pm := smap(pv)
			if pm == nil {
				continue
			}
			switch sgetStr(pm, "type") {
			case "text", "input_text":
				out = append(out, map[string]any{"type": "input_text", "text": textOfContent([]any{pm})})
			case "image_url":
				url := ""
				if iu := sgetMap(pm, "image_url"); iu != nil {
					url = sgetStr(iu, "url")
				}
				out = append(out, map[string]any{"type": "input_image", "image_url": url})
			}
		}
		return out
	}
	return nil
}

func chatMessagesToResponsesInput(messages []any) []any {
	var input []any
	for _, mv := range messages {
		mm := smap(mv)
		if mm == nil {
			continue
		}
		role := sgetStr(mm, "role")
		if role == "system" || role == "developer" {
			continue
		}
		rc := sgetStr(mm, "reasoning_content")
		if rc == "" {
			rc = sgetStr(mm, "reasoning")
		}
		if role == "assistant" {
			if rc != "" {
				input = append(input, map[string]any{"type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": rc}}})
			}
			if parts := chatContentToResponsesParts(mm["content"]); len(parts) > 0 {
				input = append(input, map[string]any{"type": "message", "role": "assistant", "content": parts})
			}
			for _, tv := range sgetArr(mm, "tool_calls") {
				tm := smap(tv)
				if tm == nil {
					continue
				}
				fn := sgetMap(tm, "function")
				name, args := "", ""
				if fn != nil {
					name = sgetStr(fn, "name")
					args = sgetStr(fn, "arguments")
				}
				input = append(input, map[string]any{"type": "function_call", "call_id": sgetStr(tm, "id"), "name": name, "arguments": args})
			}
			continue
		}
		if role == "tool" || role == "function" {
			output := textOfContent(mm["content"])
			input = append(input, map[string]any{"type": "function_call_output", "call_id": sgetStr(mm, "tool_call_id"), "output": output})
			continue
		}
		parts := chatContentToResponsesParts(mm["content"])
		if parts == nil {
			if s, ok := mm["content"].(string); ok {
				parts = []any{map[string]any{"type": "input_text", "text": s}}
			}
		}
		for i, pv := range parts {
			if pm, ok := pv.(map[string]any); ok && pm["type"] == "output_text" {
				parts[i] = map[string]any{"type": "input_text", "text": pm["text"]}
			}
		}
		input = append(input, map[string]any{"type": "message", "role": "user", "content": parts})
	}
	return input
}

func chatToResponses(req map[string]any, m *registry.Model) (map[string]any, error) {
	out := map[string]any{}
	var systemParts []string
	var rest []any
	for _, mv := range sgetArr(req, "messages") {
		mm := smap(mv)
		if mm == nil {
			continue
		}
		role := sgetStr(mm, "role")
		if role == "system" || role == "developer" {
			if t := textOfContent(mm["content"]); t != "" {
				systemParts = append(systemParts, t)
			}
			continue
		}
		rest = append(rest, mv)
	}
	if len(systemParts) > 0 {
		out["instructions"] = strings.Join(systemParts, "\n\n")
	}
	out["input"] = chatMessagesToResponsesInput(rest)
	var tools []any
	for _, tv := range sgetArr(req, "tools") {
		tm := smap(tv)
		if tm == nil {
			continue
		}
		fn := sgetMap(tm, "function")
		if fn == nil {
			continue
		}
		tool := map[string]any{"type": "function", "name": sgetStr(fn, "name"), "description": sgetStr(fn, "description"), "parameters": fn["parameters"]}
		if tool["parameters"] == nil {
			tool["parameters"] = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		if v, ok := fn["strict"]; ok {
			tool["strict"] = v
		}
		tools = append(tools, tool)
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}
	if tc, ok := req["tool_choice"]; ok {
		switch t := tc.(type) {
		case string:
			out["tool_choice"] = t
		case map[string]any:
			fn := sgetMap(t, "function")
			name := ""
			if fn != nil {
				name = sgetStr(fn, "name")
			}
			if name != "" {
				out["tool_choice"] = map[string]any{"type": "function", "name": name}
			}
		}
	}
	maxTok, hasMax := sgetNum(req, "max_tokens")
	if !hasMax {
		maxTok, hasMax = sgetNum(req, "max_completion_tokens")
	}
	if hasMax {
		out["max_output_tokens"] = maxTok
	}
	if e := sgetStr(req, "reasoning_effort"); e != "" {
		out["reasoning"] = map[string]any{"effort": e}
	} else if th := sgetMap(req, "thinking"); th != nil && sgetStr(th, "type") == "enabled" {
		if b, ok := sgetNum(th, "budget_tokens"); ok {
			out["reasoning"] = map[string]any{"effort": budgetToEffort(int(b))}
		}
	}
	if v, ok := req["temperature"]; ok {
		out["temperature"] = v
	}
	if v, ok := req["top_p"]; ok {
		out["top_p"] = v
	}
	if v, ok := req["stream"]; ok {
		out["stream"] = v
	}
	if format, ok := chatResponseFormatToResponsesFormat(req); ok {
		out["text"] = map[string]any{"format": format}
	}
	return out, nil
}

func responsesRespToChat(resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	var textB strings.Builder
	var thinkB strings.Builder
	var toolCalls []any
	for _, iv := range sgetArr(resp, "output") {
		im := smap(iv)
		if im == nil {
			continue
		}
		switch sgetStr(im, "type") {
		case "message":
			for _, pv := range sgetArr(im, "content") {
				pm := smap(pv)
				if pm == nil {
					continue
				}
				if sgetStr(pm, "type") == "output_text" {
					textB.WriteString(sgetStr(pm, "text"))
				}
			}
		case "reasoning":
			for _, sv := range sgetArr(im, "summary") {
				if sm := smap(sv); sm != nil {
					thinkB.WriteString(sgetStr(sm, "text"))
				}
			}
		case "function_call":
			toolCalls = append(toolCalls, map[string]any{"id": sgetStr(im, "call_id"), "type": "function", "function": map[string]any{"name": sgetStr(im, "name"), "arguments": sgetStr(im, "arguments")}})
		}
	}
	msg := map[string]any{"role": "assistant", "content": textB.String()}
	if thinkB.Len() > 0 {
		msg["reasoning_content"] = thinkB.String()
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}
	finish := "stop"
	if len(toolCalls) > 0 {
		finish = "tool_calls"
	}
	if sgetStr(resp, "status") == "incomplete" {
		finish = "length"
	}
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

func chatRespToResponses(resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	return chatRespToResponsesWithTools(resp, m, clientModel, nil)
}

func chatRespToResponsesWithTools(resp map[string]any, m *registry.Model, clientModel string, tools map[string]ToolMeta) (map[string]any, error) {
	if msg := UpstreamErrorMessage(resp); msg != "" {
		return nil, fmt.Errorf("upstream error: %s", msg)
	}
	choices := sgetArr(resp, "choices")
	var message map[string]any
	finish := "stop"
	if len(choices) > 0 {
		if c0 := smap(choices[0]); c0 != nil {
			message = sgetMap(c0, "message")
			finish = sgetStr(c0, "finish_reason")
		}
	}
	if message == nil {
		message = map[string]any{}
	}
	var output []any
	rc := sgetStr(message, "reasoning_content")
	if rc == "" {
		rc = sgetStr(message, "reasoning")
	}
	if rc != "" {
		output = append(output, map[string]any{"type": "reasoning", "id": genID("rs_"), "summary": []any{map[string]any{"type": "summary_text", "text": rc}}})
	}
	text := textOfContent(message["content"])
	if text != "" {
		output = append(output, map[string]any{"type": "message", "id": genID("msg_"), "status": "completed", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}}})
	}
	for _, tv := range sgetArr(message, "tool_calls") {
		tm := smap(tv)
		if tm == nil {
			continue
		}
		fn := sgetMap(tm, "function")
		name, args := "", ""
		if fn != nil {
			name = sgetStr(fn, "name")
			args = sgetStr(fn, "arguments")
		}
		output = append(output, chatToolCallToResponsesItem(sgetStr(tm, "id"), name, args, "", tools))
	}
	status := "completed"
	var incomplete any
	if finish == "length" {
		status = "incomplete"
		incomplete = map[string]any{"reason": "max_output_tokens"}
	}
	prompt, completion, cached, reasoning := usageNums(sgetMap(resp, "usage"))
	usage := map[string]any{"input_tokens": prompt, "output_tokens": completion, "total_tokens": prompt + completion}
	if cached > 0 || reasoning > 0 {
		usage["input_tokens_details"] = map[string]any{"cached_tokens": cached}
		usage["output_tokens_details"] = map[string]any{"reasoning_tokens": reasoning}
	}
	id := sgetStr(resp, "id")
	if id == "" {
		id = genID("resp_")
	}
	out := map[string]any{
		"id": id, "object": "response", "created_at": nowUnix(), "status": status, "model": clientModel,
		"output": output, "usage": usage, "parallel_tool_calls": true,
	}
	if incomplete != nil {
		out["incomplete_details"] = incomplete
	}
	return out, nil
}
