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
	return &Runtime{Name: name, Type: typ, BaseURL: base, Cfg: pc}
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
	d, ok := res.Details.(*DeepSeekQuotaDetails)
	if !ok || d.Available || len(d.Balances) != 1 {
		t.Fatalf("deepseek details = %#v", res.Details)
	}
	if b := d.Balances[0]; b.Currency != "CNY" || b.Total != "-0.14" || b.Granted != "0.00" || b.ToppedUp != "-0.14" {
		t.Fatalf("balance = %+v", b)
	}
	if !strings.Contains(res.Summary, "CNY -0.14") || !strings.Contains(res.Summary, "不可用") {
		t.Fatalf("summary = %q", res.Summary)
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
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "usage" {
		t.Fatalf("opencode result = %+v", res)
	}
	if path != "/v1/usage" || auth != "Bearer oc-test" {
		t.Fatalf("path=%q auth=%q", path, auth)
	}
	d, ok := res.Details.(*OpenCodeQuotaDetails)
	if !ok || len(d.Meters) != 3 {
		t.Fatalf("details = %#v", res.Details)
	}
	if d.Meters[0].ID != "rolling" || d.Meters[0].Label != "5 小时" || d.Meters[0].Percent != 5 || d.Meters[0].Status != "ok" {
		t.Fatalf("rolling meter = %+v", d.Meters[0])
	}
	if d.Meters[1].ID != "weekly" || d.Meters[1].Status != "rate-limited" || d.Meters[1].Percent != 100 {
		t.Fatalf("weekly meter = %+v", d.Meters[1])
	}
	if d.Meters[2].ID != "monthly" || d.Meters[2].ResetsAt == "" {
		t.Fatalf("monthly meter = %+v", d.Meters[2])
	}
	if !strings.Contains(res.Summary, "5 小时 5%") || !strings.Contains(res.Summary, "每周 100%（已限流）") {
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
		case "/credits":
			io.WriteString(w, `{"data":{"total_credits":5.5,"total_usage":1.25}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	rt := quotaRT("openrouter", "openai-compatible", up.URL, "or-test")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "credits" {
		t.Fatalf("openrouter result = %+v", res)
	}
	if len(paths) != 2 || paths[0] != "/key" || paths[1] != "/credits" {
		t.Fatalf("paths = %v", paths)
	}
	d, ok := res.Details.(*OpenRouterQuotaDetails)
	if !ok || !d.IsFreeTier || d.Limit != nil || d.LimitRemaining != nil || d.LimitReset != nil {
		t.Fatalf("details = %#v", res.Details)
	}
	if d.Usage != 0.05 || d.UsageMonthly != 0.05 || d.ExpiresAt == "" {
		t.Fatalf("usage fields = %+v", d)
	}
	if d.FreeModelDailyRequests == nil || d.FreeModelDailyRequests.Remaining != 47 || d.FreeModelDailyRequests.Limit != 50 {
		t.Fatalf("free requests = %+v", d.FreeModelDailyRequests)
	}
	if d.Credits == nil || d.Credits.TotalCredits != 5.5 || d.Credits.TotalUsage != 1.25 || d.Credits.Remaining != 4.25 {
		t.Fatalf("credits = %+v", d.Credits)
	}
	if !strings.Contains(res.Summary, "免费层") || !strings.Contains(res.Summary, "$4.25") || !strings.Contains(res.Summary, "47/50") {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestOpenRouterCreditsFailureIsPartial(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/key" {
			io.WriteString(w, `{"data":{"usage":0.1,"is_free_tier":false,"limit":5,"limit_remaining":4.9,"limit_reset":"monthly"}}`)
			return
		}
		http.Error(w, `{"error":{"message":"only management keys"}}`, http.StatusForbidden)
	}))
	defer up.Close()
	rt := quotaRT("openrouter", "openai-compatible", up.URL, "or-test")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("status = %q, error = %q", res.Status, res.Error)
	}
	d := res.Details.(*OpenRouterQuotaDetails)
	if d.Credits != nil || !strings.Contains(d.CreditsError, "HTTP 403") {
		t.Fatalf("credits/error = %#v / %q", d.Credits, d.CreditsError)
	}
	if d.Limit == nil || *d.Limit != 5 || d.LimitRemaining == nil || *d.LimitRemaining != 4.9 || d.LimitReset == nil || *d.LimitReset != "monthly" {
		t.Fatalf("key fields = %+v", d)
	}
}

func TestWorkBuddyQuota(t *testing.T) {
	var gotPath, gotAuth, gotUID, gotEnterprise, gotTenant, gotDomain string
	var gotBody map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotUID = r.Header.Get("X-User-Id")
		gotEnterprise = r.Header.Get("X-Enterprise-Id")
		gotTenant = r.Header.Get("X-Tenant-Id")
		gotDomain = r.Header.Get("X-Domain")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"code":0,"msg":"ok","data":{"Response":{"Data":{"Accounts":[`+"\n"+`{"PackageName":"daily","CycleCapacitySize":10,"CycleCapacityRemain":3,"CycleCapacityUsed":7,"CapacityRemain":99,"RemainCycles":2},`+"\n"+`{"PackageName":"one-off","CycleCapacitySize":0,"CycleCapacityRemain":0,"CycleCapacityUsed":0,"CapacityRemain":50,"CapacitySize":100}`+"\n"+`]}}}}`)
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
	d, ok := res.Details.(*WorkBuddyQuotaDetails)
	if !ok || d.Total != 73 || len(d.Accounts) != 2 {
		t.Fatalf("details = %#v", res.Details)
	}
	if d.Accounts[0].PackageName != "daily" || d.Accounts[0].Remain != 23 || d.Accounts[0].Size != 30 {
		t.Fatalf("cycle account = %+v", d.Accounts[0])
	}
	if d.Accounts[1].Remain != 50 || d.Accounts[1].Size != 100 {
		t.Fatalf("one-off account = %+v", d.Accounts[1])
	}
	if !strings.Contains(res.Summary, "73") || !strings.Contains(res.Summary, "2 个包") {
		t.Fatalf("summary = %q", res.Summary)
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
	if res.Status != QuotaStatusError || !strings.Contains(strings.ToLower(res.Error), "api key") {
		t.Fatalf("missing-key result = %+v", res)
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer up.Close()
	oc := quotaRT("opencode-go", "opencode-go", up.URL, "bad")
	res = oc.QueryQuota(context.Background())
	if res.Status != QuotaStatusError || !strings.Contains(res.Error, "HTTP 401") || !strings.Contains(res.Error, "bad key") {
		t.Fatalf("upstream error result = %+v", res)
	}
}
