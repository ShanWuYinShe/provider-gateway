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
	if oa.Type != "custom" {
		t.Fatalf("openai preset incomplete: %+v", oa)
	}
	// OpenAI 的旧计费端点已废弃，现行查询需要 Admin API key，预设里不再内置额度地址。
	if oa.QuotaURL != "" || oa.QuotaFormat != nil {
		t.Fatalf("openai preset must not carry a deprecated quota endpoint: %+v", oa)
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
	if !an.IsEnabled() || len(an.Protocols) != 1 || an.Protocols[0] != "anthropic" {
		t.Fatalf("anthropic preset incomplete: %+v", an)
	}
	// Anthropic 的用量查询需要 Admin / Analytics API key，预设里不再内置额度地址。
	if an.QuotaURL != "" || an.QuotaFormat != nil {
		t.Fatalf("anthropic preset must not carry an admin-key quota endpoint: %+v", an)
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
	for name, preset := range BuiltinPresets {
		if preset.Retired {
			continue // 已下线的预设不能再物化成渠道
		}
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
	type want struct {
		baseURL   string
		keyEnv    string
		modelsAt  string
		protocols []string
		anthropic string
		quotaURL  string
	}
	tests := map[string]want{
		"moonshot": {
			baseURL: "https://api.moonshot.cn/v1", keyEnv: "MOONSHOT_API_KEY",
			modelsAt: "https://api.moonshot.cn/v1/models", protocols: []string{"openai", "anthropic"},
			anthropic: "https://api.moonshot.cn/anthropic",
			quotaURL:  "https://api.moonshot.cn/v1/users/me/balance",
		},
		"zhipu": {
			baseURL: "https://open.bigmodel.cn/api/paas/v4", keyEnv: "ZHIPU_API_KEY",
			modelsAt: "https://open.bigmodel.cn/api/paas/v4/models", protocols: []string{"openai", "anthropic"},
			anthropic: "https://open.bigmodel.cn/api/anthropic",
			quotaURL:  "https://open.bigmodel.cn/api/monitor/usage/quota/limit",
		},
		"siliconflow": {
			baseURL: "https://api.siliconflow.cn/v1", keyEnv: "SILICONFLOW_API_KEY",
			modelsAt: "https://api.siliconflow.cn/v1/models", protocols: []string{"openai"},
			quotaURL: "https://api.siliconflow.cn/v1/user/info",
		},
		"minimax": {
			baseURL: "https://api.minimax.cn/v1", keyEnv: "MINIMAX_API_KEY",
			modelsAt: "https://api.minimax.cn/v1/models", protocols: []string{"openai", "responses", "anthropic"},
			anthropic: "https://api.minimax.chat/anthropic",
		},
		"ark": {
			baseURL: "https://ark.cn-beijing.volces.com/api/v3", keyEnv: "ARK_API_KEY",
			modelsAt: "https://ark.cn-beijing.volces.com/api/v3/models", protocols: []string{"openai", "anthropic"},
			anthropic: "https://ark.cn-beijing.volces.com/api/v3/anthropic",
		},
		"hunyuan": {
			baseURL: "https://api.hunyuan.cloud.tencent.com/v1", keyEnv: "HUNYUAN_API_KEY",
			modelsAt: "https://api.hunyuan.cloud.tencent.com/v1/models", protocols: []string{"openai", "anthropic"},
			anthropic: "https://api.hunyuan.cloud.tencent.com/anthropic",
		},
		"baichuan": {
			baseURL: "https://api.baichuan-ai.com/v1", keyEnv: "BAICHUAN_API_KEY",
			modelsAt: "https://api.baichuan-ai.com/v1/models", protocols: []string{"openai"},
		},
		"stepfun": {
			baseURL: "https://api.stepfun.com/v1", keyEnv: "STEPFUN_API_KEY",
			modelsAt: "https://api.stepfun.com/v1/models", protocols: []string{"openai", "anthropic"},
			anthropic: "https://api.stepfun.com",
			quotaURL:  "https://api.stepfun.com/step_plan/v1/usage",
		},
		"spark": {
			baseURL: "https://spark-api-open.xf-yun.com/v1", keyEnv: "SPARK_API_KEY",
			modelsAt: "https://spark-api-open.xf-yun.com/v1/models", protocols: []string{"openai"},
		},
		"xai": {
			baseURL: "https://api.x.ai/v1", keyEnv: "XAI_API_KEY",
			modelsAt: "https://api.x.ai/v1/models", protocols: []string{"openai"},
		},
		"groq": {
			baseURL: "https://api.groq.com/openai/v1", keyEnv: "GROQ_API_KEY",
			modelsAt: "https://api.groq.com/openai/v1/models", protocols: []string{"openai"},
		},
		"mistral": {
			baseURL: "https://api.mistral.ai/v1", keyEnv: "MISTRAL_API_KEY",
			modelsAt: "https://api.mistral.ai/v1/models", protocols: []string{"openai"},
		},
		"together": {
			baseURL: "https://api.together.xyz/v1", keyEnv: "TOGETHER_API_KEY",
			modelsAt: "https://api.together.xyz/v1/models", protocols: []string{"openai"},
		},
		"cerebras": {
			baseURL: "https://api.cerebras.ai/v1", keyEnv: "CEREBRAS_API_KEY",
			modelsAt: "https://api.cerebras.ai/v1/models", protocols: []string{"openai"},
		},
		"nvidia": {
			baseURL: "https://integrate.api.nvidia.com/v1", keyEnv: "NVIDIA_API_KEY",
			modelsAt: "https://integrate.api.nvidia.com/v1/models", protocols: []string{"openai"},
		},
		"ollama": {
			baseURL: "http://localhost:11434/v1", modelsAt: "http://localhost:11434/v1/models",
			protocols: []string{"openai"},
		},
		"lmstudio": {
			baseURL: "http://localhost:1234/v1", modelsAt: "http://localhost:1234/v1/models",
			protocols: []string{"openai"},
		},
	}
	for name, w := range tests {
		pc, err := PresetProviderConfig(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if pc.BaseURL != w.baseURL || pc.ModelsURL != w.modelsAt || pc.APIKeyEnv != w.keyEnv {
			t.Fatalf("%s preset = base %q models %q key env %q", name, pc.BaseURL, pc.ModelsURL, pc.APIKeyEnv)
		}
		if len(pc.Protocols) != len(w.protocols) {
			t.Fatalf("%s preset protocols = %v, want %v", name, pc.Protocols, w.protocols)
		}
		for i, p := range w.protocols {
			if pc.Protocols[i] != p {
				t.Fatalf("%s preset protocols = %v, want %v", name, pc.Protocols, w.protocols)
			}
		}
		if pc.QuotaURL != w.quotaURL {
			t.Fatalf("%s preset quota = %q, want %q", name, pc.QuotaURL, w.quotaURL)
		}
		if w.anthropic == "" {
			if _, ok := pc.ProtocolURLs["anthropic"]; ok {
				t.Fatalf("%s must not override the anthropic base url", name)
			}
		} else if pc.ProtocolURLs["anthropic"] != w.anthropic {
			t.Fatalf("%s anthropic base = %q, want %q", name, pc.ProtocolURLs["anthropic"], w.anthropic)
		}
	}
}

// TestBuiltinPresetQuotaIsSelfConsistent 保证内置预设在「声明了额度地址」时一定配上可用的取数规则。
// 防止出现「地址其实指向模型列表」这类永远不会成功的配置。
func TestBuiltinPresetQuotaIsSelfConsistent(t *testing.T) {
	for name, preset := range BuiltinPresets {
		if preset.Type != "custom" {
			// workbuddy 等类型走桌面登录态取额度，quotaFormat 只带展示标签、没有取数路径。
			if preset.QuotaURL != "" {
				t.Fatalf("%s has quotaUrl but is not a custom-type preset", name)
			}
			continue
		}
		if preset.QuotaURL == "" {
			if preset.QuotaFormat != nil {
				t.Fatalf("%s has quotaFormat but no quotaUrl", name)
			}
			continue
		}
		if !strings.HasPrefix(preset.QuotaURL, "https://") {
			t.Fatalf("%s quotaUrl %q must be an https url", name, preset.QuotaURL)
		}
		if preset.QuotaFormat == nil {
			t.Fatalf("%s has quotaUrl %q but no quotaFormat", name, preset.QuotaURL)
		}
		if err := validateQuotaFormat(preset.QuotaFormat); err != nil {
			t.Fatalf("%s quotaFormat invalid: %v", name, err)
		}
	}
}

func TestDomesticPresetsAreGroupedAndComplete(t *testing.T) {
	domestic := []string{
		"deepseek", "minimax", "ark", "hunyuan", "baichuan", "stepfun", "spark",
		"moonshot", "zhipu", "siliconflow", "workbuddy",
	}
	for _, name := range domestic {
		preset, ok := BuiltinPresets[name]
		if !ok {
			t.Fatalf("missing domestic preset %s", name)
		}
		if preset.Region != "cn" {
			t.Fatalf("%s region = %q, want cn", name, preset.Region)
		}
	}
	for name, preset := range BuiltinPresets {
		switch preset.Region {
		case "", "cn", "global", "local":
		default:
			t.Fatalf("%s has invalid region %q", name, preset.Region)
		}
		if preset.Type == "custom" {
			if preset.ModelsURL == "" {
				t.Fatalf("custom preset %s missing ModelsURL", name)
			}
			if !strings.HasPrefix(preset.ModelsURL, "http") {
				t.Fatalf("%s models url = %q", name, preset.ModelsURL)
			}
		}
	}
	// 国内厂商排在海外之前，方便在「添加渠道」里一眼看到。
	names := BuiltinPresetNames()
	seenGlobal := false
	for _, name := range names {
		if BuiltinPresets[name].Region == "global" {
			seenGlobal = true
			continue
		}
		if seenGlobal && BuiltinPresets[name].Region == "cn" {
			t.Fatalf("domestic preset %s ordered after overseas ones: %v", name, names)
		}
	}
}

func TestBuiltinPresetNamesDeterministic(t *testing.T) {
	names := BuiltinPresetNames()
	offered := 0
	for _, preset := range BuiltinPresets {
		if !preset.Retired {
			offered++
		}
	}
	if len(names) != offered || names[0] != "deepseek" {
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

// TestRetiredPresetsAreNotOffered 保证已下线的预设不再出现在「添加渠道」，
// 也不能再新建成渠道。
func TestRetiredPresetsAreNotOffered(t *testing.T) {
	retired := []string{}
	for name, preset := range BuiltinPresets {
		if preset.Retired {
			retired = append(retired, name)
		}
	}
	if len(retired) == 0 {
		t.Fatal("expected at least one retired built-in preset")
	}
	offered := BuiltinPresetNames()
	for _, name := range retired {
		for _, n := range offered {
			if n == name {
				t.Fatalf("retired preset %q must not be offered", name)
			}
		}
		if _, err := PresetProviderConfig(name); err == nil {
			t.Fatalf("retired preset %q must not be materialized into a channel", name)
		}
	}
}

// TestRetiredPresetKeepsOldConfigWorking 保证下线不影响老配置：
// 只写了 enabled 的同名渠道仍能补齐地址与协议，并通过配置校验。
func TestRetiredPresetKeepsOldConfigWorking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11436",
		"providers": map[string]any{
			"qianfan":   map[string]any{"enabled": true},
			"dashscope": map[string]any{"enabled": true},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("config with retired presets must still load: %v", err)
	}
	for _, name := range []string{"qianfan", "dashscope"} {
		pc := cfg.Providers[name]
		if pc.BaseURL == "" || pc.ModelsURL == "" || len(pc.Protocols) == 0 {
			t.Fatalf("retired preset %q config not filled: %+v", name, pc)
		}
		if pc.Type != "custom" {
			t.Fatalf("retired preset %q type = %q, want custom", name, pc.Type)
		}
	}
}
