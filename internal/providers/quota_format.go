package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"providergateway/internal/config"
	"providergateway/internal/jsonpath"
)

// CustomQuota is the normalized view produced when a custom provider sets quotaFormat.
type CustomQuota struct {
	Label     string         `json:"label,omitempty"`
	Unit      string         `json:"unit,omitempty"`
	Total     *float64       `json:"total,omitempty"`
	Used      *float64       `json:"used,omitempty"`
	Remaining *float64       `json:"remaining,omitempty"`
	Unlimited *bool          `json:"unlimited,omitempty"`
	ResetsAt  string         `json:"resetsAt,omitempty"`
	Values    map[string]any `json:"values,omitempty"`
	Windows   []QuotaWindow  `json:"windows,omitempty"`
	Compact   bool           `json:"compact,omitempty"`
}

// QuotaWindow 是一个限额窗口的归一化用量；Percent 为已用百分比（0–100）。
type QuotaWindow struct {
	Label    string   `json:"label"`
	Percent  *float64 `json:"percent,omitempty"`
	Status   string   `json:"status,omitempty"`
	ResetsAt string   `json:"resetsAt,omitempty"`
}

// errQuotaPathMissing 表示 JSON path 在响应里不存在。
// optional 模式下把它当作「该字段未提供」跳过，而不是判定整条额度解析失败。
type errQuotaPathMissing struct {
	field string
	path  string
}

func (e *errQuotaPathMissing) Error() string {
	return fmt.Sprintf("%s: JSON path %q not found", e.field, e.path)
}

func lookupQuotaValue(root any, field, path string) (any, error) {
	v, ok, err := jsonpath.Lookup(root, path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	if !ok {
		return nil, &errQuotaPathMissing{field: field, path: path}
	}
	return v, nil
}

func quotaFloatValue(field, path string, raw any) (*float64, error) {
	if raw == nil {
		return nil, nil
	}
	var f float64
	var err error
	switch v := raw.(type) {
	case float64:
		f = v
	case float32:
		f = float64(v)
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case json.Number:
		f, err = v.Float64()
	case string:
		f, err = strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return nil, fmt.Errorf("%s: path %q value has type %T, want number or numeric string", field, path, raw)
	}
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%s: path %q value %v is not a finite number", field, path, raw)
	}
	return &f, nil
}

func quotaBoolValue(field, path string, raw any) (*bool, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case bool:
		return &v, nil
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return nil, fmt.Errorf("%s: path %q value %q is not a boolean", field, path, v)
		}
		return &b, nil
	default:
		return nil, fmt.Errorf("%s: path %q value has type %T, want boolean", field, path, raw)
	}
}

func quotaStringValue(field, path string, raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	switch v := raw.(type) {
	case string:
		return v, nil
	case float64:
		return quotaNum(v), nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("%s: path %q value has type %T, want string or number", field, path, raw)
	}
}

