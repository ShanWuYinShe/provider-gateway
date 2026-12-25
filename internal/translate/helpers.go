package translate

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"providergateway/internal/registry"
)

func smap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func sarr(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}

func sgetStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func sgetNum(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch t := m[key].(type) {
	case json.Number:
		n, err := t.Int64()
		return n, err == nil
	case float64:
		return int64(t), true
	case int64:
		return t, true
	case int:
		return int64(t), true
	}
	return 0, false
}

func sgetMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	return smap(m[key])
}

func sgetArr(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	return sarr(m[key])
}

// textOfContent 从字符串或 parts 数组中提取纯文本（text/input_text/output_text）。
func textOfContent(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, p := range c {
			pm := smap(p)
			if pm == nil {
				continue
			}
			for _, k := range []string{"text", "input_text", "output_text"} {
				if t, ok := pm[k].(string); ok {
					b.WriteString(t)
					break
				}
			}
		}
		return b.String()
	}
	return ""
}

func genID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "00000000000000000000"
	}
	return prefix + hex.EncodeToString(b[:])
}

func nowUnix() int64 { return time.Now().Unix() }

var effortBudgets = map[string]int{
	"minimal": 1024,
	"low":     1024,
	"medium":  4096,
	"high":    16384,
	"xhigh":   32768,
	"max":     65535,
}

func effortToBudget(effort string) (int, bool) {
	b, ok := effortBudgets[strings.ToLower(strings.TrimSpace(effort))]
	return b, ok
}

func budgetToEffort(budget int) string {
	switch {
	case budget <= 1024:
		return "low"
	case budget <= 4096:
		return "medium"
	case budget <= 16384:
		return "high"
	case budget <= 32768:
		return "xhigh"
	default:
		return "max"
	}
}

func parseToolArgs(s string) any {
	if strings.TrimSpace(s) == "" {
		return map[string]any{}
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return map[string]any{}
	}
	if v == nil {
		return map[string]any{}
	}
	return v
}

func marshalArgs(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// usageChat 从任意格式的 usage 映射中读出 (prompt, completion, cached, reasoning)。
func usageNums(usage map[string]any) (prompt int64, completion int64, cached int64, reasoning int64) {
	if usage == nil {
		return 0, 0, 0, 0
	}
	if v, ok := sgetNum(usage, "prompt_tokens"); ok {
		prompt = v
	} else if v, ok := sgetNum(usage, "input_tokens"); ok {
		prompt = v
	}
	if v, ok := sgetNum(usage, "completion_tokens"); ok {
		completion = v
	} else if v, ok := sgetNum(usage, "output_tokens"); ok {
		completion = v
	}
	if d := sgetMap(usage, "prompt_tokens_details"); d != nil {
		if v, ok := sgetNum(d, "cached_tokens"); ok {
			cached = v
		}
	}
	if d := sgetMap(usage, "input_tokens_details"); d != nil {
		if v, ok := sgetNum(d, "cached_tokens"); ok {
			cached = v
		}
	}
	if v, ok := sgetNum(usage, "cache_read_input_tokens"); ok {
		cached = v
	}
	if d := sgetMap(usage, "completion_tokens_details"); d != nil {
		if v, ok := sgetNum(d, "reasoning_tokens"); ok {
			reasoning = v
		}
	}
	if d := sgetMap(usage, "output_tokens_details"); d != nil {
		if v, ok := sgetNum(d, "reasoning_tokens"); ok {
			reasoning = v
		}
	}
	return prompt, completion, cached, reasoning
}

// UpstreamErrorMessage 从 OpenAI Chat 形响应/流块中提取错误文本；无错误返回 ""。
func UpstreamErrorMessage(m map[string]any) string {
	if m == nil {
		return ""
	}
	if raw, ok := m["error"]; ok && raw != nil {
		switch e := raw.(type) {
		case string:
			if e != "" {
				return e
			}
			return ""
		case map[string]any:
			for _, key := range []string{"message", "msg"} {
				if s := sgetStr(e, key); s != "" {
					return s
				}
			}
			if d := sgetMap(e, "data"); d != nil {
				for _, key := range []string{"msg", "message"} {
					if s := sgetStr(d, key); s != "" {
						return s
					}
				}
			}
			if len(e) == 0 {
				return ""
			}
			return "upstream stream error"
		default:
			return ""
		}
	}
	if sgetStr(m, "type") == "error" {
		if s := sgetStr(m, "message"); s != "" {
			return s
		}
		return "upstream stream error"
	}
	return ""
}

func chainPush(first StreamConverter, second StreamConverter, eventName string, data map[string]any) ([]OutEvent, error) {
	mids, err := first.Push(eventName, data)
	if err != nil {
		return nil, err
	}
	var out []OutEvent
	for _, mid := range mids {
		if mid.Raw != "" {
			continue
		}
		next, err := second.Push(mid.Name, mid.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, next...)
	}
	return out, nil
}

type chainConverter struct {
	first  StreamConverter
	second StreamConverter
}

func (c *chainConverter) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	return chainPush(c.first, c.second, eventName, data)
}

func (c *chainConverter) Finish() ([]OutEvent, error) {
	mids, err := c.first.Finish()
	if err != nil {
		return nil, err
	}
	var out []OutEvent
	for _, mid := range mids {
		if mid.Raw != "" {
			continue
		}
		next, err := c.second.Push(mid.Name, mid.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, next...)
	}
	next, err := c.second.Finish()
	if err != nil {
		return nil, err
	}
	return append(out, next...), nil
}

