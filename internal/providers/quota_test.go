package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"providergateway/internal/config"
)

func quotaRT(name, typ, base, key string) *Runtime {
	pc := config.ProviderConfig{Type: typ, BaseURL: base, APIKey: key}
	return &Runtime{Name: name, Type: typ, BaseURL: base, Cfg: pc, KeyEnvs: pc.KeyEnvs(name)}
}

func assertCustomQuota(t *testing.T, res QuotaResult) *CustomQuota {
	t.Helper()
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Quota == nil {
		t.Fatalf("expected parsed CustomQuota, got %#v", res.Details)
	}
	return d.Quota
}

func TestDeepSeekQuota(t *testing.T) {
	var path string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if got := r.Header.Get("Authorization"); got != "Bearer ds-test" {
			t.Errorf("deepseek auth = %q", got)
		}
		io.WriteString(w, `{"is_available":false,`+"\n"+`"balance_infos":[{"currency":"CNY","total_balance":"-0.14","granted_balance":"0.00","topped_up_balance":"-0.14"}]}`)
	}))
	defer up.Close()
	rt := quotaRT("deepseek", "deepseek", up.URL, "ds-test")
	rt.Cfg = config.ApplyPreset("deepseek", rt.Cfg)
	rt.Cfg.QuotaFormat = config.BuiltinPresets["deepseek"].QuotaFormat
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "balance" || res.Provider != "deepseek" || res.Type != "deepseek" || !res.Enabled {
		t.Fatalf("deepseek result = %+v", res)
	}
	if path != "/user/balance" {
		t.Fatalf("deepseek path = %q", path)
	}
	if res.Error != "" || res.CheckedAt == "" {
		t.Fatalf("unexpected error/checkedAt: %+v", res)
	}
	if _, err := time.Parse(time.RFC3339, res.CheckedAt); err != nil {
		t.Fatalf("checkedAt not RFC3339: %v", err)
	}
	q := assertCustomQuota(t, res)
	if q.Remaining == nil || *q.Remaining != -0.14 || q.Unit != "CNY" {
		t.Fatalf("parsed quota = %+v", q)
	}
	if !strings.Contains(res.Summary, "-0.14 CNY") {
		t.Fatalf("summary = %q", res.Summary)
	}
	if len(res.Metrics) != 1 || res.Metrics[0].Text != "剩余 -0.14 CNY" {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
}

