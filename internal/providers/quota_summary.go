package providers

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// QuotaMetric is a normalized, display-ready quota line for one provider.
// It keeps the /v1/quota details schema untouched while giving the desktop UI
// a consistent way to show balances, usage meters and custom formats.
type QuotaMetric struct {
	Label    string   `json:"label,omitempty"`
	Kind     string   `json:"kind"` // balance / used / remaining / total / unlimited / info / window
	Text     string   `json:"text"`
	Percent  *float64 `json:"percent,omitempty"` // 0-100, used fraction when known
	ResetsAt string   `json:"resetsAt,omitempty"`
	Status   string   `json:"status,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

// quotaMetrics derives one compact display line from an already-queried QuotaResult.
// The /v1/quota details schema stays untouched; desktop UI uses metrics for cards.
func quotaMetrics(r QuotaResult) []QuotaMetric {
	switch d := r.Details.(type) {
	case *CustomQuotaDetails:
		if d.Quota != nil {
			return customQuotaMetrics(d.Quota)
		}
		// No quotaFormat: expose a concise description of the raw response.
		text := fmt.Sprintf("HTTP %d", d.HTTPStatus)
		if d.Body != nil {
			if b, err := json.Marshal(d.Body); err == nil {
				text = truncateStr(string(b), 160)
			}
		} else if d.Raw != "" {
			text = truncateStr(d.Raw, 160)
		}
		return []QuotaMetric{{Label: "原始响应", Kind: "info", Text: text}}
	}
	return nil
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func percentOf(remain, total float64) *float64 {
	if total <= 0 {
		return nil
	}
	pct := clampPercent((total - remain) / total * 100)
	return &pct
}

func isQuotaWindowLimited(w QuotaWindow) bool {
	if strings.EqualFold(strings.TrimSpace(w.Status), "rate-limited") || strings.EqualFold(strings.TrimSpace(w.Status), "limited") {
		return true
	}
	return w.Percent != nil && *w.Percent >= 100
}

func quotaWindowMetric(w QuotaWindow) QuotaMetric {
	m := QuotaMetric{Label: w.Label, Kind: "window", Status: w.Status, ResetsAt: w.ResetsAt}
	if isQuotaWindowLimited(w) {
		m.Status = "rate-limited"
	}
	switch {
	case w.Percent != nil:
		m.Percent = w.Percent
		m.Text = "已用 " + quotaNum(*w.Percent) + "%"
	case strings.TrimSpace(w.Status) != "":
		m.Text = w.Status
	default:
		m.Text = "—"
	}
	if m.Status == "rate-limited" {
		m.Detail = "已触发限额限流，重置后恢复"
	}
	return m
}

func quotaWindowsSummary(label string, metrics []QuotaMetric) string {
	parts := make([]string, 0, len(metrics))
	for _, m := range metrics {
		part := m.Label + " " + m.Text
		if m.Status == "rate-limited" {
			part += "（已限流）"
		}
		parts = append(parts, part)
	}
	if label != "" {
		return label + "：" + strings.Join(parts, " · ")
	}
	return strings.Join(parts, " · ")
}

func customQuotaMetrics(q *CustomQuota) []QuotaMetric {
	if len(q.Windows) > 0 {
		out := make([]QuotaMetric, 0, len(q.Windows))
		for _, w := range q.Windows {
			out = append(out, quotaWindowMetric(w))
		}
		return out
	}
	label := q.Label
	if label == "" {
		label = "额度"
	}
	unit := q.Unit
	// Compact（内置预设与「紧凑显示」）只展示一条剩余额度或限额窗口行。
	if q.Compact {
		return compactQuotaMetrics(q, label, unit)
	}
	out := []QuotaMetric{}
	addAmount := func(kind, name string, v *float64) {
		if v == nil {
			return
		}
		m := QuotaMetric{Label: name, Kind: kind, Text: quotaAmount(*v, unit)}
		if kind == "used" && q.Total != nil {
			m.Percent = percentOf(*q.Total-*v, *q.Total)
		} else if kind == "remaining" && q.Total != nil {
			m.Percent = percentOf(*v, *q.Total)
		}
		m.ResetsAt = q.ResetsAt
		out = append(out, m)
	}
	if q.Unlimited != nil && *q.Unlimited {
		out = append(out, QuotaMetric{Label: label, Kind: "unlimited", Text: "无限", ResetsAt: q.ResetsAt})
	} else {
		addAmount("remaining", label+"剩余", q.Remaining)
		addAmount("used", label+"已用", q.Used)
		addAmount("total", label+"总额", q.Total)
		if len(out) == 0 && q.ResetsAt != "" {
			out = append(out, QuotaMetric{Label: label, Kind: "info", Text: "重置时间 " + q.ResetsAt, ResetsAt: q.ResetsAt})
		}
	}
	return out
}

func compactQuotaMetrics(q *CustomQuota, label, unit string) []QuotaMetric {
	if len(q.Windows) > 0 {
		out := make([]QuotaMetric, 0, len(q.Windows))
		for _, w := range q.Windows {
			out = append(out, quotaWindowMetric(w))
		}
		return out
	}
	if q.Unlimited != nil && *q.Unlimited {
		return []QuotaMetric{{Label: label, Kind: "unlimited", Text: "无限", ResetsAt: q.ResetsAt}}
	}
	// 有多组值（如日/周/月余额窗口）时，合成一行，不用逐条堆叠卡片。
	if len(q.Values) > 0 {
		keys := make([]string, 0, len(q.Values))
		for k := range q.Values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+" "+formatQuotaValue(q.Values[k]))
		}
		return []QuotaMetric{{Label: label, Kind: "remaining", Text: strings.Join(parts, " · "), ResetsAt: q.ResetsAt}}
	}
	if q.Remaining != nil {
		text := "剩余 " + quotaAmount(*q.Remaining, unit)
		if q.Total != nil {
			text += " / " + quotaAmount(*q.Total, unit)
		}
		return []QuotaMetric{{Label: label, Kind: "remaining", Text: text, ResetsAt: q.ResetsAt, Percent: percentOf(*q.Remaining, derefFloat(q.Total))}}
	}
	if q.Used != nil && q.Total != nil {
		pct := percentOf(*q.Total-*q.Used, *q.Total)
		return []QuotaMetric{{Label: label, Kind: "used", Text: "已用 " + quotaAmount(*q.Used, unit) + " / " + quotaAmount(*q.Total, unit), Percent: pct, ResetsAt: q.ResetsAt}}
	}
	if q.Total != nil {
		return []QuotaMetric{{Label: label, Kind: "total", Text: "总额 " + quotaAmount(*q.Total, unit), ResetsAt: q.ResetsAt}}
	}
	if q.ResetsAt != "" {
		return []QuotaMetric{{Label: label, Kind: "info", Text: "重置时间 " + q.ResetsAt, ResetsAt: q.ResetsAt}}
	}
	return []QuotaMetric{{Label: label, Kind: "info", Text: "剩余额度未设置"}}
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func formatQuotaValue(v any) string {
	switch x := v.(type) {
	case float64:
		return quotaNum(x) + "%"
	case string:
		return x
	case nil:
		return "—"
	default:
		return fmt.Sprint(x)
	}
}

// summarizeQuotaMetrics produces a one-line summary when a provider has no
// hand-written summary (or when a custom format yields only resetsAt/values).
func summarizeQuotaMetrics(metrics []QuotaMetric) string {
	parts := make([]string, 0, len(metrics))
	for _, m := range metrics {
		parts = append(parts, m.Text)
	}
	return strings.Join(parts, " · ")
}