// responsesFormatToChatResponseFormat 把 Responses 入站的 text.format 转成 Chat 的 response_format。
func responsesFormatToChatResponseFormat(req map[string]any) (map[string]any, bool) {
	format := sgetMap(sgetMap(req, "text"), "format")
	switch sgetStr(format, "type") {
	case "json_object":
		return map[string]any{"type": "json_object"}, true
	case "json_schema":
		schema := format["schema"]
		if schema == nil {
			return nil, false
		}
		name := sgetStr(format, "name")
		if name == "" {
			name = "response"
		}
		js := map[string]any{"name": name, "schema": schema}
		if v, ok := format["strict"]; ok {
			js["strict"] = v
		}
		if v := sgetStr(format, "description"); v != "" {
			js["description"] = v
		}
		return map[string]any{"type": "json_schema", "json_schema": js}, true
	}
	return nil, false
}

// chatResponseFormatToResponsesFormat 把 Chat 的 response_format 转成 Responses 的 text.format。
func chatResponseFormatToResponsesFormat(req map[string]any) (map[string]any, bool) {
	rf := sgetMap(req, "response_format")
	switch sgetStr(rf, "type") {
	case "json_object":
		return map[string]any{"type": "json_object"}, true
	case "json_schema":
		js := sgetMap(rf, "json_schema")
		schema := js["schema"]
		if schema == nil {
			return nil, false
		}
		name := sgetStr(js, "name")
		if name == "" {
			name = "response"
		}
		format := map[string]any{"type": "json_schema", "name": name, "schema": schema}
		if v, ok := js["strict"]; ok {
			format["strict"] = v
		}
		return format, true
	}
	return nil, false
}

// anthropicOutputFormatToChat 把 Anthropic 入站的 output_config.format（结构化输出）转成 Chat 的 response_format。
func anthropicOutputFormatToChat(req map[string]any) (map[string]any, bool) {
	format := sgetMap(sgetMap(req, "output_config"), "format")
	if sgetStr(format, "type") != "json_schema" || format["schema"] == nil {
		return nil, false
	}
	js := map[string]any{"name": "structured_output", "schema": format["schema"], "strict": true}
	return map[string]any{"type": "json_schema", "json_schema": js}, true
}

// chatResponseFormatToAnthropic 把 Chat 的 response_format(json_schema) 转成 Anthropic 的 output_config；
// json_object 在 Anthropic 侧没有等价写法，直接丢弃。
func chatResponseFormatToAnthropic(req map[string]any) (map[string]any, bool) {
	rf := sgetMap(req, "response_format")
	if sgetStr(rf, "type") != "json_schema" {
		return nil, false
	}
	schema := sgetMap(rf, "json_schema")["schema"]
	if schema == nil {
		return nil, false
	}
	return map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}}, true
}

// stripJSONFenceText 去掉文本首尾的 markdown 代码围栏：部分上游不严格遵守
// response_format，会把 JSON 包在 ```json ... ``` 里。无围栏时原样返回。
func stripJSONFenceText(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return s
	}
	rest := t[3:]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		if isFenceLangTag(strings.TrimSpace(rest[:i])) {
			rest = rest[i+1:]
		}
	} else {
		j := 0
		for j < len(rest) && isFenceLangByte(rest[j]) {
			j++
		}
		if j > 0 && j < len(rest) {
			rest = rest[j:]
		}
	}
	rest = strings.TrimSpace(rest)
	if idx := strings.LastIndex(rest, "\n```"); idx >= 0 {
		rest = rest[:idx]
	} else if strings.HasSuffix(rest, "```") {
		rest = rest[:len(rest)-3]
	}
	return strings.TrimSpace(rest)
}

func isFenceLangTag(s string) bool {
	if len(s) > 20 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isFenceLangByte(s[i]) {
			return false
		}
	}
	return true
}

func isFenceLangByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '+'
}

// StripResponseFences 对已转换的非流式响应就地去掉正文文本的代码围栏（按入站格式定位文本字段）。
func StripResponseFences(resp map[string]any, format registry.Format) {
	if resp == nil {
		return
	}
	switch format {
	case registry.FormatAnthropic:
		for _, bv := range sgetArr(resp, "content") {
			bm := smap(bv)
			if bm != nil && sgetStr(bm, "type") == "text" {
				if txt, ok := bm["text"].(string); ok {
					bm["text"] = stripJSONFenceText(txt)
				}
			}
		}
	case registry.FormatResponses:
		for _, ov := range sgetArr(resp, "output") {
			om := smap(ov)
			if om == nil {
				continue
			}
			for _, cv := range sgetArr(om, "content") {
				cm := smap(cv)
				if cm != nil && sgetStr(cm, "type") == "output_text" {
					if txt, ok := cm["text"].(string); ok {
						cm["text"] = stripJSONFenceText(txt)
					}
				}
			}
		}
	default: // OpenAI Chat
		for _, cv := range sgetArr(resp, "choices") {
			cm := smap(cv)
			if cm == nil {
				continue
			}
			if msg := sgetMap(cm, "message"); msg != nil {
				if txt, ok := msg["content"].(string); ok {
					msg["content"] = stripJSONFenceText(txt)
				}
			}
			if txt, ok := cm["text"].(string); ok {
				cm["text"] = stripJSONFenceText(txt)
			}
		}
	}
}