func TestOpenCodeGoQuota(t *testing.T) {
	var path, auth string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		io.WriteString(w, `{"usage":{`+"\n"+`"rolling":{"status":"ok","percent":5,"resetsAt":"2026-12-17T22:18:28.000Z"},`+"\n"+`"weekly":{"status":"rate-limited","percent":100,"resetsAt":"2026-12-21T00:00:00.000Z"},`+"\n"+`"monthly":{"status":"ok","percent":55,"resetsAt":"2027-01-08T13:35:35.000Z"}}}`)
	}))
	defer up.Close()
	rt := quotaRT("opencode-go", "opencode-go", up.URL, "oc-test")
	rt.Cfg = config.ApplyPreset("opencode-go", rt.Cfg)
	rt.Cfg.QuotaFormat = config.BuiltinPresets["opencode-go"].QuotaFormat
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "usage" {
		t.Fatalf("opencode result = %+v", res)
	}
	if path != "/v1/usage" || auth != "Bearer oc-test" {
		t.Fatalf("path=%q auth=%q", path, auth)
	}
	q := assertCustomQuota(t, res)
	if len(q.Windows) != 3 || q.Windows[0].Label != "5 小时" || q.Windows[0].Percent == nil || *q.Windows[0].Percent != 5 ||
		q.Windows[1].Status != "rate-limited" || q.Windows[1].ResetsAt != "2026-12-21T00:00:00.000Z" {
		t.Fatalf("window values = %+v", q.Windows)
	}
	if len(res.Metrics) != 3 || res.Metrics[0].Kind != "window" || res.Metrics[0].Text != "已用 5%" ||
		res.Metrics[1].Status != "rate-limited" || res.Metrics[1].Percent == nil || *res.Metrics[1].Percent != 100 {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
	if !strings.Contains(res.Summary, "5 小时 已用 5%") || !strings.Contains(res.Summary, "每周 已用 100%（已限流）") || !strings.Contains(res.Summary, "每月 已用 55%") {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestOpenRouterQuota(t *testing.T) {
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer or-test" {
			t.Errorf("openrouter auth = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/key":
			io.WriteString(w, `{"data":{"limit":null,"limit_remaining":null,"limit_reset":null,"usage":0.05,"usage_daily":0.01,"usage_weekly":0.02,"usage_monthly":0.05,"is_free_tier":true,"expires_at":"2027-01-09T12:57:00.002Z","free_model_daily_requests":{"used":3,"limit":50,"remaining":47}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	rt := quotaRT("openrouter", "custom", up.URL, "or-test")
	rt.Cfg.QuotaURL = up.URL + "/key"
	rt.Cfg.QuotaFormat = config.BuiltinPresets["openrouter"].QuotaFormat
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "credits" {
		t.Fatalf("openrouter result = %+v", res)
	}
	if len(paths) != 1 || paths[0] != "/key" {
		t.Fatalf("paths = %v", paths)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Quota == nil || d.Quota.Remaining != nil {
		t.Fatalf("unexpected remaining when limit is null: %+v", res.Details)
	}
	if len(res.Metrics) != 1 || res.Metrics[0].Text != "剩余额度未设置" {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
}

func TestQuotaUnsupportedAndMissingKey(t *testing.T) {
	rt := quotaRT("custom", "openai-compatible", "https://example.com/v1", "x")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusUnsupported || res.Error == "" {
		t.Fatalf("unsupported result = %+v", res)
	}
	ds := quotaRT("deepseek", "deepseek", "http://127.0.0.1:1", "")
	res = ds.QueryQuota(context.Background())
	if res.Status != QuotaStatusNoKey || !strings.Contains(strings.ToLower(res.Error), "api key") {
		t.Fatalf("missing-key result = %+v", res)
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer up.Close()
	oc := quotaRT("opencode-go", "opencode-go", up.URL, "bad")
	oc.Cfg = config.ApplyPreset("opencode-go", oc.Cfg)
	oc.Cfg.QuotaFormat = config.BuiltinPresets["opencode-go"].QuotaFormat
	res = oc.QueryQuota(context.Background())
	if res.Status != QuotaStatusError || !strings.Contains(res.Error, "HTTP 401") || !strings.Contains(res.Error, "bad key") {
		t.Fatalf("upstream error result = %+v", res)
	}
}

func TestQuotaFormatCompactAndNoKey(t *testing.T) {
	// 紧凑模式把日/周/月窗口合成一行，不堆叠多张卡片。
	rt := quotaRT("opencode-go", "opencode-go", "http://127.0.0.1:1", "k")
	rt.Cfg.QuotaURL = "http://127.0.0.1:1/v1/usage"
	res := quotaMetrics(QuotaResult{Details: &CustomQuotaDetails{Quota: &CustomQuota{
		Label: "OpenCode Go 用量", Compact: true,
		Values: map[string]any{"5小时": 5.0, "每周": 100.0, "每月": 55.0},
	}}})
	if len(res) != 1 || !strings.Contains(res[0].Text, "5小时 5%") || !strings.Contains(res[0].Text, "每月 55%") {
		t.Fatalf("compact metrics = %+v", res)
	}
	// 未设置密钥时不请求上游，返回 no_key 状态。
	ds := quotaRT("deepseek", "deepseek", "http://127.0.0.1:1", "")
	ds.Cfg = config.ApplyPreset("deepseek", ds.Cfg)
	out := ds.QueryQuota(context.Background())
	if out.Status != QuotaStatusNoKey || out.Details != nil || !strings.Contains(strings.ToLower(out.Error), "api key") {
		t.Fatalf("no-key result = %+v", out)
	}
}

func TestWorkBuddyQuotaUsesCodeparserAndCompactMetric(t *testing.T) {
	var gotPath, gotAuth, gotUID, gotEnterprise, gotTenant, gotDomain string
	var gotBody map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotUID, gotEnterprise, gotTenant, gotDomain = r.Header.Get("X-User-Id"), r.Header.Get("X-Enterprise-Id"), r.Header.Get("X-Tenant-Id"), r.Header.Get("X-Domain")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"code":0,"msg":"ok","data":{"Response":{"Data":{"Accounts":[{"PackageName":"daily","CycleCapacitySize":10,"CycleCapacityRemain":3,"CycleCapacityUsed":7,"CapacityRemain":99,"RemainCycles":2},{"PackageName":"one-off","CycleCapacitySize":0,"CycleCapacityRemain":0,"CycleCapacityUsed":0,"CapacityRemain":50,"CapacitySize":100}]}}}}`)
	}))
	defer up.Close()
	pc := config.ProviderConfig{Type: "workbuddy"}
	wb := &workBuddyProvider{name: "workbuddy", cfg: pc, quotaBaseOverride: up.URL, cred: &wbCredential{
		AccessToken: "wb-token", ExpiresAtMs: time.Now().Add(time.Hour).UnixMilli(), Domain: "www.codebuddy.cn", UID: "uid-1", EnterpriseID: "ent-1",
	}}
	rt := &Runtime{Name: "workbuddy", Type: "workbuddy", Cfg: pc, wb: wb}
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "credits" {
		t.Fatalf("workbuddy result = %+v", res)
	}
	if gotPath != "/v2/billing/meter/get-user-resource" || gotAuth != "Bearer wb-token" || gotUID != "uid-1" || gotEnterprise != "ent-1" || gotTenant != "ent-1" || gotDomain != "www.codebuddy.cn" {
		t.Fatalf("path=%q auth=%q uid=%q ent=%q tenant=%q domain=%q", gotPath, gotAuth, gotUID, gotEnterprise, gotTenant, gotDomain)
	}
	if gotBody["ProductCode"] != "p_tcaca" || gotBody["PageNumber"] != float64(1) || gotBody["PageSize"] != float64(100) {
		t.Fatalf("body = %#v", gotBody)
	}
	if _, ok := gotBody["PackageEndTimeRangeBegin"].(string); !ok {
		t.Fatalf("missing time range: %#v", gotBody)
	}
	if len(res.Metrics) != 1 || res.Metrics[0].Text != "剩余 73" {
		t.Fatalf("workbuddy compact metrics = %+v", res.Metrics)
	}
}
