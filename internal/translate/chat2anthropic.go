package translate

import (
	"fmt"
	"strings"

	"providergateway/internal/registry"
)

func chatImageToAnthropicBlock(url string) map[string]any {
	if strings.HasPrefix(url, "data:") {
		comma := strings.Index(url, ",")
		if comma > 0 {
			header := url[:comma]
			data := url[comma+1:]
			media := "image/png"
			if semi := strings.Index(header, ";"); semi > 5 {
				media = header[5:semi]
			}
			return map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": media, "data": data}}
		}
	}
	return map[string]any{"type": "image", "source": map[string]any{"type": "url", "url": url}}
}

func chatContentToAnthropicBlocks(content any) []any {
	switch c := content.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": c}}
	case []any:
		var out []any
		for _, p := range c {
			pm := smap(p)
			if pm == nil {
				continue
			}
			switch sgetStr(pm, "type") {
			case "text", "input_text":
				out = append(out, map[string]any{"type": "text", "text": textOfContent([]any{pm})})
			case "image_url":
				url := ""
				if iu := sgetMap(pm, "image_url"); iu != nil {
					url = sgetStr(iu, "url")
				} else if s, ok := pm["image_url"].(string); ok {
					url = s
				}
				if url != "" {
					out = append(out, chatImageToAnthropicBlock(url))
				}
			case "image":
				if data := sgetStr(pm, "data"); data != "" {
					media := sgetStr(pm, "media_type")
					if media == "" {
						media = "image/png"
					}
					out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": media, "data": data}})
				}
			}
		}
		if len(out) == 0 {
			out = append(out, map[string]any{"type": "text", "text": ""})
		}
		return out
	}
	return []any{map[string]any{"type": "text", "text": textOfContent(content)}}
}

