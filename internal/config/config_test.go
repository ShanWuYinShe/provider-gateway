package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearGatewayEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GATEWAY_LISTEN", "")
	t.Setenv("GATEWAY_API_KEY", "")
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMissingFileUsesFactoryProviders(t *testing.T) {
	clearGatewayEnv(t)
	cfg, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:11435" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if len(cfg.Providers) != 4 {
		t.Fatalf("providers = %d, want defaults", len(cfg.Providers))
	}
}

func TestLoadProviderExistenceFollowsConfig(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"providers":{"deepseek":{"enabled":true}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 1 || !cfg.Providers["deepseek"].IsEnabled() {
		t.Fatalf("only providers declared in config should exist: %+v", cfg.Providers)
	}
	for _, name := range []string{"opencode-go", "workbuddy", "workbuddy-ai", "ollama"} {
		if _, ok := cfg.Providers[name]; ok {
			t.Fatalf("undeclared provider %s must not be injected: %+v", name, cfg.Providers)
		}
	}

	// {"enabled": false} 是配置中明确存在但停用的渠道，不是「删除占位」。
	path = writeConfig(t, `{"providers":{"deepseek":{"enabled":false},"workbuddy":{"type":"workbuddy","enabled":false}}}`)
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if ds, ok := cfg.Providers["deepseek"]; !ok || ds.IsEnabled() || ds.BaseURL == "" {
		t.Fatalf("disabled configured provider must stay present: %+v", ds)
	}
	if wb, ok := cfg.Providers["workbuddy"]; !ok || wb.IsEnabled() || wb.Type != "workbuddy" {
		t.Fatalf("disabled workbuddy must stay present: %+v", wb)
	}
	if _, ok := cfg.Providers["opencode-go"]; ok {
		t.Fatalf("undeclared provider injected: %+v", cfg.Providers)
	}

	path = writeConfig(t, `{"providers":{}}`)
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 0 {
		t.Fatalf("empty providers config must stay empty: %+v", cfg.Providers)
	}
}

func TestLoadOverlayMergesAndEnvOverrides(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{
		"listen": "127.0.0.1:9999",
		"apiKey": "${GW_TEST_KEY}",
		"providers": {
			"deepseek": {"baseUrl": "https://example.com/ds", "models": []},
			"opencode-go": {"models": ["glm-5.3"]}
		},
		"aliases": {"flash": "deepseek/deepseek-flash"}
	}`)
	t.Setenv("GW_TEST_KEY", "secret-from-env")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "secret-from-env" {
		t.Fatalf("apiKey = %q, want expanded env", cfg.APIKey)
	}
	if cfg.Providers["deepseek"].BaseURL != "https://example.com/ds" {
		t.Fatalf("deepseek baseUrl = %q", cfg.Providers["deepseek"].BaseURL)
	}
	if cfg.Providers["deepseek"].Type != "custom" || cfg.Providers["deepseek"].APIKeyEnv != "DEEPSEEK_API_KEY" {
		t.Fatalf("defaults lost on merge: %+v", cfg.Providers["deepseek"])
	}
	if got := cfg.Providers["deepseek"].Models; got == nil || len(got) != 0 {
		t.Fatalf("empty models list must stay non-nil (all disabled), got %#v", got)
	}
	if got := cfg.Providers["opencode-go"].Models; len(got) != 1 || got[0] != "glm-5.3" {
		t.Fatalf("opencode-go models = %v", got)
	}
	if cfg.Providers["workbuddy"].Models != nil {
		t.Fatalf("unset models must stay nil (all enabled), got %#v", cfg.Providers["workbuddy"].Models)
	}
	if cfg.Aliases["flash"] != "deepseek/deepseek-flash" {
		t.Fatalf("alias lost: %v", cfg.Aliases)
	}
	t.Setenv("GATEWAY_LISTEN", "127.0.0.1:8888")
	t.Setenv("GATEWAY_API_KEY", "env-key")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:8888" || cfg.APIKey != "env-key" {
		t.Fatalf("env override failed: listen=%q key=%q", cfg.Listen, cfg.APIKey)
	}
}

func TestLoadRejectsUnknownProviderType(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"providers": {"acme": {"type": "acme", "baseUrl": "https://example.com"}}}`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "unknown type") {
		t.Fatalf("unknown type must be rejected, err = %v", err)
	}
}

func TestLoadRejectsInvalidListenAndBaseURL(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"listen": "not-a-listen-addr"}`)
	if _, err := Load(path); err == nil {
		t.Fatal("invalid listen must be rejected")
	}
	path = writeConfig(t, `{"listen": "127.0.0.1:notaport"}`)
	if _, err := Load(path); err == nil {
		t.Fatal("non-numeric port must be rejected")
	}
	path = writeConfig(t, `{"providers": {"deepseek": {"baseUrl": "ftp://example.com"}}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("non-http baseUrl must be rejected")
	}
}

