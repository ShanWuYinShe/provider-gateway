package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"providergateway/internal/upstream"
)

const (
	CheckinStatusClaimed    = "claimed"
	CheckinStatusAlready    = "already"
	CheckinStatusInactive   = "inactive"
	CheckinStatusIneligible = "ineligible"
	CheckinStatusPending    = "pending"

	wbCheckinStatusPath = "/v2/billing/meter/checkin-activity-status"
	wbCheckinClaimPath  = "/v2/billing/meter/daily-checkin"
	wbCheckinBodyLimit  = 1 << 20
)

// CheckinResult 是一次 WorkBuddy 每日签到操作的结果。
// Status 为 claimed / already / inactive / ineligible / pending；
// 网络、鉴权、协议或上游业务错误通过 error 返回。
type CheckinResult struct {
	Provider    string  `json:"provider,omitempty"`
	Status      string  `json:"status"`
	Credit      float64 `json:"credit,omitempty"`
	DailyCredit float64 `json:"dailyCredit,omitempty"`
	StreakDays  int     `json:"streakDays,omitempty"`
	Message     string  `json:"message,omitempty"`
}

// Checkin 执行一次 WorkBuddy 每日签到：先查活动状态，确认活动开启且今天未签后再领取。
// 非 WorkBuddy 渠道不支持该能力，会返回明确错误。
func (rt *Runtime) Checkin(ctx context.Context) (CheckinResult, error) {
	if rt == nil {
		return CheckinResult{}, fmt.Errorf("workbuddy daily check-in: nil runtime")
	}
	if rt.Type != "workbuddy" || rt.wb == nil {
		return CheckinResult{}, fmt.Errorf("provider %s does not support WorkBuddy daily check-in", rt.Name)
	}
	res, err := rt.wb.checkin(ctx)
	res.Provider = rt.Name
	return res, err
}

type wbCheckinActivity struct {
	Active         bool
	TodayCheckedIn bool
	StreakDays     int
	DailyCredit    float64
	TodayCredit    float64
	Message        string
}

type wbCheckinHTTPResponse struct {
	StatusCode int
	Body       []byte
}

type wbCheckinJSON struct {
	Code    int
	HasCode bool
	Msg     string
	Data    map[string]any
}

func (p *workBuddyProvider) checkin(ctx context.Context) (CheckinResult, error) {
	status, err := p.readCheckinStatus(ctx)
	if err != nil {
		return CheckinResult{}, fmt.Errorf("query check-in status: %w", err)
	}
	if !status.Active {
		return CheckinResult{
			Status:      CheckinStatusInactive,
			DailyCredit: status.DailyCredit,
			Message:     orDefault(status.Message, "check-in activity is not active"),
		}, nil
	}
	if status.TodayCheckedIn {
		return CheckinResult{
			Status:      CheckinStatusAlready,
			Credit:      status.TodayCredit,
			DailyCredit: status.DailyCredit,
			StreakDays:  status.StreakDays,
			Message:     orDefault(status.Message, "already checked in today"),
		}, nil
	}

	resp, err := p.checkinPost(ctx, wbCheckinClaimPath)
	if err != nil {
		return CheckinResult{}, fmt.Errorf("claim daily check-in: %w", err)
	}
	res, err := p.parseCheckinClaim(ctx, resp, status)
	if err != nil {
		return CheckinResult{}, fmt.Errorf("claim daily check-in: %w", err)
	}
	if res.Status == CheckinStatusAlready {
		if res.Credit == 0 {
			res.Credit = status.TodayCredit
		}
		if res.StreakDays == 0 {
			res.StreakDays = status.StreakDays
		}
	}
	if res.DailyCredit == 0 {
		res.DailyCredit = status.DailyCredit
	}
	return res, nil
}

func (p *workBuddyProvider) readCheckinStatus(ctx context.Context) (wbCheckinActivity, error) {
	resp, err := p.checkinPost(ctx, wbCheckinStatusPath)
	if err != nil {
		return wbCheckinActivity{}, err
	}
	fields, err := parseWBCheckinJSON(resp.Body)
	if err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return wbCheckinActivity{}, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return wbCheckinActivity{}, fmt.Errorf("response is not valid JSON: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return wbCheckinActivity{}, wbCheckinResponseError(resp.StatusCode, fields)
	}
	if fields.HasCode && fields.Code != 0 {
		return wbCheckinActivity{}, wbCheckinResponseError(resp.StatusCode, fields)
	}
	active, okActive := wbBoolField(fields.Data, "active")
	today, okToday := wbBoolField(fields.Data, "today_checked_in", "todayCheckedIn")
	if !okActive || !okToday {
		return wbCheckinActivity{}, fmt.Errorf("response is missing boolean active or today_checked_in")
	}
	return wbCheckinActivity{
		Active:         active,
		TodayCheckedIn: today,
		StreakDays:     wbOptionalInt(fields.Data, "streak_days", "streakDays"),
		DailyCredit:    wbOptionalNumber(fields.Data, "daily_credit", "dailyCredit"),
		TodayCredit:    wbOptionalNumber(fields.Data, "today_credit", "todayCredit"),
		Message:        wbCleanMessage(wbCheckinMessageFromMap(fields.Data)),
	}, nil
}