func chatToAnthropic(req map[string]any, m *registry.Model) (map[string]any, error) {
	out := map[string]any{}
	var systemParts []string
	var messages []any
	appendBlocks := func(role string, blocks []any) {
		if len(messages) > 0 {
			if last, ok := messages[len(messages)-1].(map[string]any); ok && last["role"] == role {
				if lb, ok := last["content"].([]any); ok {
					last["content"] = append(lb, blocks...)
					return
				}
			}
		}
		messages = append(messages, map[string]any{"role": role, "content": blocks})
	}
	for _, mv := range sgetArr(req, "messages") {
		mm := smap(mv)
		if mm == nil {
			continue
		}
		role := sgetStr(mm, "role")
		switch role {
		case "system", "developer":
			if t := textOfContent(mm["content"]); t != "" {
				systemParts = append(systemParts, t)
			}
		case "tool", "function":
			var content any
			if _, isArr := mm["content"].([]any); isArr {
				content = chatContentToAnthropicBlocks(mm["content"])
			} else {
				content = textOfContent(mm["content"])
			}
			block := map[string]any{"type": "tool_result", "tool_use_id": sgetStr(mm, "tool_call_id"), "content": content}
			if n := sgetStr(mm, "name"); n != "" && sgetStr(mm, "tool_call_id") == "" {
				block["tool_use_id"] = n
			}
			appendBlocks("user", []any{block})
		case "assistant":
			var blocks []any
			rc := sgetStr(mm, "reasoning_content")
			if rc == "" {
				rc = sgetStr(mm, "reasoning")
			}
			if rc != "" {
				if sig := sgetStr(mm, "reasoning_signature"); sig != "" {
					blocks = append(blocks, map[string]any{"type": "thinking", "thinking": rc, "signature": sig})
				}
			}
			if t := textOfContent(mm["content"]); t != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": t})
			}
			for _, tv := range sgetArr(mm, "tool_calls") {
				tm := smap(tv)
				if tm == nil {
					continue
				}
				fn := sgetMap(tm, "function")
				name := ""
				args := ""
				if fn != nil {
					name = sgetStr(fn, "name")
					args = sgetStr(fn, "arguments")
				}
				id := sgetStr(tm, "id")
				if id == "" {
					id = genID("toolu_")
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": id, "name": name, "input": parseToolArgs(args)})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": ""})
			}
			appendBlocks("assistant", blocks)
		default:
			appendBlocks("user", chatContentToAnthropicBlocks(mm["content"]))
		}
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("chat request has no messages")
	}
	if first, ok := messages[0].(map[string]any); ok && first["role"] != "user" {
		messages = append([]any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": ""}}}}, messages...)
	}
	out["messages"] = messages
	if len(systemParts) > 0 {
		out["system"] = strings.Join(systemParts, "\n\n")
	}
	var tools []any
	collectTools := func(list []any, isFunc bool) {
		for _, tv := range list {
			tm := smap(tv)
			if tm == nil {
				continue
			}
			fn := tm
			if !isFunc {
				fn = sgetMap(tm, "function")
				if fn == nil {
					continue
				}
			}
			schema := fn["parameters"]
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{"name": sgetStr(fn, "name"), "description": sgetStr(fn, "description"), "input_schema": schema})
		}
	}
	collectTools(sgetArr(req, "tools"), false)
	collectTools(sgetArr(req, "functions"), true)
	if len(tools) > 0 {
		out["tools"] = tools
	}
	if tc, ok := req["tool_choice"]; ok {
		switch t := tc.(type) {
		case string:
			switch t {
			case "auto":
				out["tool_choice"] = map[string]any{"type": "auto"}
			case "none":
				out["tool_choice"] = map[string]any{"type": "none"}
			case "required":
				out["tool_choice"] = map[string]any{"type": "any"}
			}
		case map[string]any:
			fn := sgetMap(t, "function")
			name := ""
			if fn != nil {
				name = sgetStr(fn, "name")
			}
			if name == "" {
				name = sgetStr(t, "name")
			}
			if name != "" {
				out["tool_choice"] = map[string]any{"type": "tool", "name": name}
			}
		}
	}
	maxTok, hasMax := sgetNum(req, "max_tokens")
	if !hasMax {
		maxTok, hasMax = sgetNum(req, "max_completion_tokens")
	}
	if !hasMax || maxTok <= 0 {
		if m != nil && m.MaxTokens > 0 {
			maxTok = int64(m.MaxTokens)
		} else {
			maxTok = 8192
		}
	}
	budget := 0
	hasThinking := false
	if th := sgetMap(req, "thinking"); th != nil && sgetStr(th, "type") == "enabled" {
		if b, ok := sgetNum(th, "budget_tokens"); ok {
			budget = int(b)
			hasThinking = true
		}
	}
	if !hasThinking {
		if re := sgetStr(req, "reasoning_effort"); re != "" && !strings.EqualFold(re, "off") {
			if b, ok := effortToBudget(re); ok {
				budget = b
				hasThinking = true
			}
		}
	}
	if hasThinking {
		if budget <= 0 {
			budget = 16384
		}
		if int64(budget) >= maxTok {
			budget = int(maxTok) - 1024
		}
		if budget >= 1024 {
			out["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		} else {
			hasThinking = false
		}
	}
	out["max_tokens"] = maxTok
	if !hasThinking {
		if v, ok := req["temperature"]; ok {
			out["temperature"] = v
		}
		if v, ok := req["top_p"]; ok {
			out["top_p"] = v
		}
	}
	if v, ok := req["top_k"]; ok {
		out["top_k"] = v
	}
	if v, ok := req["stop"]; ok {
		switch s := v.(type) {
		case string:
			out["stop_sequences"] = []any{s}
		case []any:
			out["stop_sequences"] = s
		}
	}
	if u := sgetStr(req, "user"); u != "" {
		out["metadata"] = map[string]any{"user_id": u}
	} else if md := sgetMap(req, "metadata"); md != nil {
		if uid, ok := md["user_id"].(string); ok && uid != "" {
			out["metadata"] = map[string]any{"user_id": uid}
		}
	}
	if oc, ok := chatResponseFormatToAnthropic(req); ok {
		out["output_config"] = oc
	}
	if v, ok := req["stream"]; ok {
		out["stream"] = v
	}
	return out, nil
}

func finishToAnthropicStop(reason string) string {
	switch reason {
	case "length":
		return "max_tokens"
	case "tool_calls":
		return "tool_use"
	default:
		return "end_turn"
	}
}

func chatRespToAnthropic(resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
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
	var blocks []any
	rc := sgetStr(message, "reasoning_content")
	if rc == "" {
		rc = sgetStr(message, "reasoning")
	}
	if rc != "" {
		// 上游 Chat 没有签名时省略 signature 键，不输出空字符串签名（历史消息带签名时在上方分支保留）。
		blocks = append(blocks, map[string]any{"type": "thinking", "thinking": rc})
	}
	if t := textOfContent(message["content"]); t != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": t})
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
		blocks = append(blocks, map[string]any{"type": "tool_use", "id": sgetStr(tm, "id"), "name": name, "input": parseToolArgs(args)})
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": ""})
	}
	prompt, completion, cached, _ := usageNums(sgetMap(resp, "usage"))
	usage := map[string]any{"input_tokens": prompt, "output_tokens": completion}
	if cached > 0 {
		usage["cache_read_input_tokens"] = cached
	}
	id := sgetStr(resp, "id")
	if id == "" {
		id = genID("msg_")
	}
	return map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": clientModel,
		"content": blocks, "stop_reason": finishToAnthropicStop(finish), "usage": usage,
	}, nil
}