func TestLoadGenericProviderCatalog(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"providers": {"openrouter": {"type": "openai-compatible", "apiKeyEnv": "OPENROUTER_API_KEY", "baseUrl": "https://openrouter.ai/api/v1", "enabled": false, "catalog": [{"id": "meta/muse-ember-1.1:free"}, {"id": "x/y", "format": "responses", "baseUrl": "https://example.com/v1", "contextWindow": 1000, "reasoningLevels": ["low", "high", "persistent"]}]}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pc := cfg.Providers["openrouter"]
	if pc.Type != "openai-compatible" || len(pc.Catalog) != 2 || pc.Catalog[1].Format != "responses" || pc.Catalog[1].ContextWindow != 1000 ||
		strings.Join(pc.Catalog[1].ReasoningLevels, ",") != "low,high,persistent" {
		t.Fatalf("generic catalog not loaded: %+v", pc)
	}
	if pc.Models != nil {
		t.Fatalf("generic models filter must stay nil (all enabled), got %#v", pc.Models)
	}
}

func TestLoadGenericProviderValidation(t *testing.T) {
	clearGatewayEnv(t)
	cases := map[string]string{
		"no base and no catalog":     `{"providers": {"g": {"type": "openai-compatible"}}}`,
		"catalog entry without base": `{"providers": {"g": {"type": "openai-compatible", "catalog": [{"id": "m"}]}}}`,
		"duplicate catalog id":       `{"providers": {"g": {"type": "openai-compatible", "baseUrl": "https://example.com/v1", "catalog": [{"id": "m"}, {"id": "m"}]}}}`,
		"unknown catalog format":     `{"providers": {"g": {"type": "openai-compatible", "baseUrl": "https://example.com/v1", "catalog": [{"id": "m", "format": "bogus"}]}}}`,
		"empty catalog id":           `{"providers": {"g": {"type": "openai-compatible", "baseUrl": "https://example.com/v1", "catalog": [{"id": ""}]}}}`,
		"unknown reasoning level":    `{"providers": {"g": {"type": "openai-compatible", "baseUrl": "https://example.com/v1", "catalog": [{"id": "m", "reasoningLevels": ["low", "typo"]}]}}}`,
	}
	for name, doc := range cases {
		path := writeConfig(t, doc)
		if _, err := Load(path); err == nil {
			t.Fatalf("%s: must be rejected", name)
		}
	}
}
func TestLoadCustomEndpoint(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"providers":{"moonshot":{"type":"custom","baseUrl":"https://api.example.com/v1","protocols":["openai","anthropic"],"protocolUrls":{"anthropic":"https://api.example.com/anthropic"},"modelsUrl":"https://api.example.com/v1/models","quotaUrl":"https://api.example.com/v1/quota","enabled":false,"apiKey":"sk-test"}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pc := cfg.Providers["moonshot"]
	if pc.Type != "custom" || pc.BaseURL != "https://api.example.com/v1" || strings.Join(pc.Protocols, ",") != "openai,anthropic" {
		t.Fatalf("custom fields not loaded: %+v", pc)
	}
	if pc.ProtocolURLs["anthropic"] != "https://api.example.com/anthropic" || pc.ModelsURL != "https://api.example.com/v1/models" || pc.QuotaURL != "https://api.example.com/v1/quota" {
		t.Fatalf("custom urls not loaded: %+v", pc)
	}
	if pc.IsEnabled() {
		t.Fatal("enabled=false must be preserved")
	}
}

func TestLoadCustomProviderValidation(t *testing.T) {
	clearGatewayEnv(t)
	cases := map[string]string{
		"missing base":                     `{"providers":{"g":{"type":"custom","protocols":["openai"]}}}`,
		"missing protocols":                `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1"}}}`,
		"unknown protocol":                 `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["gemini"]}}}`,
		"duplicate protocol":               `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai","openai"]}}}`,
		"protocol url not in protocols":    `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"protocolUrls":{"anthropic":"https://example.com/anthropic"}}}}`,
		"invalid protocol url":             `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"protocolUrls":{"openai":"ftp://example.com/v1"}}}}`,
		"invalid models url":               `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"modelsUrl":"not a url"}}}`,
		"invalid quota url":                `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"quotaUrl":"/quota"}}}`,
		"fields on non-custom":             `{"providers":{"g":{"type":"workbuddy","protocols":["openai"]}}}`,
		"quotaFormat on openai-compatible": `{"providers":{"g":{"type":"openai-compatible","baseUrl":"https://example.com/v1","quotaFormat":{"remaining":"data.x"}}}}`,
	}
	for name, doc := range cases {
		path := writeConfig(t, doc)
		if _, err := Load(path); err == nil {
			t.Fatalf("%s: must be rejected", name)
		}
	}
}

func TestLoadCustomQuotaFormat(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"quotaUrl":"https://example.com/quota","quotaFormat":{"label":"钱包","unit":"USD","total":"data.total","used":"data.used","remaining":"data.balance","unlimited":"data.unlimited","resetsAt":"data.reset_at","values":{"plan":"data.plan"}}}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	q := cfg.Providers["g"].QuotaFormat
	if q == nil || q.Label != "钱包" || q.Unit != "USD" || q.Total != "data.total" || q.Used != "data.used" || q.Remaining != "data.balance" || q.Unlimited != "data.unlimited" || q.ResetsAt != "data.reset_at" {
		t.Fatalf("quotaFormat not loaded: %+v", q)
	}
	if q.Values["plan"] != "data.plan" {
		t.Fatalf("quotaFormat values not loaded: %+v", q.Values)
	}
}

func TestLoadCustomQuotaFormatValidation(t *testing.T) {
	clearGatewayEnv(t)
	base := `"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"quotaUrl":"https://example.com/quota"`
	cases := map[string]string{
		"quotaFormat without quotaUrl": `{"providers":{"g":{"type":"custom","baseUrl":"https://example.com/v1","protocols":["openai"],"quotaFormat":{"remaining":"data.x"}}}}`,
		"no quota field mapped":        `{"providers":{"g":{` + base + `,"quotaFormat":{"label":"x","unit":"USD"}}}}`,
		"invalid path":                 `{"providers":{"g":{` + base + `,"quotaFormat":{"remaining":"data..x"}}}}`,
		"invalid values path":          `{"providers":{"g":{` + base + `,"quotaFormat":{"remaining":"data.x","values":{"plan":"data[bad]"}}}}}`,
		"empty values key":             `{"providers":{"g":{` + base + `,"quotaFormat":{"remaining":"data.x","values":{"":"data.plan"}}}}}`,
		"quotaFormat on non-custom":    `{"providers":{"g":{"type":"deepseek","quotaFormat":{"remaining":"data.x"}}}}`,
	}
	for name, doc := range cases {
		path := writeConfig(t, doc)
		if _, err := Load(path); err == nil {
			t.Fatalf("%s: must be rejected", name)
		}
	}
}

func TestLoadModelDisplayNames(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{
		"modelDisplayNames": {
			"workbuddy-ai/glm-5.3": "主力模型",
			"workbuddy/hy4flash-free": "免费快闪"
		}
	}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ModelDisplayNames["workbuddy-ai/glm-5.3"]; got != "主力模型" {
		t.Fatalf("modelDisplayNames lost: %v", cfg.ModelDisplayNames)
	}
	if got := cfg.Aliases["workbuddy-ai/glm-5.3"]; got != "" {
		t.Fatalf("display name must not become routing alias: %v", cfg.Aliases)
	}
}

func TestDailyCheckinDefaultsAndOverrides(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{
		"providers": {
			"workbuddy": {"dailyCheckin": {"enabled": false}},
			"workbuddy-ai": {"dailyCheckin": {"at": "08:30"}}
		}
	}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	wb := cfg.Providers["workbuddy"]
	if wb.DailyCheckinEnabled() || wb.DailyCheckinAt() != DefaultDailyCheckinAt {
		t.Fatalf("disabled workbuddy checkin = enabled:%v at:%q", wb.DailyCheckinEnabled(), wb.DailyCheckinAt())
	}
	ai := cfg.Providers["workbuddy-ai"]
	if !ai.DailyCheckinEnabled() || ai.DailyCheckinAt() != "08:30" {
		t.Fatalf("workbuddy-ai checkin = enabled:%v at:%q", ai.DailyCheckinEnabled(), ai.DailyCheckinAt())
	}

	defaults, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !defaults.Providers["workbuddy"].DailyCheckinEnabled() || defaults.Providers["workbuddy"].DailyCheckinAt() != DefaultDailyCheckinAt {
		t.Fatalf("omitted workbuddy dailyCheckin must default to enabled at %s", DefaultDailyCheckinAt)
	}
	disabled := defaults.Providers["workbuddy"]
	off := false
	disabled.Enabled = &off
	if !disabled.DailyCheckinEnabled() || disabled.DailyCheckinRunnable() {
		t.Fatalf("check-in setting must stay enabled independently while disabled channel is not runnable: %+v", disabled)
	}
}

func TestDailyCheckinValidation(t *testing.T) {
	clearGatewayEnv(t)
	cases := map[string]string{
		"invalid hour":      `{"providers":{"workbuddy":{"dailyCheckin":{"at":"24:00"}}}}`,
		"single digit hour": `{"providers":{"workbuddy":{"dailyCheckin":{"at":"9:00"}}}}`,
		"invalid minute":    `{"providers":{"workbuddy":{"dailyCheckin":{"at":"09:60"}}}}`,
		"non-workbuddy":     `{"providers":{"deepseek":{"dailyCheckin":{"enabled":true}}}}`,
	}
	for name, doc := range cases {
		path := writeConfig(t, doc)
		if _, err := Load(path); err == nil {
			t.Fatalf("%s: must be rejected", name)
		}
	}
}
