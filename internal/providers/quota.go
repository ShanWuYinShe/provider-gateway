package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
	"providergateway/internal/upstream"
)

const (
	QuotaStatusOK          = "ok"
	QuotaStatusError       = "error"
	QuotaStatusUnsupported = "unsupported"
)

// QuotaResult is the provider-neutral shape returned by GET /v1/quota.
// Details is provider-specific and documented in README.
type QuotaResult struct {
	Provider  string        `json:"provider"`
	Type      string        `json:"type"`
	Enabled   bool          `json:"enabled"`
	Status    string        `json:"status"`
	Kind      string        `json:"kind,omitempty"`
	CheckedAt string        `json:"checkedAt"`
	Summary   string        `json:"summary,omitempty"`
	Error     string        `json:"error,omitempty"`
	Details   any           `json:"details,omitempty"`
	Metrics   []QuotaMetric `json:"metrics,omitempty"` // 归一化展示行，便于桌面端统一呈现
}

type DeepSeekQuotaDetails struct {
	Available bool                   `json:"available"`
	Balances  []DeepSeekQuotaBalance `json:"balances"`
}

type DeepSeekQuotaBalance struct {
	Currency string `json:"currency"`
	Total    string `json:"total"`
	Granted  string `json:"granted,omitempty"`
	ToppedUp string `json:"toppedUp,omitempty"`
}

type OpenCodeQuotaDetails struct {
	Meters []QuotaMeter `json:"meters"`
}

type QuotaMeter struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Status   string  `json:"status"`
	Percent  float64 `json:"percent"`
	ResetsAt string  `json:"resetsAt,omitempty"`
}

type OpenRouterQuotaDetails struct {
	IsFreeTier             bool                         `json:"isFreeTier"`
	Limit                  *float64                     `json:"limit"`
	LimitRemaining         *float64                     `json:"limitRemaining"`
	LimitReset             *string                      `json:"limitReset"`
	Usage                  float64                      `json:"usage"`
	UsageDaily             float64                      `json:"usageDaily"`
	UsageWeekly            float64                      `json:"usageWeekly"`
	UsageMonthly           float64                      `json:"usageMonthly"`
	ExpiresAt              string                       `json:"expiresAt,omitempty"`
	FreeModelDailyRequests *OpenRouterFreeDailyRequests `json:"freeModelDailyRequests,omitempty"`
	Credits                *OpenRouterCredits           `json:"credits,omitempty"`
	CreditsError           string                       `json:"creditsError,omitempty"`
}

type OpenRouterFreeDailyRequests struct {
	Used      int `json:"used"`
	Limit     int `json:"limit"`
	Remaining int `json:"remaining"`
}

type OpenRouterCredits struct {
	TotalCredits float64 `json:"totalCredits"`
	TotalUsage   float64 `json:"totalUsage"`
	Remaining    float64 `json:"remaining"`
}

type WorkBuddyQuotaDetails struct {
	Total    float64                 `json:"total"`
	Accounts []WorkBuddyQuotaAccount `json:"accounts"`
}

type WorkBuddyQuotaAccount struct {
	PackageName string  `json:"packageName"`
	Remain      float64 `json:"remain"`
	Size        float64 `json:"size"`
}

// CustomQuotaDetails 是 type=custom + quotaUrl 的响应。
// 未配 quotaFormat 时只给 httpStatus/body/raw；配了则多一个按 quotaFormat 解析好的 quota。
type CustomQuotaDetails struct {
	HTTPStatus int          `json:"httpStatus"`
	Body       any          `json:"body,omitempty"`
	Raw        string       `json:"raw,omitempty"`
	Quota      *CustomQuota `json:"quota,omitempty"`
}

