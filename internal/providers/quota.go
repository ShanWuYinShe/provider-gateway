package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	QuotaStatusNoKey       = "no_key"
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

// CustomQuotaDetails 是 type=custom + quotaUrl 的响应。
// 未配 quotaFormat 时只给 httpStatus/body/raw；配了则多一个按 quotaFormat 解析好的 quota。
type CustomQuotaDetails struct {
	HTTPStatus int          `json:"httpStatus"`
	Body       any          `json:"body,omitempty"`
	Raw        string       `json:"raw,omitempty"`
	Quota      *CustomQuota `json:"quota,omitempty"`
}

func quotaMissingKey(r QuotaResult, name string) QuotaResult {
	r.Status = QuotaStatusNoKey
	r.Error = name + " api key not configured"
	r.Details = nil
	r.Summary = ""
	r.Kind = ""
	r.Metrics = nil
	return r
}

func quotaResult(rt *Runtime) QuotaResult {
	enabled := rt.currentConfig().IsEnabled()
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
	r.Metrics = nil
	return r
}

// QueryQuota asks the upstream account API for the provider's remaining quota.
// Provider-side failures are represented in the result instead of being returned
// as errors so GET /v1/quota can report every provider independently.
func (rt *Runtime) QueryQuota(ctx context.Context) QuotaResult {
	r := quotaResult(rt)
	// WorkBuddy 由代码解析桌面登录态与积分包；公开 API 渠道统一走 quotaUrl + quotaFormat。
	if rt.Type == "workbuddy" {
		return rt.queryWorkBuddyQuota(ctx, r)
	}
	// 未配置上游密钥时直接给出「未设置密钥」，而不是请求上游拿到认证失败。
	// 无鉴权的自定义端点没有 API Key 概念。
	cfg := rt.currentConfig()
	preset, isPreset := config.PresetForConfig(rt.Name, cfg)
	requiresKey := isPreset && preset.APIKeyEnv != "" || len(rt.KeyEnvs) > 0
	if requiresKey && rt.APIKeyValue() == "" {
		return quotaMissingKey(r, rt.Name)
	}
	quotaURL := strings.TrimSpace(cfg.QuotaURL)
	quotaFormat := cfg.QuotaFormat
	if isPreset {
		if quotaURL == "" {
			quotaURL = preset.QuotaURL
		}
		// 内置预设的绝对额度 URL 跟随用户自定义 BaseURL（代理/测试服务）。
		if rt.BaseURL != "" && strings.HasPrefix(quotaURL, preset.BaseURL) &&
			!strings.EqualFold(strings.TrimRight(rt.BaseURL, "/"), strings.TrimRight(preset.BaseURL, "/")) {
			quotaURL = strings.TrimRight(rt.BaseURL, "/") + strings.TrimPrefix(preset.QuotaURL, strings.TrimRight(preset.BaseURL, "/"))
		}
		if quotaFormat == nil {
			quotaFormat = preset.QuotaFormat
		}
	}
	if quotaURL == "" {
		r.Status = QuotaStatusUnsupported
		r.Error = "no quotaUrl configured for this provider"
		return r
	}
	clone := *rt
	clone.Cfg = cfg
	clone.Cfg.QuotaURL = quotaURL
	clone.Cfg.QuotaFormat = quotaFormat
	clone.cfgState = &runtimeConfig{pc: clone.Cfg}
	return clone.queryCustomQuota(ctx, r)
}

