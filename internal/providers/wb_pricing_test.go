package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestParseWbModelRowBilling(t *testing.T) {
	row := map[string]any{
		"id": "hy4flash-free", "maxInputTokens": float64(960000), "maxOutputTokens": float64(64000),
		"billing": map[string]any{"credits": "x0.00", "free": true, "badges": []any{"限时免费"}},
	}
	m, meta, ok := parseWbModelRow("workbuddy", "https://example.com/v2", row, true)
	if !ok {
		t.Fatal("row rejected")
	}
	if m.Price.Display() != "免费" || meta.Billing.Display() != "免费" {
		t.Fatalf("free price = %+v / %+v", m.Price, meta.Billing)
	}
	if m.DisplayName() != "workbuddy/hy4flash-free (免费)" {
		t.Fatalf("public id = %q", m.DisplayName())
	}
	row["id"] = "glm-5.3"
	row["billing"] = map[string]any{"credits": "x0.69 credits", "free": false}
	m, meta, ok = parseWbModelRow("workbuddy", "https://example.com/v2", row, true)
	if !ok || m.Price.Display() != "x0.69" || meta.Billing.Display() != "x0.69" {
		t.Fatalf("paid price = %+v / %+v", m.Price, meta.Billing)
	}
	if m.ID != "glm-5.3" || m.DisplayName() != "workbuddy/glm-5.3 (x0.69)" {
		t.Fatalf("model = %+v", m)
	}
	row["billing"] = map[string]any{"free": false}
	m, _, ok = parseWbModelRow("workbuddy", "https://example.com/v2", row, true)
	if !ok || m.Price.Display() != "" || m.DisplayName() != "workbuddy/glm-5.3" {
		t.Fatalf("unknown price should not append suffix: %q", m.DisplayName())
	}
}

