package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/providers"
)

func newQuotaServer(t *testing.T, gwKey string, upstream http.Handler) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	cfg := &config.Config{
		Listen: "127.0.0.1:0",
		APIKey: gwKey,
		Providers: map[string]config.ProviderConfig{
			"deepseek": config.ApplyPreset("deepseek", config.ProviderConfig{Type: "custom", APIKey: "test-ds-key", BaseURL: up.URL}),
		},
	}
	reg, rts, err := providers.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New(cfg, reg, rts).Handler())
	t.Cleanup(gw.Close)
	return gw
}

func quotaUpstreamOK(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-ds-key" {
			t.Errorf("quota upstream auth = %q", r.Header.Get("Authorization"))
		}
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"12.34","granted_balance":"0.00","topped_up_balance":"12.34"}]}`)
	})
}

type quotaListTestResponse struct {
	Object      string `json:"object"`
	GeneratedAt string `json:"generatedAt"`
	Count       int    `json:"count"`
	Providers   []struct {
		Provider  string         `json:"provider"`
		Type      string         `json:"type"`
		Enabled   bool           `json:"enabled"`
		Status    string         `json:"status"`
		Kind      string         `json:"kind"`
		CheckedAt string         `json:"checkedAt"`
		Summary   string         `json:"summary"`
		Error     string         `json:"error"`
		Details   map[string]any `json:"details"`
	} `json:"providers"`
}

func TestQuotaEndpoint(t *testing.T) {
	gw := newQuotaServer(t, "gw-secret", quotaUpstreamOK(t))
	resp, err := http.Get(gw.URL + "/v1/quota")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated quota status = %d, want 401", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/v1/quota", nil)
	req.Header.Set("Authorization", "Bearer gw-secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("quota status = %d: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
	var out quotaListTestResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.Object != "provider_quota.list" || out.Count != 1 || len(out.Providers) != 1 || out.GeneratedAt == "" {
		t.Fatalf("envelope = %+v", out)
	}
	p := out.Providers[0]
	if p.Provider != "deepseek" || p.Type != "custom" || !p.Enabled || p.Status != "ok" || p.Kind != "balance" || p.CheckedAt == "" || p.Error != "" {
		t.Fatalf("provider = %+v", p)
	}
	if !strings.Contains(p.Summary, "12.34") {
		t.Fatalf("summary = %q", p.Summary)
	}
	if p.Details["httpStatus"] != float64(200) {
		t.Fatalf("details.httpStatus = %#v", p.Details["httpStatus"])
	}
	q, _ := p.Details["quota"].(map[string]any)
	if q == nil || q["remaining"] != 12.34 {
		t.Fatalf("details.quota = %#v", p.Details["quota"])
	}
}

func TestQuotaEndpointProviderFilterAndAlias(t *testing.T) {
	gw := newQuotaServer(t, "", quotaUpstreamOK(t))
	for _, path := range []string{"/v1/quota?provider=deepseek", "/quota"} {
		resp, err := http.Get(gw.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var out quotaListTestResponse
		err = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || out.Count != 1 || len(out.Providers) != 1 || out.Providers[0].Provider != "deepseek" {
			t.Fatalf("%s => status %d count %d err %v body %+v", path, resp.StatusCode, out.Count, err, out)
		}
	}
	resp, err := http.Get(gw.URL + "/v1/quota?provider=does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "unknown provider") || !strings.Contains(string(body), "invalid_request_error") {
		t.Fatalf("unknown provider => status %d body %s", resp.StatusCode, body)
	}
}

func TestQuotaEndpointUpstreamFailureIsReported(t *testing.T) {
	var fail atomic.Bool
	up := quotaUpstreamOK(t)
	flaky := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, `{"error":{"message":"quota backend down"}}`, http.StatusBadGateway)
			return
		}
		up.ServeHTTP(w, r)
	})
	gw := newQuotaServer(t, "", flaky)
	fail.Store(true)
	resp, err := http.Get(gw.URL + "/v1/quota?provider=deepseek")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out quotaListTestResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || out.Count != 1 || out.Providers[0].Status != "error" || !strings.Contains(out.Providers[0].Error, "HTTP 502") || !strings.Contains(out.Providers[0].Error, "quota backend down") {
		t.Fatalf("failure response status=%d out=%+v", resp.StatusCode, out)
	}
}

func TestQuotaIncludesNormalizedMetrics(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"99.50"}]}`)
	}))
	defer up.Close()
	cfg := &config.Config{
		Listen: "127.0.0.1:0",
		Providers: map[string]config.ProviderConfig{
			"deepseek": {
				Type: "custom", BaseURL: up.URL, APIKey: "ds-test",
				QuotaURL:    up.URL + "/user/balance",
				QuotaFormat: &config.QuotaFormat{Label: "DeepSeek 余额", Unit: "CNY", Remaining: "balance_infos[0].total_balance"},
			},
		},
	}
	cfg.Providers["deepseek"] = config.ApplyPreset("deepseek", cfg.Providers["deepseek"])
	reg, runtimes, err := providers.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New(cfg, reg, runtimes).Handler())
	defer gw.Close()
	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/v1/quota", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		Providers []struct {
			Status  string `json:"status"`
			Metrics []struct {
				Text string `json:"text"`
			} `json:"metrics"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Providers) != 1 || out.Providers[0].Status != "ok" || len(out.Providers[0].Metrics) != 1 || out.Providers[0].Metrics[0].Text != "99.5 CNY" {
		t.Fatalf("quota metrics = %s", body)
	}
}
