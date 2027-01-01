package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"providergateway/internal/config"
)

// 内置预设的 quotaFormat 要能被直接用起来：这里用 deepseek 预设验证
// 「只写协议与地址，其余取数规则来自预设」这条路径。
func TestPresetQuotaUsesBuiltinFormat(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"120.50"}]}`)
	}))
	defer up.Close()
	t.Setenv("DEEPSEEK_API_KEY", "deepseek-test")
	preset := config.BuiltinPresets["deepseek"]
	pc := config.ProviderConfig{
		Type: "custom", BaseURL: up.URL, Protocols: []string{"openai"},
		QuotaURL: up.URL + "/user/balance",
		// 直接用预设内置的取数规则，验证「预设的 quotaFormat 能被直接用起来」。
		QuotaFormat: preset.QuotaFormat,
	}
	pc = config.ApplyPreset("deepseek", pc)
	if pc.QuotaFormat == nil {
		t.Fatalf("deepseek preset must carry a quotaFormat: %+v", pc)
	}
	rt := &Runtime{Name: "deepseek", Type: "custom", BaseURL: up.URL, Cfg: pc, KeyEnvs: pc.KeyEnvs("deepseek")}
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "balance" {
		t.Fatalf("quota status = %+v", res)
	}
	if len(res.Metrics) != 1 || res.Metrics[0].Text != "剩余 120.5 CNY" {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Quota == nil || d.Quota.Remaining == nil || *d.Quota.Remaining != 120.5 {
		t.Fatalf("details = %#v", res.Details)
	}
}

func TestOpenCodeQuotaMetrics(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"usage":{"rolling":{"status":"ok","percent":25},"weekly":{"status":"rate-limited","percent":100},"monthly":{"status":"ok","percent":55}}}`)
	}))
	defer up.Close()
	rt := quotaRT("opencode-go", "opencode-go", up.URL, "k")
	rt.Cfg = config.ApplyPreset("opencode-go", rt.Cfg)
	rt.Cfg.QuotaFormat = config.BuiltinPresets["opencode-go"].QuotaFormat
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || len(res.Metrics) != 3 {
		t.Fatalf("res = %+v", res)
	}
	if res.Metrics[0].Label != "5 小时" || res.Metrics[0].Percent == nil || *res.Metrics[0].Percent != 25 ||
		res.Metrics[1].Status != "rate-limited" || res.Metrics[2].Label != "每月" {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
}

func TestCustomQuotaRawMetrics(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"id":"a"}]}`)
	}))
	defer up.Close()
	rt := quotaRT("gemini", "custom", up.URL, "k")
	rt.Cfg.QuotaURL = up.URL + "/v1beta/models"
	rt.Cfg.QuotaFormat = nil
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || len(res.Metrics) != 1 || res.Metrics[0].Kind != "info" {
		t.Fatalf("res = %+v", res)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.Metrics[0].Text), &parsed); err != nil {
		t.Fatalf("raw metric text = %q", res.Metrics[0].Text)
	}
}
