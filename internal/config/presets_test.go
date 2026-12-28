package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
	if len(oa.Protocols) != 1 || oa.Protocols[0] != "responses" {
		t.Fatalf("openai preset missing protocols: %+v", oa)
	}
	// 完整预设目录只用于运行时，不再注入待持久化的 ProviderConfig。
	if oa.Catalog != nil {
		t.Fatalf("preset catalog must stay in memory: %+v", oa.Catalog)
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

func TestLoadDropsLegacyDerivedPresetCatalog(t *testing.T) {
	pc, err := PresetProviderConfig("openai")
	if err != nil {
		t.Fatal(err)
	}
	legacyCatalog := PresetCatalog(BuiltinPresets["openai"])
	pc.Catalog = append([]ModelCatalogEntry(nil), legacyCatalog...)
	doc := map[string]any{
		"listen":    "127.0.0.1:11435",
		"providers": map[string]any{"openai": pc},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers["openai"].Catalog != nil {
		t.Fatalf("legacy copied preset catalog was kept: %+v", cfg.Providers["openai"].Catalog)
	}
	if !cfg.PersistencePending() {
		t.Fatal("legacy catalog cleanup must be persisted on the next save")
	}
	cfg.MarkPersisted()
	if cfg.PersistencePending() {
		t.Fatal("cleanup must clear after a successful save")
	}

	pc.Catalog = []ModelCatalogEntry{{ID: "custom-model"}}
	doc["providers"] = map[string]any{"openai": pc}
	data, _ = json.Marshal(doc)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Providers["openai"].Catalog, pc.Catalog) {
		t.Fatalf("user catalog was dropped: %+v", cfg.Providers["openai"].Catalog)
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

func TestCommonProviderPresetEndpoints(t *testing.T) {
	tests := map[string]struct {
		baseURL  string
		keyEnv   string
		modelsAt string
	}{
		"moonshot":    {"https://api.moonshot.cn/v1", "MOONSHOT_API_KEY", "https://api.moonshot.cn/v1/models"},
		"zhipu":       {"https://open.bigmodel.cn/api/paas/v4", "ZHIPU_API_KEY", "https://open.bigmodel.cn/api/paas/v4/models"},
		"dashscope":   {"https://dashscope.aliyuncs.com/compatible-mode/v1", "DASHSCOPE_API_KEY", "https://dashscope.aliyuncs.com/compatible-mode/v1/models"},
		"siliconflow": {"https://api.siliconflow.cn/v1", "SILICONFLOW_API_KEY", "https://api.siliconflow.cn/v1/models"},
		"xai":         {"https://api.x.ai/v1", "XAI_API_KEY", "https://api.x.ai/v1/models"},
		"groq":        {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "https://api.groq.com/openai/v1/models"},
		"mistral":     {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "https://api.mistral.ai/v1/models"},
		"together":    {"https://api.together.xyz/v1", "TOGETHER_API_KEY", "https://api.together.xyz/v1/models"},
		"cerebras":    {"https://api.cerebras.ai/v1", "CEREBRAS_API_KEY", "https://api.cerebras.ai/v1/models"},
		"nvidia":      {"https://integrate.api.nvidia.com/v1", "NVIDIA_API_KEY", "https://integrate.api.nvidia.com/v1/models"},
		"ollama":      {"http://localhost:11434/v1", "", "http://localhost:11434/v1/models"},
		"lmstudio":    {"http://localhost:1234/v1", "", "http://localhost:1234/v1/models"},
	}
	for name, want := range tests {
		pc, err := PresetProviderConfig(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if pc.BaseURL != want.baseURL || pc.ModelsURL != want.modelsAt || pc.APIKeyEnv != want.keyEnv {
			t.Fatalf("%s preset = base %q models %q key env %q", name, pc.BaseURL, pc.ModelsURL, pc.APIKeyEnv)
		}
		if len(pc.Protocols) != 1 || pc.Protocols[0] != "openai" || pc.QuotaURL != "" {
			t.Fatalf("%s preset protocols/quota = %v / %q", name, pc.Protocols, pc.QuotaURL)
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
