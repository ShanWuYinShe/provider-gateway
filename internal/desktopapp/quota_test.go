package desktopapp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAddBuiltinProviderAndQuotaState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	data, _ := json.Marshal(map[string]any{
		"listen": "127.0.0.1:11438",
		"providers": map[string]any{
			"deepseek": map[string]any{"enabled": false, "modelsUrl": offlineModelsURL(t)},
		},
	})
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	presetFound := false
	for _, pr := range st.Presets {
		if pr.Name == "openai" {
			presetFound = true
			if pr.Added || pr.APIKeyEnv != "OPENAI_API_KEY" {
				t.Fatalf("openai preset = %+v", pr)
			}
		}
	}
	if !presetFound {
		t.Fatal("openai preset missing from state")
	}
	if err := app.AddBuiltinProvider("openai"); err != nil {
		t.Fatal(err)
	}
	st = app.GetState()
	pv := findProvider(t, st, "openai")
	if !pv.IsBuiltin || pv.Label != "OpenAI" || pv.Endpoint == nil {
		t.Fatalf("openai provider view = %+v", pv)
	}

	// OpenAI 旧的 dashboard/billing 计费端点已废弃，预设里不再带额度地址。
	if pv.Endpoint.QuotaURL != "" || pv.Endpoint.QuotaFormat != nil {
		t.Fatalf("openai preset must not carry a deprecated quota endpoint: %+v", pv.Endpoint)
	}
	if len(pv.Models) != 1 || pv.Models[0].ID != "gpt-6.3-astra" {
		t.Fatalf("built-in catalog missing: %+v", pv.Models)
	}
	// deepseek 走预设内置的额度地址与取数规则。
	ds := findProvider(t, app.GetState(), "deepseek")
	if ds.Endpoint == nil || ds.Endpoint.QuotaURL != "https://api.deepseek.com/user/balance" || ds.Endpoint.QuotaFormat == nil {
		t.Fatalf("deepseek built-in quota config missing: %+v", ds.Endpoint)
	}
	// Ensure built-in provider persisted to config with all quota fields.
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	providers := doc["providers"].(map[string]any)
	dsDoc := providers["deepseek"].(map[string]any)
	if dsDoc["quotaUrl"] == nil || dsDoc["quotaFormat"] == nil {
		t.Fatalf("persisted deepseek config incomplete: %+v", dsDoc)
	}
	if err := app.AddBuiltinProvider("openai"); err != nil {
		t.Fatalf("idempotent add failed: %v", err)
	}
}

func TestRefreshQuotasPopulatesViews(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.00"}]}`)
	}))
	defer up.Close()
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	data, _ := json.Marshal(map[string]any{
		"listen": "127.0.0.1:11439",
		"providers": map[string]any{
			"deepseek": map[string]any{
				"enabled": true, "baseUrl": up.URL, "apiKey": "ds-test",
				"quotaUrl": up.URL + "/user/balance",
				"quotaFormat": map[string]any{
					"remaining": "balance_infos[0].total_balance",
				},
			},
			"opencode-go":  map[string]any{"enabled": false, "modelsUrl": offlineModelsURL(t)},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	})
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	views, err := app.RefreshQuotas()
	if err != nil {
		t.Fatal(err)
	}
	ds := views["deepseek"]
	if ds.Status != "ok" || len(ds.Metrics) != 1 || ds.Metrics[0].Text != "42" {
		t.Fatalf("deepseek quota view = %+v", ds)
	}
	pv := findProvider(t, app.GetState(), "deepseek")
	if pv.Quota == nil || pv.Quota.Status != "ok" {
		t.Fatalf("state provider quota = %+v", pv.Quota)
	}
}

func TestRefreshProviderQuotaOnlyUpdatesOneProvider(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"88.88"}]}`)
	}))
	defer up.Close()
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	data, _ := json.Marshal(map[string]any{
		"listen": "127.0.0.1:11439",
		"providers": map[string]any{
			"deepseek": map[string]any{
				"enabled": true, "baseUrl": up.URL, "apiKey": "ds-test",
			},
			"opencode-go":  map[string]any{"enabled": false, "modelsUrl": offlineModelsURL(t)},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	})
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.RefreshProviderQuota("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "ok" || len(view.Metrics) != 1 || view.Metrics[0].Text != "剩余 88.88 CNY" {
		t.Fatalf("single provider quota view = %+v", view)
	}
	after, err := app.RefreshQuotas()
	if err != nil {
		t.Fatal(err)
	}
	if after["deepseek"].Status != "ok" || after["deepseek"].Metrics[0].Text != "剩余 88.88 CNY" {
		t.Fatalf("cached single provider quota lost: %+v", after["deepseek"])
	}
	if _, err := app.RefreshProviderQuota("does-not-exist"); err == nil {
		t.Fatal("unknown provider must error")
	}
}