func TestWbCatalogBillingFromUpstreamAndCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"msg":"ok","data":{
			"models":[
				{"id":"glm-5.3","maxInputTokens":1000000,"maxOutputTokens":64000,"billing":{"credits":"x0.69 credits","free":false}},
				{"id":"hy4flash-free","maxInputTokens":960000,"maxOutputTokens":64000,"billing":{"credits":"x0.00","free":true}},
				{"id":"auto","maxInputTokens":256000,"maxOutputTokens":32000,"billing":{"free":false}}
			],
			"agents":[{"name":"cli","models":["glm-5.3","hy4flash-free","auto"]}] } }`)
	}))
	defer srv.Close()

	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	cred := &wbCredential{AccessToken: "tok", Domain: "www.codebuddy.cn", UID: "u1"}
	models, metas, err := p.fetchCatalog(context.Background(), cred)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]registry.Model{}
	for _, m := range models {
		byID[m.ID] = m
		if metas[m.ID].Billing != m.Price {
			t.Fatalf("meta billing mismatch for %s: %+v vs %+v", m.ID, metas[m.ID].Billing, m.Price)
		}
	}
	if byID["glm-5.3"].DisplayName() != "workbuddy/glm-5.3 (x0.69)" {
		t.Fatalf("paid = %q", byID["glm-5.3"].DisplayName())
	}
	if byID["hy4flash-free"].DisplayName() != "workbuddy/hy4flash-free (免费)" {
		t.Fatalf("free = %q", byID["hy4flash-free"].DisplayName())
	}
	if byID["auto"].DisplayName() != "workbuddy/auto" {
		t.Fatalf("unknown = %q", byID["auto"].DisplayName())
	}
	// 自有缓存往返：新实例应直接复用带费率的目录（无需联网/凭据）。
	p.catalog = models
	p.meta = metas
	p.saveOwnCatalogCache(models)
	reloaded, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	cached := map[string]registry.Model{}
	for _, m := range reloaded.models() {
		cached[m.ID] = m
	}
	if cached["glm-5.3"].DisplayName() != "workbuddy/glm-5.3 (x0.69)" ||
		cached["hy4flash-free"].DisplayName() != "workbuddy/hy4flash-free (免费)" ||
		cached["auto"].DisplayName() != "workbuddy/auto" {
		t.Fatalf("cached prices wrong: %+v", cached)
	}
}

func TestWbPluginCatalogCacheBilling(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	cacheDir := filepath.Join(home, ".dsh", "cache", "dsh-any-connect")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		t.Fatal(err)
	}
	doc := `{"entries":{"latest":{"fetchedAtMs":100,"models":[
		{"id":"hy4std","billing":{"credits":"x0.29 credits","free":false}},
		{"id":"hy4flash-free","billing":{"credits":"x0.00","free":true}}
	]}}}`
	if err := os.WriteFile(filepath.Join(cacheDir, "workbuddy-catalog.json"), []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	p := newTestWB(t, "workbuddy")
	found := map[string]string{}
	for _, m := range p.models() {
		found[m.ID] = m.DisplayName()
	}
	if found["hy4std"] != "workbuddy/hy4std (x0.29)" || found["hy4flash-free"] != "workbuddy/hy4flash-free (免费)" {
		t.Fatalf("plugin cache prices = %+v", found)
	}
}

func TestWbStaticFallbackBilling(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	cn := newTestWB(t, "workbuddy")
	found := map[string]string{}
	for _, m := range cn.models() {
		found[m.ID] = m.DisplayName()
	}
	if found["hy4free"] != "workbuddy/hy4free (免费)" || found["glm-5.3"] != "workbuddy/glm-5.3 (x0.69)" {
		t.Fatalf("static prices = %+v", found)
	}
	if found["auto"] != "workbuddy/auto" {
		t.Fatalf("unknown static price = %q", found["auto"])
	}
}

func TestWbCatalogReadsRowCreditsAndTags(t *testing.T) {
	row := map[string]any{
		"id": "glm-5.3", "maxInputTokens": float64(1000000), "maxOutputTokens": float64(64000),
		"credits": "x0.69 credits", "tags": []any{"badge:限时免费:blue"},
	}
	m, meta, ok := parseWbModelRow("workbuddy", "https://example.com/v2", row, true)
	if !ok || m.DisplayName() != "workbuddy/glm-5.3 (x0.69)" || meta.Billing.Display() != "x0.69" {
		t.Fatalf("row credits = %+v / %+v", m, meta)
	}
	row2 := map[string]any{
		"id": "hy4.1-flash", "maxInputTokens": float64(960000), "maxOutputTokens": float64(64000),
		"credits": "x0.00", "tags": []any{"badge:new:green"},
	}
	m2, _, ok := parseWbModelRow("workbuddy", "https://example.com/v2", row2, true)
	if !ok || m2.DisplayName() != "workbuddy/hy4.1-flash (免费)" {
		t.Fatalf("row free credits = %+v", m2)
	}
}

func TestWbCatalogAppliesCurrentPromotions(t *testing.T) {
	now := time.Now().UTC()
	start := now.Add(-time.Hour).Format(time.RFC3339)
	end := now.Add(time.Hour).Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"msg":"ok","data":{
			"models":[
				{"id":"hy4std","maxInputTokens":960000,"maxOutputTokens":64000,"credits":"x0.29 credits"},
				{"id":"hy4.1-flash","maxInputTokens":960000,"maxOutputTokens":64000,"credits":"x1.00"}
			],
			"modelPromotions":[
				{"enabled":true,"priority":1,"modelIds":["hy4std"],"schedule":{"validFrom":"`+start+`","validUntil":"`+end+`"},"discount":{"displayMode":"replace","factor":0.5},"badge":{"label":"限时半价"}},
				{"enabled":true,"priority":2,"modelIds":["hy4.1-flash"],"schedule":{"validFrom":"`+start+`","validUntil":"`+end+`"},"discount":{"displayMode":"replace","factor":0},"badge":{"label":"限时免费"}}
			],
			"agents":[{"name":"cli","models":["hy4std","hy4.1-flash"]}] } }`)
	}))
	defer srv.Close()
	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	cred := &wbCredential{AccessToken: "tok", Domain: "www.workbuddy.cn", UID: "u1"}
	models, _, err := p.fetchCatalog(context.Background(), cred)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]registry.Model{}
	for _, m := range models {
		byID[m.ID] = m
	}
	if byID["hy4std"].DisplayName() != "workbuddy/hy4std (x0.14)" {
		t.Fatalf("promotion rate = %q", byID["hy4std"].DisplayName())
	}
	if byID["hy4.1-flash"].DisplayName() != "workbuddy/hy4.1-flash (免费)" {
		t.Fatalf("free promotion rate = %q", byID["hy4.1-flash"].DisplayName())
	}
}
