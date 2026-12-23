package providers

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// QuotaMetric is a normalized, display-ready quota line for one provider.
// It keeps the /v1/quota details schema untouched while giving the desktop UI
// a consistent way to show balances, usage meters and custom formats.
type QuotaMetric struct {
	Label    string   `json:"label,omitempty"`
	Kind     string   `json:"kind"` // balance / used / remaining / total / unlimited / info
	Text     string   `json:"text"`
	Percent  *float64 `json:"percent,omitempty"` // 0-100, used fraction when known
	ResetsAt string   `json:"resetsAt,omitempty"`
	Status   string   `json:"status,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

// quotaMetrics derives display lines from an already-queried QuotaResult.
func quotaMetrics(r QuotaResult) []QuotaMetric {
	switch d := r.Details.(type) {
	case *DeepSeekQuotaDetails:
		var out []QuotaMetric
		for _, b := range d.Balances {
			text := strings.TrimSpace(b.Currency + " " + b.Total)
			detail := ""
			if b.Granted != "" || b.ToppedUp != "" {
				detail = fmt.Sprintf("赠送 %s · 充值 %s", b.Granted, b.ToppedUp)
			}
			label := b.Currency
			if label == "" {
				label = "余额"
			}
			out = append(out, QuotaMetric{Label: label, Kind: "balance", Text: text, Detail: detail, Status: statusOfAvailable(d.Available)})
		}
		if len(out) == 0 {
			out = append(out, QuotaMetric{Label: "余额", Kind: "info", Text: "余额可用（无明细）", Status: statusOfAvailable(d.Available)})
		}
		return out
	case *OpenCodeQuotaDetails:
		out := make([]QuotaMetric, 0, len(d.Meters))
		for _, m := range d.Meters {
			pct := clampPercent(m.Percent)
			out = append(out, QuotaMetric{
				Label: m.Label, Kind: "used", Text: fmt.Sprintf("已用 %s%%", quotaNum(pct)),
				Percent: &pct, ResetsAt: m.ResetsAt, Status: m.Status,
			})
		}
		return out
	case *OpenRouterQuotaDetails:
		return openRouterMetrics(d)
	case *WorkBuddyQuotaDetails:
		out := make([]QuotaMetric, 0, len(d.Accounts)+1)
		for _, a := range d.Accounts {
			pct := percentOf(a.Remain, a.Size)
			label := a.PackageName
			if label == "" {
				label = "积分包"
			}
			text := fmt.Sprintf("剩余 %s", quotaNum(a.Remain))
			if a.Size > 0 {
				text += fmt.Sprintf(" / %s", quotaNum(a.Size))
			}
			out = append(out, QuotaMetric{Label: label, Kind: "remaining", Text: text, Percent: pct})
		}
		if len(out) == 0 {
			out = append(out, QuotaMetric{Label: "积分", Kind: "remaining", Text: "剩余 " + quotaNum(d.Total)})
		}
		return out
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

func statusOfAvailable(available bool) string {
	if available {
		return "ok"
	}
	return "unavailable"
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

func openRouterMetrics(d *OpenRouterQuotaDetails) []QuotaMetric {
	var out []QuotaMetric
	if d.Credits != nil {
		pct := percentOf(d.Credits.Remaining, d.Credits.TotalCredits)
		out = append(out, QuotaMetric{
			Label: "账户 Credits", Kind: "remaining",
			Text:    fmt.Sprintf("剩余 $%s / $%s", quotaNum(d.Credits.Remaining), quotaNum(d.Credits.TotalCredits)),
			Percent: pct,
		})
	}
	if d.Limit != nil || d.LimitRemaining != nil {
		text := ""
		var pct *float64
		if d.Limit != nil && d.LimitRemaining != nil {
			text = fmt.Sprintf("剩余 $%s / $%s", quotaNum(*d.LimitRemaining), quotaNum(*d.Limit))
			pct = percentOf(*d.LimitRemaining, *d.Limit)
		} else if d.LimitRemaining != nil {
			text = "剩余 $" + quotaNum(*d.LimitRemaining)
		} else {
			text = "额度 $" + quotaNum(*d.Limit)
		}
		out = append(out, QuotaMetric{Label: "本 Key 额度", Kind: "remaining", Text: text, Percent: pct, ResetsAt: derefString(d.LimitReset)})
	} else {
		out = append(out, QuotaMetric{Label: "本 Key 额度", Kind: "unlimited", Text: "未设上限"})
	}
	usage := "已用 $" + quotaNum(d.Usage)
	if d.IsFreeTier {
		usage += " · 免费层"
	}
	out = append(out, QuotaMetric{Label: "累计使用", Kind: "used", Text: usage})
	if f := d.FreeModelDailyRequests; f != nil {
		out = append(out, QuotaMetric{
			Label: "免费模型日请求", Kind: "remaining",
			Text:    fmt.Sprintf("剩余 %d / %d", f.Remaining, f.Limit),
			Percent: percentOf(float64(f.Remaining), float64(f.Limit)),
		})
	}
	return out
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func customQuotaMetrics(q *CustomQuota) []QuotaMetric {
	label := q.Label
	if label == "" {
		label = "额度"
	}
	unit := q.Unit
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

// summarizeQuotaMetrics produces a one-line summary when a provider has no
// hand-written summary (or when a custom format yields only resetsAt/values).
func summarizeQuotaMetrics(metrics []QuotaMetric) string {
	parts := make([]string, 0, len(metrics))
	for _, m := range metrics {
		parts = append(parts, m.Text)
	}
	return strings.Join(parts, " · ")
}