func quotaResult(rt *Runtime) QuotaResult {
	enabled := rt.Cfg.IsEnabled()
	if rt.enabledFn != nil {
		enabled = rt.enabledFn()
	}
	return QuotaResult{
		Provider:  rt.Name,
		Type:      rt.Type,
		Enabled:   enabled,
		Status:    QuotaStatusOK,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

func quotaFailed(r QuotaResult, err error) QuotaResult {
	r.Status = QuotaStatusError
	r.Error = err.Error()
	r.Details = nil
	r.Summary = ""
	r.Kind = ""
	return r
}

// QueryQuota asks the upstream account API for the provider's remaining quota.
// Provider-side failures are represented in the result instead of being returned
// as errors so GET /v1/quota can report every provider independently.
func (rt *Runtime) QueryQuota(ctx context.Context) QuotaResult {
	r := quotaResult(rt)
	if rt.Type == "custom" && strings.TrimSpace(rt.Cfg.QuotaURL) == "" {
		r.Status = QuotaStatusUnsupported
		r.Error = "no quotaUrl configured for this custom provider"
		return r
	}
	if strings.TrimSpace(rt.Cfg.QuotaURL) != "" {
		// 内置预设提供 quotaUrl 时，用内置 quotaFormat 解析（用户显式配置优先）。
		// 这样所有有公开额度接口的 provider 无需手写 custom 端点即可查额度。
		return rt.queryCustomQuota(ctx, r)
	}
	switch rt.Type {
	case "deepseek":
		return rt.queryDeepSeekQuota(ctx, r)
	case "opencode-go":
		return rt.queryOpenCodeQuota(ctx, r)
	case "openai-compatible":
		if rt.isOpenRouter() {
			return rt.queryOpenRouterQuota(ctx, r)
		}
	case "workbuddy":
		return rt.queryWorkBuddyQuota(ctx, r)
	}
	r.Status = QuotaStatusUnsupported
	r.Error = "no quota adapter for this provider"
	return r
}

func (rt *Runtime) isOpenRouter() bool {
	if strings.EqualFold(rt.Name, "openrouter") {
		return true
	}
	return strings.Contains(strings.ToLower(rt.BaseURL), "openrouter.ai")
}

func quotaRequest(ctx context.Context, method, endpoint string, headers map[string]string, body []byte, out any) error {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := upstream.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, quotaBodyMessage(raw))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func quotaBodyMessage(raw []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if json.Unmarshal(raw, &payload) == nil {
		for _, s := range []string{payload.Error.Message, payload.Message, payload.Msg} {
			if s = strings.TrimSpace(s); s != "" {
				return truncateStr(s, 240)
			}
		}
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "empty response"
	}
	return truncateStr(text, 240)
}

func quotaNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// queryCustomQuota GET 用户配置的 quotaUrl。响应没有统一 schema：2xx 的
// JSON 原文放 details.body（非 JSON 放 details.raw，最多 4KB），不推断余额数值。
func (rt *Runtime) queryCustomQuota(ctx context.Context, r QuotaResult) QuotaResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rt.Cfg.QuotaURL), nil)
	if err != nil {
		return quotaFailed(r, fmt.Errorf("build quota request: %w", err))
	}
	req.Header.Set("Accept", "application/json")
	if key := rt.APIKeyValue(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
		for _, f := range customProtocolFormats(rt.Cfg.Protocols) {
			if f == registry.FormatAnthropic {
				req.Header.Set("x-api-key", key)
				req.Header.Set("anthropic-version", "2023-06-01")
				break
			}
		}
	}
	resp, err := upstream.Client.Do(req)
	if err != nil {
		return quotaFailed(r, fmt.Errorf("quota request: %w", err))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return quotaFailed(r, fmt.Errorf("read quota response: %w", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return quotaFailed(r, fmt.Errorf("quota HTTP %d: %s", resp.StatusCode, quotaBodyMessage(raw)))
	}
	details := &CustomQuotaDetails{HTTPStatus: resp.StatusCode}
	text := strings.TrimSpace(string(raw))
	if text != "" {
		var body any
		if err := json.Unmarshal(raw, &body); err == nil {
			details.Body = body
		} else {
			details.Raw = truncateStr(text, 4000)
		}
	}
	r.Status = QuotaStatusOK
	r.Kind = "custom"
	if preset, ok := config.PresetForConfig(rt.Name, rt.Cfg); ok && preset.QuotaKind != "" {
		r.Kind = preset.QuotaKind
	}
	r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（详见 details.body）", resp.StatusCode)
	if details.Body == nil && details.Raw == "" {
		r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（空响应）", resp.StatusCode)
	}
	r.Details = details
	r.Metrics = quotaMetrics(r)
	if rt.Cfg.QuotaFormat != nil {
		if details.Body == nil {
			r.Status = QuotaStatusError
			r.Error = "quotaFormat: response is not valid JSON"
			return r
		}
		q, err := parseCustomQuota(details.Body, rt.Cfg.QuotaFormat)
		if err != nil {
			r.Status = QuotaStatusError
			r.Error = "quotaFormat: " + err.Error()
			return r
		}
		details.Quota = q
		r.Metrics = quotaMetrics(r)
		r.Summary = summarizeCustomQuota(q)
		if r.Summary == "" {
			r.Summary = summarizeQuotaMetrics(r.Metrics)
		}
		if r.Summary == "" {
			r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（已按 quotaFormat 解析）", resp.StatusCode)
		}
	}
	return r
}

func (rt *Runtime) queryDeepSeekQuota(ctx context.Context, r QuotaResult) QuotaResult {
	key := rt.APIKeyValue()
	if key == "" {
		return quotaFailed(r, fmt.Errorf("deepseek api key not configured"))
	}
	base := strings.TrimRight(rt.BaseURL, "/")
	if base == "" {
		base = "https://api.deepseek.com"
	}
	var payload struct {
		IsAvailable  bool `json:"is_available"`
		BalanceInfos []struct {
			Currency        string `json:"currency"`
			TotalBalance    string `json:"total_balance"`
			GrantedBalance  string `json:"granted_balance"`
			ToppedUpBalance string `json:"topped_up_balance"`
		} `json:"balance_infos"`
	}
	if err := quotaRequest(ctx, http.MethodGet, base+"/user/balance", map[string]string{"Authorization": "Bearer " + key}, nil, &payload); err != nil {
		return quotaFailed(r, fmt.Errorf("deepseek balance: %w", err))
	}
	d := &DeepSeekQuotaDetails{Available: payload.IsAvailable, Balances: make([]DeepSeekQuotaBalance, 0, len(payload.BalanceInfos))}
	for _, b := range payload.BalanceInfos {
		d.Balances = append(d.Balances, DeepSeekQuotaBalance{Currency: b.Currency, Total: b.TotalBalance, Granted: b.GrantedBalance, ToppedUp: b.ToppedUpBalance})
	}
	r.Kind = "balance"
	r.Details = d
	r.Metrics = quotaMetrics(r)
	r.Summary = summarizeDeepSeek(d)
	return r
}

func summarizeDeepSeek(d *DeepSeekQuotaDetails) string {
	if len(d.Balances) == 0 {
		if d.Available {
			return "余额可用（无明细）"
		}
		return "余额不可用（无明细）"
	}
	parts := make([]string, 0, len(d.Balances))
	for _, b := range d.Balances {
		parts = append(parts, strings.TrimSpace(b.Currency+" "+b.Total))
	}
	suffix := "（不可用）"
	if d.Available {
		suffix = "（可用）"
	}
	return "余额 " + strings.Join(parts, " / ") + suffix
}

var openCodeQuotaMeters = []struct{ ID, Label string }{
	{"rolling", "5 小时"},
	{"weekly", "每周"},
	{"monthly", "每月"},
}

func (rt *Runtime) queryOpenCodeQuota(ctx context.Context, r QuotaResult) QuotaResult {
	key := rt.APIKeyValue()
	if key == "" {
		return quotaFailed(r, fmt.Errorf("opencode-go api key not configured"))
	}
	base := strings.TrimRight(rt.BaseURL, "/")
	if base == "" {
		base = "https://opencode.ai/inference/go"
	}
	var payload struct {
		Usage map[string]struct {
			Status   string  `json:"status"`
			Percent  float64 `json:"percent"`
			ResetsAt string  `json:"resetsAt"`
		} `json:"usage"`
	}
	if err := quotaRequest(ctx, http.MethodGet, base+"/v1/usage", map[string]string{"Authorization": "Bearer " + key}, nil, &payload); err != nil {
		return quotaFailed(r, fmt.Errorf("opencode-go usage: %w", err))
	}
	if len(payload.Usage) == 0 {
		return quotaFailed(r, fmt.Errorf("opencode-go usage: response has no usage meters"))
	}
	seen := map[string]bool{}
	meters := make([]QuotaMeter, 0, len(payload.Usage))
	add := func(id, label string) {
		m, ok := payload.Usage[id]
		if !ok {
			return
		}
		seen[id] = true
		meters = append(meters, QuotaMeter{ID: id, Label: label, Status: m.Status, Percent: m.Percent, ResetsAt: m.ResetsAt})
	}
	for _, def := range openCodeQuotaMeters {
		add(def.ID, def.Label)
	}
	var extra []string
	for id := range payload.Usage {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		add(id, id)
	}
	d := &OpenCodeQuotaDetails{Meters: meters}
	r.Kind = "usage"
	r.Details = d
	r.Metrics = quotaMetrics(r)
	r.Summary = summarizeOpenCode(d)
	return r
}

func summarizeOpenCode(d *OpenCodeQuotaDetails) string {
	parts := make([]string, 0, len(d.Meters))
	for _, m := range d.Meters {
		part := m.Label + " " + quotaNum(m.Percent) + "%"
		if m.Status == "rate-limited" {
			part += "（已限流）"
		}
		parts = append(parts, part)
	}
	return "已用 " + strings.Join(parts, " · ")
}

type openRouterKeyData struct {
	Limit                  *float64                     `json:"limit"`
	LimitRemaining         *float64                     `json:"limit_remaining"`
	LimitReset             *string                      `json:"limit_reset"`
	Usage                  float64                      `json:"usage"`
	UsageDaily             float64                      `json:"usage_daily"`
	UsageWeekly            float64                      `json:"usage_weekly"`
	UsageMonthly           float64                      `json:"usage_monthly"`
	IsFreeTier             bool                         `json:"is_free_tier"`
	ExpiresAt              string                       `json:"expires_at"`
	FreeModelDailyRequests *OpenRouterFreeDailyRequests `json:"free_model_daily_requests"`
}

type openRouterCreditsData struct {
	TotalCredits float64 `json:"total_credits"`
	TotalUsage   float64 `json:"total_usage"`
}

func (rt *Runtime) queryOpenRouterQuota(ctx context.Context, r QuotaResult) QuotaResult {
	key := rt.APIKeyValue()
	if key == "" {
		return quotaFailed(r, fmt.Errorf("openrouter api key not configured"))
	}
	base := strings.TrimRight(rt.BaseURL, "/")
	if base == "" {
		return quotaFailed(r, fmt.Errorf("openrouter base url not configured"))
	}
	headers := map[string]string{"Authorization": "Bearer " + key}
	var payload struct {
		Data openRouterKeyData `json:"data"`
	}
	if err := quotaRequest(ctx, http.MethodGet, base+"/key", headers, nil, &payload); err != nil {
		return quotaFailed(r, fmt.Errorf("openrouter key: %w", err))
	}
	k := payload.Data
	d := &OpenRouterQuotaDetails{
		IsFreeTier:             k.IsFreeTier,
		Limit:                  k.Limit,
		LimitRemaining:         k.LimitRemaining,
		LimitReset:             k.LimitReset,
		Usage:                  k.Usage,
		UsageDaily:             k.UsageDaily,
		UsageWeekly:            k.UsageWeekly,
		UsageMonthly:           k.UsageMonthly,
		ExpiresAt:              k.ExpiresAt,
		FreeModelDailyRequests: k.FreeModelDailyRequests,
	}
	var credits struct {
		Data openRouterCreditsData `json:"data"`
	}
	if err := quotaRequest(ctx, http.MethodGet, base+"/credits", headers, nil, &credits); err != nil {
		d.CreditsError = err.Error()
	} else {
		d.Credits = &OpenRouterCredits{TotalCredits: credits.Data.TotalCredits, TotalUsage: credits.Data.TotalUsage, Remaining: credits.Data.TotalCredits - credits.Data.TotalUsage}
	}
	r.Kind = "credits"
	r.Details = d
	r.Metrics = quotaMetrics(r)
	r.Summary = summarizeOpenRouter(d)
	return r
}

func summarizeOpenRouter(d *OpenRouterQuotaDetails) string {
	parts := make([]string, 0, 5)
	if d.IsFreeTier {
		parts = append(parts, "免费层")
	}
	if d.Credits != nil {
		parts = append(parts, "账户 credits 余额 $"+quotaNum(d.Credits.Remaining))
	}
	if d.LimitRemaining != nil {
		parts = append(parts, "本 key 剩余额度 $"+quotaNum(*d.LimitRemaining))
	} else if d.Limit == nil {
		parts = append(parts, "本 key 未设额度上限")
	} else {
		parts = append(parts, "本 key 额度 $"+quotaNum(*d.Limit))
	}
	parts = append(parts, "已用 $"+quotaNum(d.Usage))
	if f := d.FreeModelDailyRequests; f != nil {
		parts = append(parts, fmt.Sprintf("免费模型日请求 %d/%d", f.Remaining, f.Limit))
	}
	return strings.Join(parts, " · ")
}

func (rt *Runtime) queryWorkBuddyQuota(ctx context.Context, r QuotaResult) QuotaResult {
	if rt.wb == nil {
		return quotaFailed(r, fmt.Errorf("workbuddy provider not initialized"))
	}
	token, err := rt.wb.accessToken()
	if err != nil {
		return quotaFailed(r, fmt.Errorf("workbuddy credential: %w", err))
	}
	cred := rt.wb.cachedCredential()
	if cred == nil {
		return quotaFailed(r, fmt.Errorf("workbuddy credential unavailable"))
	}
	doQuery := func(c *wbCredential, access string) (QuotaResult, []byte, int) {
		now := time.Now()
		payload := struct {
			PageNumber               int    `json:"PageNumber"`
			PageSize                 int    `json:"PageSize"`
			ProductCode              string `json:"ProductCode"`
			Status                   []int  `json:"Status"`
			PackageEndTimeRangeBegin string `json:"PackageEndTimeRangeBegin"`
			PackageEndTimeRangeEnd   string `json:"PackageEndTimeRangeEnd"`
		}{
			PageNumber: 1, PageSize: 100, ProductCode: "p_tcaca", Status: []int{0, 3},
			PackageEndTimeRangeBegin: now.Format("2006-01-02 15:04:05"),
			PackageEndTimeRangeEnd:   now.Add(365 * 101 * 24 * time.Hour).Format("2006-01-02 15:04:05"),
		}
		body, _ := json.Marshal(payload)
		base := rt.wb.billingBaseFor(c)
		if rt.wb.quotaBaseOverride != "" {
			base = rt.wb.quotaBaseOverride
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/v2/billing/meter/get-user-resource", bytes.NewReader(body))
		if err != nil {
			return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", err)), nil, 0
		}
		for k, v := range rt.wb.commonHeaders(c) {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", "Bearer "+access)
		if c.UID != "" {
			req.Header.Set("X-User-Id", c.UID)
		}
		if c.EnterpriseID != "" {
			req.Header.Set("X-Enterprise-Id", c.EnterpriseID)
			req.Header.Set("X-Tenant-Id", c.EnterpriseID)
		}
		if c.Domain != "" {
			req.Header.Set("X-Domain", c.Domain)
		}
		resp, err := upstream.Client.Do(req)
		if err != nil {
			return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", err)), nil, 0
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", err)), nil, 0
		}
		return r, raw, resp.StatusCode
	}
	res, raw, status := doQuery(cred, token)
	if status == 0 {
		return res
	}
	if status == http.StatusUnauthorized {
		refreshed, rerr := rt.wb.refreshAfterUnauthorized(cred.AccessToken)
		if rerr != nil {
			return quotaFailed(r, rerr)
		}
		res, raw, status = doQuery(refreshed, refreshed.AccessToken)
		if status == 0 {
			return res
		}
	}
	env, envErr := parseEnvelope(raw)
	if envErr != nil {
		if status != http.StatusOK {
			return quotaFailed(r, fmt.Errorf("workbuddy billing: HTTP %d: %s", status, quotaBodyMessage(raw)))
		}
		return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", envErr))
	}
	if status != http.StatusOK || env.Code != 0 {
		return quotaFailed(r, fmt.Errorf("workbuddy billing: HTTP %d: %s", status, truncateStr(env.Msg, 240)))
	}
	d := &WorkBuddyQuotaDetails{Accounts: []WorkBuddyQuotaAccount{}}
	response := asStringMap(env.Data["Response"])
	inner := asStringMap(response["Data"])
	accounts, _ := inner["Accounts"].([]any)
	for _, it := range accounts {
		a := asStringMap(it)
		if a == nil {
			continue
		}
		n := func(key string) float64 { v, _ := numField(a, key); return v }
		size, cycleRemain, cycleUsed, capacityRemain, remainCycles := n("CycleCapacitySize"), n("CycleCapacityRemain"), n("CycleCapacityUsed"), n("CapacityRemain"), n("RemainCycles")
		var remain, totalSize float64
		if size > 0 {
			remain = cycleRemain + remainCycles*size
			totalSize = size * (1 + remainCycles)
		} else if cycleRemain > 0 || cycleUsed > 0 {
			remain = cycleRemain
		} else {
			remain = capacityRemain
			totalSize, _ = numField(a, "CapacitySize")
		}
		if remain < 0 {
			remain = 0
		}
		d.Total += remain
		d.Accounts = append(d.Accounts, WorkBuddyQuotaAccount{PackageName: strField(a, "PackageName"), Remain: remain, Size: totalSize})
	}
	r.Kind = "credits"
	r.Details = d
	r.Metrics = quotaMetrics(r)
	r.Summary = summarizeWorkBuddy(d)
	return r
}

func summarizeWorkBuddy(d *WorkBuddyQuotaDetails) string {
	return fmt.Sprintf("剩余积分 %s（%d 个包）", quotaNum(d.Total), len(d.Accounts))
}