func (p *workBuddyProvider) parseCheckinClaim(ctx context.Context, resp wbCheckinHTTPResponse, prior wbCheckinActivity) (CheckinResult, error) {
	fields, err := parseWBCheckinJSON(resp.Body)
	if err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return CheckinResult{}, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return CheckinResult{}, fmt.Errorf("response is not valid JSON: %w", err)
	}
	if res, ok := classifyWBCheckinRefusal(fields); ok {
		return res, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckinResult{}, wbCheckinResponseError(resp.StatusCode, fields)
	}
	if fields.HasCode && fields.Code != 0 {
		return CheckinResult{}, wbCheckinResponseError(resp.StatusCode, fields)
	}

	credit, creditPresent, creditValid := wbFieldNumber(fields.Data, "credit")
	if !creditPresent {
		credit, creditPresent, creditValid = wbFieldNumber(fields.Data, "today_credit", "todayCredit", "daily_credit", "dailyCredit")
	}
	if creditPresent && creditValid && credit >= 0 {
		return CheckinResult{
			Status:      CheckinStatusClaimed,
			Credit:      credit,
			DailyCredit: prior.DailyCredit,
			StreakDays:  wbOptionalInt(fields.Data, "streak_days", "streakDays"),
			Message:     orDefault(wbCheckinMessage(fields), "check-in claimed"),
		}, nil
	}

	// 成功的领取响应在部分版本里没有 {code,data} 信封，甚至只返回 null/空对象。
	// 这时回查权威状态：只有确实变为今日已签，才把本次视为领取成功。
	fresh, statusErr := p.readCheckinStatus(ctx)
	if statusErr != nil {
		return CheckinResult{}, statusErr
	}
	if fresh.TodayCheckedIn {
		return CheckinResult{
			Status:      CheckinStatusClaimed,
			Credit:      fresh.TodayCredit,
			DailyCredit: fresh.DailyCredit,
			StreakDays:  fresh.StreakDays,
			Message:     orDefault(wbCheckinMessage(fields), "check-in claimed"),
		}, nil
	}
	return CheckinResult{}, fmt.Errorf("response did not contain credit and status is still unchecked")
}

func classifyWBCheckinRefusal(fields wbCheckinJSON) (CheckinResult, bool) {
	msg := wbCleanMessage(wbCheckinMessage(fields))
	lower := strings.ToLower(msg)
	if wbContainsAny(lower, "请求处理中", "processing", "in progress") {
		return CheckinResult{Status: CheckinStatusPending, Message: msg}, true
	}
	if fields.Code == 1003 ||
		wbContainsAny(lower, "活动未开启", "未开放", "未开始", "已结束", "已过期", "not started", "not active", "expired", "ended") {
		return CheckinResult{Status: CheckinStatusInactive, Message: msg}, true
	}
	if fields.Code == 1002 ||
		wbContainsAny(lower, "不符合", "无资格", "不可参与", "not eligible", "ineligible") {
		return CheckinResult{Status: CheckinStatusIneligible, Message: msg}, true
	}
	if !wbContainsAny(lower, "失败", "fail", "不支持", "invalid") &&
		(wbContainsAny(lower, "已签到", "已签过", "签过", "already") || fields.Code == 1001) {
		return CheckinResult{Status: CheckinStatusAlready, Message: msg}, true
	}
	return CheckinResult{}, false
}

func (p *workBuddyProvider) checkinPost(ctx context.Context, path string) (wbCheckinHTTPResponse, error) {
	token, err := p.accessToken()
	if err != nil {
		return wbCheckinHTTPResponse{}, err
	}
	cred := p.cachedCredential()
	if cred == nil {
		cred, err = p.credential()
		if err != nil {
			return wbCheckinHTTPResponse{}, err
		}
	}

	paths := []string{path}
	if cred.region() == "global" && strings.HasPrefix(path, "/v2/") {
		// 国际版历史版本优先无 /v2 前缀；404 时再回落到当前 /v2 路径的反向兼容。
		paths = append(paths, strings.TrimPrefix(path, "/v2"))
	}
	var last wbCheckinHTTPResponse
	for i, pth := range paths {
		resp, err := p.doCheckinPost(ctx, cred, token, pth)
		if err != nil {
			return wbCheckinHTTPResponse{}, err
		}
		if wbCheckinUnauthorized(resp) {
			refreshed, refreshErr := p.refreshAfterUnauthorized(token)
			if refreshErr != nil {
				return wbCheckinHTTPResponse{}, refreshErr
			}
			cred = refreshed
			token = refreshed.AccessToken
			resp, err = p.doCheckinPost(ctx, cred, token, pth)
			if err != nil {
				return wbCheckinHTTPResponse{}, err
			}
		}
		if resp.StatusCode == http.StatusNotFound && i+1 < len(paths) {
			last = resp
			continue
		}
		return resp, nil
	}
	return last, nil
}

