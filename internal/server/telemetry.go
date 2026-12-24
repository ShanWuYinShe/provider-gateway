package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"providergateway/internal/registry"
)

const maxErrorPreview = 2048

// captureResponseWriter 观察响应状态和有界的错误正文预览，不改变实际响应，
// 并保留 SSE 处理所需的 http.Flusher 接口。
type captureResponseWriter struct {
	http.ResponseWriter
	status      int
	captureBody bool
	preview     []byte
}

func (w *captureResponseWriter) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	w.captureBody = code >= 400
	w.ResponseWriter.WriteHeader(code)
}

func (w *captureResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.captureBody && len(w.preview) < maxErrorPreview {
		remaining := maxErrorPreview - len(w.preview)
		if remaining > len(p) {
			remaining = len(p)
		}
		w.preview = append(w.preview, p[:remaining]...)
	}
	return w.ResponseWriter.Write(p)
}

func (w *captureResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *captureResponseWriter) statusCode() int {
	if w.status != 0 {
		return w.status
	}
	return http.StatusInternalServerError
}

func (w *captureResponseWriter) errorText() string {
	if !w.captureBody || len(w.preview) == 0 {
		return ""
	}
	return extractErrMessage(w.preview)
}

func cleanClientLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 48 {
		s = string(r[:48]) + "…"
	}
	return s
}

// clientFromRequest 提取稳定、低基数的客户端类别供本地统计使用；
// 调用方可用 X-Client-Name 显式覆盖。
func clientFromRequest(r *http.Request) string {
	for _, name := range []string{"X-Client-Name", "X-Provider-Gateway-Client"} {
		if v := cleanClientLabel(r.Header.Get(name)); v != "" {
			return v
		}
	}
	ua := strings.TrimSpace(r.UserAgent())
	if ua == "" {
		return "未知客户端"
	}
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "codex"):
		return "Codex"
	case strings.Contains(lower, "claude"):
		return "Claude Code"
	case strings.Contains(lower, "opencode"):
		return "OpenCode"
	case strings.Contains(lower, "cursor"):
		return "Cursor"
	case strings.HasPrefix(lower, "openai/"):
		return "OpenAI SDK"
	case strings.HasPrefix(lower, "anthropic/"):
		return "Anthropic SDK"
	case strings.Contains(lower, "go-http-client"):
		return "Go HTTP Client"
	case strings.HasPrefix(lower, "curl/"):
		return "cURL"
	}
	name := ua
	if i := strings.IndexAny(name, "/ "); i > 0 {
		name = name[:i]
	}
	return cleanClientLabel(name)
}

// usageTracker 从上游原生 JSON/SSE 事件中增量提取 usage。流式 usage 往往分散在
// 多个事件中，因此只有最新事件实际包含某字段时才覆盖该字段。
type usageTracker struct {
	format        registry.Format
	input         int64
	output        int64
	cached        int64
	cacheCreation int64
	seenCache     bool
	seenInput     bool
}

func intValue(m map[string]any, key string) (int64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		if err == nil {
			return i, true
		}
		f, err := n.Float64()
		if err == nil {
			return int64(f), true
		}
	case float64:
		return int64(n), true
	case float32:
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	case string:
		if i, err := strconv.ParseInt(n, 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

func mapValue(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func (u *usageTracker) observeUsageMap(m map[string]any) {
	if m == nil {
		return
	}
	if v, ok := intValue(m, "prompt_tokens"); ok {
		u.input, u.seenInput = v, true
	} else if v, ok := intValue(m, "input_tokens"); ok {
		u.input, u.seenInput = v, true
	}
	if v, ok := intValue(m, "completion_tokens"); ok {
		u.output = v
	} else if v, ok := intValue(m, "output_tokens"); ok {
		u.output = v
	}
	// 兼容 OpenAI / Responses / Anthropic / WorkBuddy 各家缓存字段，同一响应里按优先级取一个。
	cacheFields := []func() (int64, bool){
		func() (int64, bool) { return intValue(m, "prompt_cache_hit_tokens") },
		func() (int64, bool) { return intValue(m, "cache_read_input_tokens") },
		func() (int64, bool) { return intValue(m, "cached_tokens") },
		func() (int64, bool) {
			if d := mapValue(m, "cache_read"); d != nil {
				return intValue(d, "input_tokens")
			}
			return 0, false
		},
		func() (int64, bool) {
			if d := mapValue(m, "prompt_tokens_details"); d != nil {
				return intValue(d, "cached_tokens")
			}
			return 0, false
		},
		func() (int64, bool) {
			if d := mapValue(m, "input_tokens_details"); d != nil {
				return intValue(d, "cached_tokens")
			}
			return 0, false
		},
	}
	for _, read := range cacheFields {
		if v, ok := read(); ok {
			u.cached, u.seenCache = v, true
			break
		}
	}
	if u.format == registry.FormatAnthropic {
		if v, ok := intValue(m, "cache_creation_input_tokens"); ok {
			u.cacheCreation = v
			u.seenCache = true
		} else if d := mapValue(m, "cache_creation"); d != nil {
			if v, ok := intValue(d, "input_tokens"); ok {
				u.cacheCreation = v
				u.seenCache = true
			}
		}
	}
}

func (u *usageTracker) Observe(obj map[string]any) {
	if obj == nil {
		return
	}
	u.observeUsageMap(mapValue(obj, "usage"))
	if msg := mapValue(obj, "message"); msg != nil {
		u.observeUsageMap(mapValue(msg, "usage"))
	}
	if resp := mapValue(obj, "response"); resp != nil {
		u.observeUsageMap(mapValue(resp, "usage"))
	}
}

func (u *usageTracker) Result() (input, output, cached int64, cacheReported bool) {
	input, output, cached = u.input, u.output, u.cached
	if u.format == registry.FormatAnthropic && u.seenCache && u.seenInput {
		// Anthropic 的上游 usage 将未缓存输入与缓存读取/写入分开上报。
		input += u.cached + u.cacheCreation
	}
	// 有缓存报告但没拿到输入基数时，不把命中率误算成 0%；无 usage 时返回 —。
	return input, output, cached, u.seenCache && u.seenInput && input > 0
}