// parseCustomQuota applies quotaFormat to a JSON-decoded quota response.
func parseCustomQuota(root any, qf *config.QuotaFormat) (*CustomQuota, error) {
	q := &CustomQuota{Label: qf.Label, Unit: qf.Unit, Compact: qf.Compact}
	// optional 模式：响应里没有该字段就按「未提供」跳过（套餐型厂商按账号类型返回不同字段）。
	// 严格模式（默认）仍把缺失路径当作解析失败，方便用户自查自己写的额度规则。
	lookup := func(field, path string) (any, bool, error) {
		v, err := lookupQuotaValue(root, field, path)
		if err == nil {
			return v, true, nil
		}
		var missing *errQuotaPathMissing
		if qf.Optional && errors.As(err, &missing) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if qf.Total != "" {
		v, ok, err := lookup("total", qf.Total)
		if err != nil {
			return nil, err
		}
		if ok {
			if q.Total, err = quotaFloatValue("total", qf.Total, v); err != nil {
				return nil, err
			}
		}
	}
	if qf.Used != "" {
		v, ok, err := lookup("used", qf.Used)
		if err != nil {
			return nil, err
		}
		if ok {
			if q.Used, err = quotaFloatValue("used", qf.Used, v); err != nil {
				return nil, err
			}
		}
	}
	if qf.Remaining != "" {
		v, ok, err := lookup("remaining", qf.Remaining)
		if err != nil {
			return nil, err
		}
		if ok {
			if q.Remaining, err = quotaFloatValue("remaining", qf.Remaining, v); err != nil {
				return nil, err
			}
		}
	}
	if qf.Unlimited != "" {
		v, ok, err := lookup("unlimited", qf.Unlimited)
		if err != nil {
			return nil, err
		}
		if ok {
			if q.Unlimited, err = quotaBoolValue("unlimited", qf.Unlimited, v); err != nil {
				return nil, err
			}
		}
	}
	if qf.ResetsAt != "" {
		v, ok, err := lookup("resetsAt", qf.ResetsAt)
		if err != nil {
			return nil, err
		}
		if ok {
			if q.ResetsAt, err = quotaStringValue("resetsAt", qf.ResetsAt, v); err != nil {
				return nil, err
			}
		}
	}
	for name, path := range qf.Values {
		v, ok, err := lookup("values."+name, path)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if q.Values == nil {
			q.Values = map[string]any{}
		}
		q.Values[name] = v
	}
	// 未直接给的金额可以由另外两项推导（unlimited=true 时不做金额推导）。
	if q.Unlimited == nil || !*q.Unlimited {
		if q.Remaining == nil && q.Total != nil && q.Used != nil {
			v := *q.Total - *q.Used
			q.Remaining = &v
		}
		if q.Used == nil && q.Total != nil && q.Remaining != nil {
			v := *q.Total - *q.Remaining
			q.Used = &v
		}
		if q.Total == nil && q.Used != nil && q.Remaining != nil {
			v := *q.Used + *q.Remaining
			q.Total = &v
		}
	}
	for _, wf := range qf.Windows {
		label := strings.TrimSpace(wf.Label)
		w := QuotaWindow{Label: label}
		v, ok, err := lookup("windows."+label+".percent", wf.Percent)
		if err != nil {
			return nil, err
		}
		if !ok {
			// optional：这一窗口没有数据就不画
			continue
		}
		if w.Percent, err = quotaFloatValue("windows."+label+".percent", wf.Percent, v); err != nil {
			return nil, err
		}
		if w.Percent != nil {
			clamped := clampPercent(*w.Percent)
			w.Percent = &clamped
		}
		if wf.Status != "" {
			v, ok, err := jsonpath.Lookup(root, wf.Status)
			if err != nil {
				return nil, fmt.Errorf("windows.%s.status: %w", label, err)
			}
			if ok && v != nil {
				w.Status, err = quotaStringValue("windows."+label+".status", wf.Status, v)
				if err != nil {
					return nil, err
				}
			}
		}
		if wf.ResetsAt != "" {
			v, ok, err := jsonpath.Lookup(root, wf.ResetsAt)
			if err != nil {
				return nil, fmt.Errorf("windows.%s.resetsAt: %w", label, err)
			}
			if ok && v != nil {
				w.ResetsAt, err = quotaStringValue("windows."+label+".resetsAt", wf.ResetsAt, v)
				if err != nil {
					return nil, err
				}
			}
		}
		q.Windows = append(q.Windows, w)
	}
	return q, nil
}

func quotaAmount(v float64, unit string) string {
	s := quotaNum(v)
	if unit == "" {
		return s
	}
	if unit == "%" {
		return s + "%"
	}
	return s + " " + unit
}

func summarizeCustomQuota(q *CustomQuota) string {
	if q == nil {
		return ""
	}
	prefix := ""
	if q.Label != "" {
		prefix = q.Label + "："
	}
	parts := []string{}
	if q.Unlimited != nil && *q.Unlimited {
		parts = append(parts, "无限")
	} else {
		if q.Remaining != nil {
			parts = append(parts, "剩余 "+quotaAmount(*q.Remaining, q.Unit))
		}
		if q.Used != nil && q.Total != nil {
			parts = append(parts, "已用 "+quotaNum(*q.Used)+" / "+quotaAmount(*q.Total, q.Unit))
		} else if q.Total != nil {
			parts = append(parts, "总额 "+quotaAmount(*q.Total, q.Unit))
		} else if q.Used != nil {
			parts = append(parts, "已用 "+quotaAmount(*q.Used, q.Unit))
		}
	}
	if q.ResetsAt != "" {
		parts = append(parts, "重置于 "+q.ResetsAt)
	}
	if len(parts) == 0 {
		return ""
	}
	return prefix + strings.Join(parts, " · ")
}
