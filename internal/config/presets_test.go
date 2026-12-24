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
