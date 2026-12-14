package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"providergateway/internal/registry"
)

// handleCountTokens 实现 Anthropic 的 POST /v1/messages/count_tokens。
// 这是本地估算（不调用上游）：文本按 CJK 字符约 1 token、其余字符约 4 字符/token，
// 图片按 1000 token 折算，另加少量消息级开销。供 Claude Code 等客户端做上下文预算时兜底。
func (s *Server) handleCountTokens(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeError(w, registry.FormatAnthropic, http.StatusBadRequest, "read body: "+err.Error(), "invalid_request_error")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var req map[string]any
	if err := dec.Decode(&req); err != nil {
		writeError(w, registry.FormatAnthropic, http.StatusBadRequest, "invalid JSON: "+err.Error(), "invalid_request_error")
		return
	}
	total := estimateRequestTokens(req)
	writeJSON(w, 200, map[string]any{"input_tokens": total})
}

func estimateTextTokens(text string) int64 {
	var cjk, other int64
	for _, rn := range text {
		switch {
		case rn >= 0x4E00 && rn <= 0x9FFF:
			cjk++
		case rn >= 0x3040 && rn <= 0x30FF:
			cjk++
		case rn >= 0xAC00 && rn <= 0xD7AF:
			cjk++
		case rn >= 0xF900 && rn <= 0xFAFF:
			cjk++
		default:
			other++
		}
	}
	tokens := cjk + (other+3)/4
	if tokens == 0 && text != "" {
		return 1
	}
	return tokens
}

func estimateContentTokens(content any) int64 {
	switch c := content.(type) {
	case string:
		return estimateTextTokens(c)
	case []any:
		var total int64
		for _, bv := range c {
			bm, ok := bv.(map[string]any)
			if !ok {
				continue
			}
			switch bm["type"] {
			case "text":
				if t, ok := bm["text"].(string); ok {
					total += estimateTextTokens(t)
				}
			case "image":
				total += 1000
			case "tool_use":
				var add int64 = 10
				if n, ok := bm["name"].(string); ok {
					add += estimateTextTokens(n)
				}
				if inp, ok := bm["input"]; ok {
					if b, err := json.Marshal(inp); err == nil {
						add += estimateTextTokens(string(b))
					}
				}
				total += add
			case "tool_result":
				total += estimateContentTokens(bm["content"])
			case "thinking":
				if t, ok := bm["thinking"].(string); ok {
					total += estimateTextTokens(t)
				}
			case "document":
				total += 500
			default:
				if t, ok := bm["text"].(string); ok {
					total += estimateTextTokens(t)
				}
			}
		}
		return total
	}
	return 0
}

func estimateRequestTokens(req map[string]any) int64 {
	var total int64
	switch sys := req["system"].(type) {
	case string:
		total += estimateTextTokens(sys)
	case []any:
		total += estimateContentTokens(sys)
	}
	if msgs, ok := req["messages"].([]any); ok {
		for _, mv := range msgs {
			mm, ok := mv.(map[string]any)
			if !ok {
				continue
			}
			total += 4
			total += estimateContentTokens(mm["content"])
		}
	}
	if tools, ok := req["tools"].([]any); ok {
		for _, tv := range tools {
			tm, ok := tv.(map[string]any)
			if !ok {
				continue
			}
			var add int64 = 5
			if n, ok := tm["name"].(string); ok {
				add += estimateTextTokens(n)
			}
			if d, ok := tm["description"].(string); ok {
				add += estimateTextTokens(d)
			}
			if schema, ok := tm["input_schema"]; ok {
				if b, err := json.Marshal(schema); err == nil {
					add += estimateTextTokens(string(b))
				}
			}
			total += add
		}
	}
	return total
}
