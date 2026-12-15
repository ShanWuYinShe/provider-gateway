package translate

import (
	"strings"

	"providergateway/internal/registry"
)

// fenceStripConverter 包装流式转换器：请求结构化输出时，缓冲开头的文本增量，
// 若模型以 ```json 代码围栏包裹 JSON，则在围栏闭合（或流结束）时合并发出
// 去掉围栏的完整文本；无围栏时原样透传缓冲的事件（仅延迟到判定时刻）。
type fenceStripConverter struct {
	inner    StreamConverter
	outbound registry.Format
	decided  bool
	fence    bool // 已判定上游以围栏包裹：后续终态事件中的完整文本同样要去围栏
	queue    []OutEvent
}

func WrapFenceStrip(inner StreamConverter, outbound registry.Format) StreamConverter {
	return &fenceStripConverter{inner: inner, outbound: outbound}
}

func (w *fenceStripConverter) Push(eventName string, data map[string]any) ([]OutEvent, error) {
	outs, err := w.inner.Push(eventName, data)
	if err != nil {
		return nil, err
	}
	w.queue = append(w.queue, outs...)
	return w.maybeFlush(false), nil
}

func (w *fenceStripConverter) Finish() ([]OutEvent, error) {
	outs, err := w.inner.Finish()
	if err != nil {
		return nil, err
	}
	w.queue = append(w.queue, outs...)
	return w.maybeFlush(true), nil
}

func (w *fenceStripConverter) maybeFlush(final bool) []OutEvent {
	if w.decided {
		out := w.queue
		w.queue = nil
		if w.fence {
			stripFenceInEvents(out)
		}
		return out
	}
	var text strings.Builder
	for _, ev := range w.queue {
		if txt, ok := fenceTextOf(ev, w.outbound); ok {
			text.WriteString(txt)
		}
	}
	trimmed := strings.TrimLeft(text.String(), " \t\r\n")
	if trimmed == "" || trimmed == "`" || trimmed == "``" {
		if !final {
			return nil
		}
		return w.flushRaw()
	}
	if !strings.HasPrefix(trimmed, "```") {
		return w.flushRaw()
	}
	// 围栏模式：未到流尾时等待闭合围栏出现再合并发出。
	if !final && !strings.Contains(trimmed[3:], "```") {
		return nil
	}
	processed := stripJSONFenceText(text.String())
	w.decided = true
	w.fence = true
	var out []OutEvent
	merged := false
	for _, ev := range w.queue {
		if _, isText := fenceTextOf(ev, w.outbound); isText {
			if merged {
				continue
			}
			setFenceText(ev, w.outbound, processed)
			out = append(out, ev)
			merged = true
			continue
		}
		out = append(out, ev)
	}
	w.queue = nil
	stripFenceInEvents(out)
	return out
}

// stripFenceInEvents 去掉事件中完整文本字段（如 response.output_text.done、response.completed 的 output）的围栏。
func stripFenceInEvents(events []OutEvent) {
	for i := range events {
		stripFenceValue(events[i].Data)
	}
}

func stripFenceValue(v any) {
	switch t := v.(type) {
	case map[string]any:
		for key, val := range t {
			if key == "text" {
				if s, ok := val.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "```") {
					t[key] = stripJSONFenceText(s)
					continue
				}
			}
			stripFenceValue(val)
		}
	case []any:
		for _, item := range t {
			stripFenceValue(item)
		}
	}
}

func (w *fenceStripConverter) flushRaw() []OutEvent {
	w.decided = true
	out := w.queue
	w.queue = nil
	return out
}

func fenceTextOf(ev OutEvent, outbound registry.Format) (string, bool) {
	if ev.Raw != "" || ev.Data == nil {
		return "", false
	}
	switch outbound {
	case registry.FormatAnthropic:
		if sgetStr(ev.Data, "type") != "content_block_delta" {
			return "", false
		}
		delta := sgetMap(ev.Data, "delta")
		if delta == nil || sgetStr(delta, "type") != "text_delta" {
			return "", false
		}
		return sgetStr(delta, "text"), true
	case registry.FormatResponses:
		if ev.Name != "response.output_text.delta" {
			return "", false
		}
		s, ok := ev.Data["delta"].(string)
		return s, ok
	default: // OpenAI Chat
		choices := sgetArr(ev.Data, "choices")
		if len(choices) == 0 {
			return "", false
		}
		delta := sgetMap(smap(choices[0]), "delta")
		if delta == nil {
			return "", false
		}
		s, ok := delta["content"].(string)
		return s, ok
	}
}

func setFenceText(ev OutEvent, outbound registry.Format, text string) {
	switch outbound {
	case registry.FormatAnthropic:
		if delta := sgetMap(ev.Data, "delta"); delta != nil {
			delta["text"] = text
		}
	case registry.FormatResponses:
		ev.Data["delta"] = text
	default:
		choices := sgetArr(ev.Data, "choices")
		if len(choices) > 0 {
			if delta := sgetMap(smap(choices[0]), "delta"); delta != nil {
				delta["content"] = text
			}
		}
	}
}