// queryWorkBuddyQuota 是唯一需要代码解析桌面登录态与积分包的 provider。
func (rt *Runtime) queryWorkBuddyQuota(ctx context.Context, r QuotaResult) QuotaResult {
	if rt.wb == nil {
		return quotaFailed(r, fmt.Errorf("workbuddy provider not initialized"))
	}
	cred, err := rt.wb.credential()
	if err != nil {
		return quotaFailed(r, fmt.Errorf("workbuddy credential: %w", err))
	}
	access, err := rt.wb.accessToken()
	if err != nil {
		return quotaFailed(r, fmt.Errorf("workbuddy credential: %w", err))
	}
	doQuery := func(c *wbCredential, token string) (int, []byte, error) {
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
			return 0, nil, err
		}
		for k, v := range rt.wb.commonHeaders(c) {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", "Bearer "+token)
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
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, raw, err
	}
	status, raw, err := doQuery(cred, access)
	if err != nil {
		return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", err))
	}
	if status == http.StatusUnauthorized {
		refreshed, rerr := rt.wb.refreshAfterUnauthorized(cred.AccessToken)
		if rerr != nil {
			return quotaFailed(r, rerr)
		}
		status, raw, err = doQuery(refreshed, refreshed.AccessToken)
		if err != nil {
			return quotaFailed(r, fmt.Errorf("workbuddy billing: %w", err))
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
	response := asStringMap(env.Data["Response"])
	inner := asStringMap(response["Data"])
	accounts, _ := inner["Accounts"].([]any)
	var total float64
	count := 0
	for _, it := range accounts {
		a := asStringMap(it)
		if a == nil {
			continue
		}
		n := func(key string) float64 { v, _ := numField(a, key); return v }
		size, cycleRemain, cycleUsed, capacityRemain, remainCycles := n("CycleCapacitySize"), n("CycleCapacityRemain"), n("CycleCapacityUsed"), n("CapacityRemain"), n("RemainCycles")
		var remain float64
		if size > 0 {
			remain = cycleRemain + remainCycles*size
		} else if cycleRemain > 0 || cycleUsed > 0 {
			remain = cycleRemain
		} else {
			remain = capacityRemain
		}
		if remain < 0 {
			remain = 0
		}
		total += remain
		count++
	}
	r.Kind = "credits"
	r.Summary = fmt.Sprintf("剩余积分 %s（%d 个包）", quotaNum(total), count)
	r.Metrics = []QuotaMetric{{Label: "剩余积分", Kind: "remaining", Text: "剩余 " + quotaNum(total)}}
	return r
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

// quotaAuthStyle 归一化额度查询的鉴权头写法：
// bearer（默认，Authorization: Bearer <key>）、raw（Authorization: <key>）、auto（bearer 失败再试 raw）。
func quotaAuthStyle(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "raw":
		return "raw"
	case "auto":
		return "auto"
	default:
		return "bearer"
	}
}

// quotaAuthStyles 返回实际要尝试的鉴权写法顺序。
func quotaAuthStyles(style string) []string {
	if style == "auto" {
		return []string{"bearer", "raw"}
	}
	return []string{style}
}

// quotaRequest 发起一次额度查询请求；style 决定 Authorization 头的写法。
func (rt *Runtime) quotaRequest(ctx context.Context, cfg config.ProviderConfig, style string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(cfg.QuotaURL), nil)
	if err != nil {
		return 0, nil, fmt.Errorf("build quota request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if key := rt.APIKeyValue(); key != "" {
		if style == "raw" {
			req.Header.Set("Authorization", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		for _, f := range customProtocolFormats(cfg.Protocols) {
			if f == registry.FormatAnthropic {
				req.Header.Set("x-api-key", key)
				req.Header.Set("anthropic-version", "2023-06-01")
				break
			}
		}
	}
	resp, err := upstream.Client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("quota request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read quota response: %w", err)
	}
	return resp.StatusCode, raw, nil
}

// quotaAttemptFailed 判断这次请求是不是真的失败了：
// 非 2xx，或响应体带 success:false 的业务错误。auto 模式只有在这里成立时才换写法重试，
// 否则一次正常的 2xx 响应（正文里偶然出现 token 等字样）会被误判成失败并丢掉结果。
func quotaAttemptFailed(status int, raw []byte) bool {
	if status < 200 || status >= 300 {
		return true
	}
	var body any
	if json.Unmarshal(raw, &body) != nil {
		return false
	}
	return quotaBusinessError(body) != ""
}

// quotaLooksLikeAuthFailure 判断这次失败是不是鉴权问题（auto 模式据此换一种写法重试）。
func quotaLooksLikeAuthFailure(status int, raw []byte) bool {
	if status == 401 || status == 403 {
		return true
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return false
	}
	switch fmt.Sprint(body["code"]) {
	case "1000", "1001", "1002", "401", "403", "40101":
		return true
	}
	msg := strings.ToLower(fmt.Sprint(body["msg"]) + " " + fmt.Sprint(body["message"]) + " " + fmt.Sprint(body["error"]))
	for _, k := range []string{"身份验证", "鉴权", "认证", "未授权", "api key", "apikey", "token", "unauthorized"} {
		if strings.Contains(msg, k) {
			return true
		}
	}
	return false
}

// quotaBusinessError 识别 HTTP 200 里的业务错误标记：
// 有些厂商（如智谱开放平台监控接口）鉴权失败也返回 200 + {"code":1000,"success":false}。
func quotaBusinessError(body any) string {
	m, ok := body.(map[string]any)
	if !ok {
		return ""
	}
	success, ok := m["success"].(bool)
	if !ok || success {
		return ""
	}
	msg := ""
	if v, ok := m["msg"].(string); ok && strings.TrimSpace(v) != "" {
		msg = strings.TrimSpace(v)
	} else if v, ok := m["message"].(string); ok && strings.TrimSpace(v) != "" {
		msg = strings.TrimSpace(v)
	}
	code := ""
	if v, ok := m["code"]; ok {
		code = strings.TrimSpace(fmt.Sprint(v))
	}
	switch {
	case msg != "" && code != "":
		return msg + " (code " + code + ")"
	case msg != "":
		return msg
	case code != "":
		return "code " + code
	}
	return "success=false"
}

// queryCustomQuota GET 用户配置的 quotaUrl，并按 quotaFormat 归一化展示。
// 未配 quotaFormat 时只给 httpStatus/body/raw，不推断余额数值。
func (rt *Runtime) queryCustomQuota(ctx context.Context, r QuotaResult) QuotaResult {
	cfg := rt.currentConfig()
	styles := quotaAuthStyles(quotaAuthStyle(cfg.QuotaAuth))
	status := 0
	var raw []byte
	for i, style := range styles {
		st, body, err := rt.quotaRequest(ctx, cfg, style)
		if err != nil {
			return quotaFailed(r, err)
		}
		status, raw = st, body
		// auto 模式：这次真的失败、且像是鉴权问题，才换一种写法再试一次。
		if i < len(styles)-1 && quotaAttemptFailed(status, raw) && quotaLooksLikeAuthFailure(status, raw) {
			continue
		}
		break
	}
	if status < 200 || status >= 300 {
		return quotaFailed(r, fmt.Errorf("quota HTTP %d: %s", status, quotaBodyMessage(raw)))
	}
	details := &CustomQuotaDetails{HTTPStatus: status}
	text := strings.TrimSpace(string(raw))
	if text != "" {
		var body any
		if err := json.Unmarshal(raw, &body); err == nil {
			details.Body = body
		} else {
			details.Raw = truncateStr(text, 4000)
		}
	}
	// 业务错误：HTTP 200 但响应体带失败标记（如智谱 {"code":1000,"success":false}）。
	if msg := quotaBusinessError(details.Body); msg != "" {
		r.Status = QuotaStatusError
		r.Error = "quota endpoint error: " + msg
		r.Details = details
		return r
	}
	r.Status = QuotaStatusOK
	r.Kind = "custom"
	if preset, ok := config.PresetForConfig(rt.Name, cfg); ok && preset.QuotaKind != "" {
		r.Kind = preset.QuotaKind
	}
	r.Details = details
	if qf := cfg.QuotaFormat; qf != nil {
		if details.Body == nil {
			r.Status = QuotaStatusError
			r.Error = "quotaFormat: response is not valid JSON"
			return r
		}
		q, err := parseCustomQuota(details.Body, qf)
		if err != nil {
			r.Status = QuotaStatusError
			r.Error = "quotaFormat: " + err.Error()
			r.Details = details
			return r
		}
		details.Quota = q
		r.Metrics = quotaMetrics(r)
		if len(q.Windows) > 0 {
			r.Summary = quotaWindowsSummary(q.Label, r.Metrics)
		} else {
			r.Summary = summarizeCustomQuota(q)
		}
		if r.Summary == "" {
			r.Summary = summarizeQuotaMetrics(r.Metrics)
		}
		if r.Summary == "" && q.Compact {
			r.Summary = "剩余额度未设置"
		}
		if r.Summary == "" {
			r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（已按 quotaFormat 解析）", status)
		}
		return r
	}
	r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（详见 details.body）", status)
	if details.Body == nil && details.Raw == "" {
		r.Summary = fmt.Sprintf("额度端点返回 HTTP %d（空响应）", status)
	}
	r.Metrics = quotaMetrics(r)
	return r
}
