package registry

import (
	"math"
	"strconv"
	"strings"
)

// PriceTag 是模型按标准 credits 的倍率标签（如 "x0.15"、"免费"），
// 来源于上游目录的 billing.credits / billing.free，未知时为空。
type PriceTag struct {
	Credits string `json:"credits,omitempty"` // 归一化倍率，如 "x0.15"；免费时为 "x0.00"
	Free    bool   `json:"free,omitempty"`
}

// ParsePriceTag 解析 WorkBuddy 目录里的 billing 字段（credits 如 "x0.29"、
// "x0.29 credits"、"x0.00 credits" 或数值，以及 free 布尔值）。
// 无法识别时返回空标签，不猜测费率。
func ParsePriceTag(billing map[string]any) PriceTag {
	if billing == nil {
		return PriceTag{}
	}
	free, _ := billing["free"].(bool)
	var rate float64
	var known bool
	switch raw := billing["credits"].(type) {
	case string:
		s := strings.TrimSpace(raw)
		if s != "" {
			if v, err := parseCreditMultiplier(s); err == nil {
				rate, known = v, true
			}
		}
	case float64:
		if raw >= 0 && !math.IsNaN(raw) && !math.IsInf(raw, 0) {
			rate, known = raw, true
		}
	case int:
		if raw >= 0 {
			rate, known = float64(raw), true
		}
	}
	if known && rate == 0 {
		return PriceTag{Credits: "x0.00", Free: true}
	}
	if !known {
		return PriceTag{Free: free}
	}
	return PriceTag{Credits: formatCreditMultiplier(rate), Free: free}
}

// Display 返回用于展示名后缀的短标签：免费模型显示「免费」，
// 其余显示「x0.15」形式；未知费率返回空字符串。
func (p PriceTag) Display() string {
	if p.Free || p.Credits == "x0" || p.Credits == "x0.00" {
		return "免费"
	}
	return p.Credits
}

// Suffix 返回可附加到展示名后的费率后缀（如 " (x0.15)"、" (免费)"）。
func (p PriceTag) Suffix() string {
	if d := p.Display(); d != "" {
		return " (" + d + ")"
	}
	return ""
}

func parseCreditMultiplier(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSuffix(s, "credits")
	s = strings.TrimSpace(s)
	if s == "免费" || s == "free" || s == "0" || s == "0.00" {
		return 0, nil
	}
	if strings.HasPrefix(s, "x") || strings.HasPrefix(s, "X") {
		s = strings.TrimSpace(s[1:])
	}
	return strconv.ParseFloat(s, 64)
}

func formatCreditMultiplier(v float64) string {
	return "x" + strconv.FormatFloat(v, 'f', -1, 64)
}

// DisplayName 返回带费率后缀的展示名（如
// "workbuddy-ai/glm-5.3 (x0.69)"、"workbuddy/hy4flash-free (免费)"），
// 用于 /v1/models 的 display_name、Codex 的 display_name 与桌面 UI；
// 模型 id / slug 保持稳定，不受费率与展示别名影响。
func (m Model) DisplayName() string {
	base := m.PublicID()
	if strings.TrimSpace(m.DisplayAlias) != "" {
		base = strings.TrimSpace(m.DisplayAlias)
	}
	return base + m.Price.Suffix()
}
