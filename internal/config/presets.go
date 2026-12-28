package config

import (
	"fmt"
	"reflect"
	"sort"
)

// BuiltinPreset describes a provider that ships with the gateway. Users can
// enable it by name without writing protocol URLs, model catalogs or
// quotaFormat JSON paths by hand. Built-in presets take precedence over
// provider-specific heuristics in the runtime.
type BuiltinPreset struct {
	Name         string
	Type         string // custom / workbuddy（openai-compatible 仅兼容旧配置）
	Label        string
	Description  string
	APIKeyEnv    string
	BaseURL      string
	Protocols    []string
	ProtocolURLs map[string]string
	ModelsURL    string
	QuotaURL     string
	QuotaFormat  *QuotaFormat
	QuotaKind    string // balance / usage / credits / custom; docs + UI hint
	Catalog      []ModelCatalogEntry
	CatalogFn    func() []ModelCatalogEntry // 大体积内置静态目录按需生成
	Enabled      bool                       // default enabled state when first added to a config
}

// BuiltinPresets are ready-to-use provider definitions. The quotaFormat paths
// are the built-in equivalents of what users previously had to configure
// manually on a `custom` endpoint.
var BuiltinPresets = map[string]BuiltinPreset{
	"openai": {
		Name:        "openai",
		Type:        "custom",
		Label:       "OpenAI",
		Description: "OpenAI Responses API（含 Codex 思考等级，含 Persistent mode）",
		APIKeyEnv:   "OPENAI_API_KEY",
		BaseURL:     "https://api.openai.com/v1",
		Protocols:   []string{"responses"},
		ModelsURL:   "https://api.openai.com/v1/models",
		QuotaURL:    "https://api.openai.com/v1/dashboard/billing/subscription",
		QuotaFormat: &QuotaFormat{
			Label: "OpenAI 订阅额度", Unit: "USD",
			Total:    "hard_limit_usd",
			ResetsAt: "access_until",
			Compact:  true,
		},
		QuotaKind: "balance",
		Enabled:   false,
		Catalog: []ModelCatalogEntry{
			{
				ID: "gpt-6.3-astra", Format: "responses",
				Reasoning:       true,
				ReasoningLevels: []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"},
			},
		},
	},
	"openrouter": {
		Name:        "openrouter",
		Type:        "custom",
		Label:       "OpenRouter",
		Description: "OpenRouter 统一 API 与额度 / credits 查询",
		APIKeyEnv:   "OPENROUTER_API_KEY",
		BaseURL:     "https://openrouter.ai/api/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://openrouter.ai/api/v1/models",
		QuotaURL:    "https://openrouter.ai/api/v1/key",
		QuotaFormat: &QuotaFormat{
			Label: "OpenRouter 额度", Unit: "USD",
			Remaining: "data.limit_remaining",
			Compact:   true,
		},
		QuotaKind: "credits",
		Enabled:   false,
		Catalog: []ModelCatalogEntry{
			{ID: "meta/muse-ember-1.1:free"},
		},
	},
	"anthropic": {
		Name:        "anthropic",
		Type:        "custom",
		Label:       "Anthropic",
		Description: "Anthropic Messages API，带原生额度与限流窗口",
		APIKeyEnv:   "ANTHROPIC_API_KEY",
		BaseURL:     "https://api.anthropic.com",
		Protocols:   []string{"anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.anthropic.com",
		},
		ModelsURL: "https://api.anthropic.com/v1/models",
		QuotaURL:  "https://api.anthropic.com/v1/usage",
		QuotaFormat: &QuotaFormat{
			Label:     "Anthropic 用量",
			Total:     "data.limit",
			Used:      "data.usage",
			ResetsAt:  "data.reset_at",
			Unlimited: "data.unlimited",
			Compact:   true,
		},
		QuotaKind: "usage",
		Enabled:   false,
	},
	"gemini": {
		Name:        "gemini",
		Type:        "custom",
		Label:       "Google Gemini",
		Description: "Gemini OpenAI 兼容端点 / 模型列表 / 配额信息",
		APIKeyEnv:   "GEMINI_API_KEY",
		BaseURL:     "https://generativelanguage.googleapis.com/v1beta/openai",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://generativelanguage.googleapis.com/v1beta/openai/models",
		QuotaURL:    "https://generativelanguage.googleapis.com/v1beta/models",
		QuotaKind:   "custom",
		Enabled:     false,
	},
	"moonshot": {
		Name:        "moonshot",
		Type:        "custom",
		Label:       "Moonshot / Kimi",
		Description: "月之暗面 Kimi 官方 API（OpenAI 兼容）",
		APIKeyEnv:   "MOONSHOT_API_KEY",
		BaseURL:     "https://api.moonshot.cn/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.moonshot.cn/v1/models",
		Enabled:     false,
	},
	"zhipu": {
		Name:        "zhipu",
		Type:        "custom",
		Label:       "智谱 GLM",
		Description: "智谱 BigModel 官方 API（OpenAI 兼容）",
		APIKeyEnv:   "ZHIPU_API_KEY",
		BaseURL:     "https://open.bigmodel.cn/api/paas/v4",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://open.bigmodel.cn/api/paas/v4/models",
		Enabled:     false,
	},
	"dashscope": {
		Name:        "dashscope",
		Type:        "custom",
		Label:       "阿里云百炼",
		Description: "通义千问 / 百炼 OpenAI 兼容端点",
		APIKeyEnv:   "DASHSCOPE_API_KEY",
		BaseURL:     "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://dashscope.aliyuncs.com/compatible-mode/v1/models",
		Enabled:     false,
	},
	"siliconflow": {
		Name:        "siliconflow",
		Type:        "custom",
		Label:       "硅基流动",
		Description: "SiliconFlow 托管模型（OpenAI 兼容）",
		APIKeyEnv:   "SILICONFLOW_API_KEY",
		BaseURL:     "https://api.siliconflow.cn/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.siliconflow.cn/v1/models",
		Enabled:     false,
	},
	"xai": {
		Name:        "xai",
		Type:        "custom",
		Label:       "xAI",
		Description: "xAI Grok 官方 API（OpenAI 兼容）",
		APIKeyEnv:   "XAI_API_KEY",
		BaseURL:     "https://api.x.ai/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.x.ai/v1/models",
		Enabled:     false,
	},
	"groq": {
		Name:        "groq",
		Type:        "custom",
		Label:       "Groq",
		Description: "Groq 低延迟推理 API（OpenAI 兼容）",
		APIKeyEnv:   "GROQ_API_KEY",
		BaseURL:     "https://api.groq.com/openai/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.groq.com/openai/v1/models",
		Enabled:     false,
	},
	"mistral": {
		Name:        "mistral",
		Type:        "custom",
		Label:       "Mistral AI",
		Description: "Mistral 官方 API（OpenAI 兼容）",
		APIKeyEnv:   "MISTRAL_API_KEY",
		BaseURL:     "https://api.mistral.ai/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.mistral.ai/v1/models",
		Enabled:     false,
	},
	"together": {
		Name:        "together",
		Type:        "custom",
		Label:       "Together AI",
		Description: "Together AI 托管模型（OpenAI 兼容）",
		APIKeyEnv:   "TOGETHER_API_KEY",
		BaseURL:     "https://api.together.xyz/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.together.xyz/v1/models",
		Enabled:     false,
	},
	"cerebras": {
		Name:        "cerebras",
		Type:        "custom",
		Label:       "Cerebras",
		Description: "Cerebras Inference API（OpenAI 兼容）",
		APIKeyEnv:   "CEREBRAS_API_KEY",
		BaseURL:     "https://api.cerebras.ai/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.cerebras.ai/v1/models",
		Enabled:     false,
	},
	"nvidia": {
		Name:        "nvidia",
		Type:        "custom",
		Label:       "NVIDIA NIM",
		Description: "NVIDIA API Catalog / NIM（OpenAI 兼容）",
		APIKeyEnv:   "NVIDIA_API_KEY",
		BaseURL:     "https://integrate.api.nvidia.com/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://integrate.api.nvidia.com/v1/models",
		Enabled:     false,
	},
	"ollama": {
		Name:        "ollama",
		Type:        "custom",
		Label:       "Ollama（本机）",
		Description: "本机 Ollama OpenAI 兼容服务，无需 API Key",
		BaseURL:     "http://localhost:11434/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "http://localhost:11434/v1/models",
		Enabled:     false,
	},
	"lmstudio": {
		Name:        "lmstudio",
		Type:        "custom",
		Label:       "LM Studio（本机）",
		Description: "本机 LM Studio OpenAI 兼容服务，无需 API Key",
		BaseURL:     "http://localhost:1234/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "http://localhost:1234/v1/models",
		Enabled:     false,
	},
	"deepseek": {
		Name:        "deepseek",
		Type:        "custom",
		Label:       "DeepSeek 官方",
		Description: "DeepSeek 官方 API（三协议直通 + 余额查询）",
		APIKeyEnv:   "DEEPSEEK_API_KEY",
		BaseURL:     "https://api.deepseek.com",
		Protocols:   []string{"openai", "anthropic", "responses"},
		ProtocolURLs: map[string]string{
			"openai":    "https://api.deepseek.com",
			"anthropic": "https://api.deepseek.com/anthropic",
			"responses": "https://api.deepseek.com",
		},
		ModelsURL: "https://api.deepseek.com/models",
		Catalog: []ModelCatalogEntry{
			{ID: "deepseek-flash", ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text", "image"}, Reasoning: true, ReasoningLevels: []string{"low", "high", "max"}},
			{ID: "deepseek-v4-pro", ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text"}, Reasoning: true, ReasoningLevels: []string{"high", "max"}},
		},
		QuotaURL: "https://api.deepseek.com/user/balance",
		QuotaFormat: &QuotaFormat{
			Label: "DeepSeek 余额", Unit: "CNY",
			Remaining: "balance_infos[0].total_balance",
			Compact:   true,
		},
		QuotaKind: "balance",
		Enabled:   true,
	},
	"opencode-go": {
		Name:        "opencode-go",
		Type:        "custom",
		Label:       "OpenCode Go",
		Description: "OpenCode Go 三协议网关与用量窗口",
		APIKeyEnv:   "OPENCODE_GO_API_KEY",
		BaseURL:     "https://opencode.ai/inference/go",
		Protocols:   []string{"openai", "anthropic", "responses"},
		ProtocolURLs: map[string]string{
			"openai":    "https://opencode.ai/inference/go/openai/v1",
			"anthropic": "https://opencode.ai/inference/go/anthropic",
			"responses": "https://opencode.ai/inference/go/openai/v1",
		},
		ModelsURL: "https://opencode.ai/inference/go/openai/v1/models",
		CatalogFn: opencodeGoPresetCatalog,
		QuotaURL:  "https://opencode.ai/inference/go/v1/usage",
		QuotaFormat: &QuotaFormat{
			Label: "OpenCode Go 用量",
			Windows: []QuotaWindowFormat{
				{Label: "5 小时", Percent: "usage.rolling.percent", Status: "usage.rolling.status", ResetsAt: "usage.rolling.resetsAt"},
				{Label: "每周", Percent: "usage.weekly.percent", Status: "usage.weekly.status", ResetsAt: "usage.weekly.resetsAt"},
				{Label: "每月", Percent: "usage.monthly.percent", Status: "usage.monthly.status", ResetsAt: "usage.monthly.resetsAt"},
			},
			Compact: true,
		},
		QuotaKind: "usage",
		Enabled:   true,
	},
	"workbuddy": {
		Name:        "workbuddy",
		Type:        "workbuddy",
		Label:       "WorkBuddy 国内版",
		Description: "复用本机 WorkBuddy 桌面登录态，查询积分包余额",
		QuotaFormat: &QuotaFormat{
			Label:   "WorkBuddy 积分",
			Compact: true,
		},
		QuotaKind: "credits",
		Enabled:   true,
	},
	"workbuddy-ai": {
		Name:        "workbuddy-ai",
		Type:        "workbuddy",
		Label:       "WorkBuddy 国际版",
		Description: "复用本机 WorkBuddy AI 桌面登录态，查询积分包余额",
		QuotaFormat: &QuotaFormat{
			Label:   "WorkBuddy 积分",
			Compact: true,
		},
		QuotaKind: "credits",
		Enabled:   true,
	},
}

// BuiltinPresetNames returns preset names in deterministic display order.
func BuiltinPresetNames() []string {
	names := make([]string, 0, len(BuiltinPresets))
	for n := range BuiltinPresets {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		pi, oki := builtinOrder[names[i]]
		pj, okj := builtinOrder[names[j]]
		if oki && okj {
			return pi < pj
		}
		if oki != okj {
			return oki
		}
		return names[i] < names[j]
	})
	return names
}

var builtinOrder = map[string]int{
	"deepseek": 0, "opencode-go": 1, "workbuddy": 2, "workbuddy-ai": 3,
	"openai": 4, "openrouter": 5, "anthropic": 6, "gemini": 7,
	"moonshot": 8, "zhipu": 9, "dashscope": 10, "siliconflow": 11,
	"xai": 12, "groq": 13, "mistral": 14, "together": 15,
	"cerebras": 16, "nvidia": 17, "ollama": 18, "lmstudio": 19,
}

// PresetForConfig 返回匹配的内置预设，并保留用户显式设置（URL / quotaFormat 等）的优先级。
// 自定义端点仍可被命名为其它的内置 provider 名称；公开 API provider 统一为 custom。
func PresetForConfig(name string, pc ProviderConfig) (BuiltinPreset, bool) {
	if preset, ok := BuiltinPresets[name]; ok && (preset.Type == "custom" || preset.Type == pc.Type || pc.Type == "") {
		return preset, true
	}
	if pc.Type != "" {
		effectiveType := pc.Type
		if effectiveType == "custom" {
			effectiveType = name
		}
		if preset, ok := BuiltinPresets[effectiveType]; ok && preset.Type == "custom" {
			return preset, true
		}
	}
	return BuiltinPreset{}, false
}

// ApplyPreset fills missing fields of pc from its built-in preset.
func ApplyPreset(name string, pc ProviderConfig) ProviderConfig {
	preset, ok := BuiltinPresets[name]
	if !ok {
		return pc
	}
	// 旧版 deepseek / opencode-go 类型归一化为 custom；
	// 用户显式设置的其它类型（如 openai-compatible）保持兼容。
	if IsLegacyProviderType(pc.Type) {
		pc.Type = preset.Type
	}

	if pc.Type == "" {
		pc.Type = preset.Type
	}
	if pc.APIKeyEnv == "" {
		pc.APIKeyEnv = preset.APIKeyEnv
	}
	if pc.BaseURL == "" {
		pc.BaseURL = preset.BaseURL
	}
	if pc.Protocols == nil && len(preset.Protocols) > 0 {
		pc.Protocols = append([]string(nil), preset.Protocols...)
	}
	if pc.ProtocolURLs == nil && len(preset.ProtocolURLs) > 0 {
		pc.ProtocolURLs = make(map[string]string, len(preset.ProtocolURLs))
		for k, v := range preset.ProtocolURLs {
			pc.ProtocolURLs[k] = v
		}
	}
	if pc.ModelsURL == "" {
		pc.ModelsURL = preset.ModelsURL
	}
	if pc.QuotaURL == "" {
		pc.QuotaURL = preset.QuotaURL
	}
	if preset.QuotaFormat != nil && (pc.QuotaURL != "" || preset.QuotaURL != "") {
		if pc.QuotaFormat == nil {
			pc.QuotaFormat = cloneQuotaFormat(preset.QuotaFormat)
		} else if isLegacyOpenCodeGoQuotaFormat(pc.QuotaFormat) {
			pc.QuotaFormat = cloneQuotaFormat(preset.QuotaFormat)
		}
	}
	return pc
}

// dropDerivedPresetCatalog 移除旧版本误写入配置的内置目录。内置目录的权威来源
// 是代码中的预设，运行时按需生成即可；只有用户显式改过的目录才需要落盘。
func dropDerivedPresetCatalog(name string, pc ProviderConfig) (ProviderConfig, bool) {
	preset, ok := BuiltinPresets[name]
	if !ok || pc.Catalog == nil || (preset.CatalogFn == nil && len(preset.Catalog) == 0) {
		return pc, false
	}
	if reflect.DeepEqual(pc.Catalog, PresetCatalog(preset)) {
		pc.Catalog = nil
		return pc, true
	}
	return pc, false
}

// PresetProviderConfig builds a ProviderConfig for a built-in preset.
func PresetProviderConfig(name string) (ProviderConfig, error) {
	preset, ok := BuiltinPresets[name]
	if !ok {
		return ProviderConfig{}, fmt.Errorf("unknown built-in preset %q", name)
	}
	pc := ProviderConfig{
		Type:         preset.Type,
		APIKeyEnv:    preset.APIKeyEnv,
		BaseURL:      preset.BaseURL,
		Protocols:    append([]string(nil), preset.Protocols...),
		ProtocolURLs: preset.ProtocolURLs,
		ModelsURL:    preset.ModelsURL,
		QuotaURL:     preset.QuotaURL,
		QuotaFormat:  preset.QuotaFormat,
	}
	enabled := preset.Enabled
	pc.Enabled = &enabled
	return pc, nil
}

// PresetCatalog 返回内置预设的静态模型目录。
func PresetCatalog(p BuiltinPreset) []ModelCatalogEntry {
	if p.CatalogFn != nil {
		return append([]ModelCatalogEntry(nil), p.CatalogFn()...)
	}
	return append([]ModelCatalogEntry(nil), p.Catalog...)
}

func cloneQuotaFormat(q *QuotaFormat) *QuotaFormat {
	if q == nil {
		return nil
	}
	c := *q
	if q.Values != nil {
		c.Values = make(map[string]string, len(q.Values))
		for k, v := range q.Values {
			c.Values[k] = v
		}
	}
	if q.Windows != nil {
		c.Windows = append([]QuotaWindowFormat(nil), q.Windows...)
	}
	return &c
}

// isLegacyOpenCodeGoQuotaFormat 识别早期预设自动写入的旧 values 映射，允许平滑升级；
// 用户自行改过的 quotaFormat 不匹配此精确结构，保持不动。
func isLegacyOpenCodeGoQuotaFormat(q *QuotaFormat) bool {
	if q.Label != "OpenCode Go 用量" || !q.Compact || len(q.Windows) != 0 || len(q.Values) != 3 ||
		q.Total != "" || q.Used != "" || q.Remaining != "" || q.Unlimited != "" || q.ResetsAt != "" || q.Unit != "" {
		return false
	}
	return q.Values["5小时"] == "usage.rolling.percent" &&
		q.Values["每周"] == "usage.weekly.percent" &&
		q.Values["每月"] == "usage.monthly.percent"
}
