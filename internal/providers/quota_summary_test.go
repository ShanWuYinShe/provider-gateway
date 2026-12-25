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

func TestPresetQuotaUsesBuiltinFormat(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/dashboard/billing/subscription" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		io.WriteString(w, `{"hard_limit_usd":120.5,"access_until":1798761600}`)
	}))
	defer up.Close()
	t.Setenv("OPENAI_API_KEY", "openai-test")
	pc := config.ProviderConfig{
		Type: "custom", BaseURL: up.URL, Protocols: []string{"responses"},
		QuotaURL: up.URL + "/v1/dashboard/billing/subscription",
		QuotaFormat: &config.QuotaFormat{
			Label: "OpenAI 订阅额度", Unit: "USD",
			Total: "hard_limit_usd", ResetsAt: "access_until",
		},
	}
	pc = config.ApplyPreset("openai", pc)
	rt := &Runtime{Name: "openai", Type: "custom", BaseURL: up.URL, Cfg: pc, KeyEnvs: pc.KeyEnvs("openai")}
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "balance" {
		t.Fatalf("quota status = %+v", res)
	}
	if len(res.Metrics) != 1 || res.Metrics[0].Text != "120.5 USD" {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Quota == nil || d.Quota.Total == nil || *d.Quota.Total != 120.5 {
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
