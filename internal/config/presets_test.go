package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinPresetsAppliedOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11435",
		"providers": map[string]any{
			"openai":     map[string]any{"enabled": true},
			"openrouter": map[string]any{"enabled": true},
			"anthropic":  map[string]any{"enabled": true},
		},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	oa := cfg.Providers["openai"]
	if oa.Type != "custom" || oa.QuotaURL != "https://api.openai.com/v1/dashboard/billing/subscription" || oa.QuotaFormat == nil || oa.QuotaFormat.Total != "hard_limit_usd" {
		t.Fatalf("openai preset missing built-in quota: %+v", oa)
	}
	if len(oa.Protocols) != 1 || oa.Protocols[0] != "responses" || len(oa.Catalog) != 1 || oa.Catalog[0].ID != "gpt-6.3-astra" {
		t.Fatalf("openai preset missing catalog/protocols: %+v", oa)
	}
	if len(oa.Catalog[0].ReasoningLevels) == 0 || oa.Catalog[0].ReasoningLevels[len(oa.Catalog[0].ReasoningLevels)-1] != "persistent" {
		t.Fatalf("openai reasoning levels not built in: %+v", oa.Catalog[0])
	}
	or := cfg.Providers["openrouter"]
	if or.QuotaURL == "" || or.QuotaURL != BuiltinPresets["openrouter"].QuotaURL {
		t.Fatalf("openrouter preset missing quota: %+v", or)
	}
	an := cfg.Providers["anthropic"]
	if !an.IsEnabled() || len(an.Protocols) != 1 || an.Protocols[0] != "anthropic" || an.QuotaFormat == nil || an.QuotaFormat.Used != "data.usage" {
		t.Fatalf("anthropic preset incomplete: %+v", an)
	}
}

func TestBuiltinPresetUserOverridesWin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11435",
		"providers": map[string]any{
			"openai": map[string]any{
				"enabled":     true,
				"quotaUrl":    "https://my.proxy/quota",
				"quotaFormat": map[string]any{"remaining": "data.balance"},
			},
		},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	oa := cfg.Providers["openai"]
	if oa.QuotaURL != "https://my.proxy/quota" || oa.QuotaFormat.Remaining != "data.balance" || oa.QuotaFormat.Total != "" {
		t.Fatalf("user quota override lost: %+v", oa)
	}
	if oa.BaseURL != BuiltinPresets["openai"].BaseURL {
		t.Fatalf("preset baseUrl lost: %+v", oa)
	}
}

func TestPresetProviderConfigForAllBuiltins(t *testing.T) {
	for name := range BuiltinPresets {
		pc, err := PresetProviderConfig(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if BuiltinPresets[name].Type == "custom" && pc.ModelsURL == "" {
			t.Fatalf("custom preset %s missing ModelsURL", name)
		}
		cfg := &Config{Listen: "127.0.0.1:11435", Providers: map[string]ProviderConfig{name: pc}}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("preset %s invalid: %v", name, err)
		}
	}
}

func TestBuiltinPresetNamesDeterministic(t *testing.T) {
	names := BuiltinPresetNames()
	if len(names) != len(BuiltinPresets) || names[0] != "deepseek" {
		t.Fatalf("unexpected order: %v", names)
	}
	if !strings.Contains(strings.Join(names, ","), "openai") {
		t.Fatal("openai preset missing")
	}
}

func TestOpenCodeGoLegacyQuotaFormatUpgrade(t *testing.T) {
	legacy := &QuotaFormat{
		Label: "OpenCode Go 用量",
		Values: map[string]string{
			"5小时": "usage.rolling.percent",
			"每周":  "usage.weekly.percent",
			"每月":  "usage.monthly.percent",
		},
		Compact: true,
	}
	pc := ApplyPreset("opencode-go", ProviderConfig{Type: "custom", QuotaURL: BuiltinPresets["opencode-go"].QuotaURL, QuotaFormat: legacy})
	if len(pc.QuotaFormat.Windows) != 3 || len(pc.QuotaFormat.Values) != 0 {
		t.Fatalf("legacy quotaFormat not upgraded: %+v", pc.QuotaFormat)
	}
	// 克隆后修改不能污染全局内置预设。
	pc.QuotaFormat.Windows[0].Label = "changed"
	if BuiltinPresets["opencode-go"].QuotaFormat.Windows[0].Label != "5 小时" {
		t.Fatalf("preset quotaFormat mutated: %+v", BuiltinPresets["opencode-go"].QuotaFormat)
	}
	// 用户自定义改过的 quotaFormat 不被覆盖。
	custom := &QuotaFormat{Label: "我的用量", Values: map[string]string{"自定义": "a.b"}}
	pc = ApplyPreset("opencode-go", ProviderConfig{Type: "custom", QuotaFormat: custom})
	if pc.QuotaFormat.Label != "我的用量" || pc.QuotaFormat.Values["自定义"] != "a.b" || len(pc.QuotaFormat.Windows) != 0 {
		t.Fatalf("custom quotaFormat overwritten: %+v", pc.QuotaFormat)
	}
}