func (p *workBuddyProvider) doCheckinPost(ctx context.Context, cred *wbCredential, token, path string) (wbCheckinHTTPResponse, error) {
	base := p.billingBaseFor(cred)
	if p.checkinBaseOverride != "" {
		base = p.checkinBaseOverride
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, strings.NewReader("{}"))
	if err != nil {
		return wbCheckinHTTPResponse{}, err
	}
	for k, v := range p.commonHeaders(cred) {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if cred.UID != "" {
		req.Header.Set("X-User-Id", cred.UID)
	}
	if cred.EnterpriseID != "" {
		req.Header.Set("X-Enterprise-Id", cred.EnterpriseID)
		req.Header.Set("X-Tenant-Id", cred.EnterpriseID)
	}
	if cred.Domain != "" {
		req.Header.Set("X-Domain", cred.Domain)
	}
	resp, err := upstream.Client.Do(req)
	if err != nil {
		return wbCheckinHTTPResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, wbCheckinBodyLimit+1))
	if err != nil {
		return wbCheckinHTTPResponse{}, err
	}
	if len(raw) > wbCheckinBodyLimit {
		return wbCheckinHTTPResponse{}, fmt.Errorf("response exceeds 1 MiB")
	}
	return wbCheckinHTTPResponse{StatusCode: resp.StatusCode, Body: raw}, nil
}

func wbCheckinUnauthorized(resp wbCheckinHTTPResponse) bool {
	if resp.StatusCode == http.StatusUnauthorized {
		return true
	}
	return resp.StatusCode == http.StatusOK && isWbUnauthorized(nil, resp.StatusCode, resp.Body)
}

func parseWBCheckinJSON(raw []byte) (wbCheckinJSON, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return wbCheckinJSON{}, err
	}
	if root == nil {
		return wbCheckinJSON{}, fmt.Errorf("JSON root is null")
	}
	out := wbCheckinJSON{Data: root, Msg: wbCheckinMessageFromMap(root)}
	if _, exists := root["code"]; exists {
		code, ok := numField(root, "code")
		if !ok || math.IsNaN(code) || math.IsInf(code, 0) || code != math.Trunc(code) {
			return wbCheckinJSON{}, fmt.Errorf("code is not an integer")
		}
		out.Code, out.HasCode = int(code), true
	}
	if data := asStringMap(root["data"]); data != nil {
		out.Data = data
	}
	return out, nil
}

func wbCheckinMessage(fields wbCheckinJSON) string {
	if msg := wbCleanMessage(fields.Msg); msg != "" {
		return msg
	}
	return wbCleanMessage(wbCheckinMessageFromMap(fields.Data))
}

func wbCheckinMessageFromMap(m map[string]any) string {
	if m == nil {
		return ""
	}
	if msg := strField(m, "msg"); msg != "" {
		return msg
	}
	return strField(m, "message")
}

func wbCheckinResponseError(statusCode int, fields wbCheckinJSON) error {
	msg := wbCleanMessage(wbCheckinMessage(fields))
	if msg == "" {
		msg = http.StatusText(statusCode)
	}
	if fields.HasCode && fields.Code != 0 {
		return fmt.Errorf("HTTP %d (code %d): %s", statusCode, fields.Code, msg)
	}
	return fmt.Errorf("HTTP %d: %s", statusCode, msg)
}

func wbBoolField(m map[string]any, keys ...string) (bool, bool) {
	if m == nil {
		return false, false
	}
	for _, key := range keys {
		raw, exists := m[key]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			return v, true
		case json.Number:
			if v.String() == "0" || v.String() == "1" {
				return v.String() == "1", true
			}
			return false, false
		case float64:
			if v == 0 || v == 1 {
				return v == 1, true
			}
			return false, false
		default:
			return false, false
		}
	}
	return false, false
}

func wbOptionalNumber(m map[string]any, keys ...string) float64 {
	v, _, ok := wbFieldNumber(m, keys...)
	if !ok || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func wbFieldNumber(m map[string]any, keys ...string) (value float64, present, valid bool) {
	if m == nil {
		return 0, false, false
	}
	for _, key := range keys {
		if _, exists := m[key]; !exists {
			continue
		}
		n, ok := numField(m, key)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, true, false
		}
		return n, true, true
	}
	return 0, false, false
}

func wbOptionalInt(m map[string]any, keys ...string) int {
	n, _, ok := wbFieldNumber(m, keys...)
	if !ok || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) || n > float64(math.MaxInt32) {
		return 0
	}
	return int(n)
}

func wbContainsAny(lower string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func wbCleanMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	if idx := strings.IndexAny(msg, "\r\n"); idx >= 0 {
		msg = strings.TrimSpace(msg[:idx])
	}
	return truncateStr(msg, 200)
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
