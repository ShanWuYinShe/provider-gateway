package config

import (
	"fmt"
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
	QuotaAuth    string // 额度查询鉴权写法：bearer（默认）/ raw / auto
	QuotaKind    string // balance / usage / credits / custom; docs + UI hint
	Region       string // 展示分组：cn=国内、global=海外、local=本机；留空按 global 处理
	Catalog      []ModelCatalogEntry
	CatalogFn    func() []ModelCatalogEntry // 大体积内置静态目录按需生成
	Enabled      bool                       // default enabled state when first added to a config
	// Retired：预设已下线。不再出现在「添加渠道」，也不能新建成渠道；
	// 但老配置里同名的渠道仍按这份预设补齐地址与协议，不会因为下线而启动失败。
	Retired bool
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
		// OpenAI 官方的 dashboard/billing 额度端点已废弃（普通 sk- key 只会 403/404），
		// 现行查询方式是 Admin API（/v1/organization/costs、/v1/organization/usage/*），
		// 需要独立的 Admin API key，因此不内置进预设。
		Enabled: false,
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
		Description: "Anthropic Messages API",
		APIKeyEnv:   "ANTHROPIC_API_KEY",
		BaseURL:     "https://api.anthropic.com",
		Protocols:   []string{"anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.anthropic.com",
		},
		ModelsURL: "https://api.anthropic.com/v1/models",
		// Anthropic 现行的用量/限流查询都在 Admin API 与 Analytics API 上
		// （/v1/organizations/usage_report/*、/v1/organizations/analytics/*、rate limits），
		// 需要 Admin API key 或 Analytics API key，普通推理 key 查不到，因此不内置进预设。
		Enabled: false,
	},
	"gemini": {
		Name:        "gemini",
		Type:        "custom",
		Label:       "Google Gemini",
		Description: "Gemini OpenAI 兼容端点 / 模型列表",
		APIKeyEnv:   "GEMINI_API_KEY",
		BaseURL:     "https://generativelanguage.googleapis.com/v1beta/openai",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://generativelanguage.googleapis.com/v1beta/openai/models",
		// Google AI Studio 没有余额 / 额度接口，模型列表接口要 x-goog-api-key 头
		// （网关额度查询只发 Bearer），配了只会一直 401，故不配置额度查询。
		Enabled: false,
	},
	"moonshot": {
		Name:        "moonshot",
		Type:        "custom",
		Label:       "Moonshot / Kimi",
		Description: "月之暗面 Kimi 官方 API（OpenAI 兼容 + Anthropic 兼容）",
		APIKeyEnv:   "MOONSHOT_API_KEY",
		BaseURL:     "https://api.moonshot.cn/v1",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.moonshot.cn/anthropic",
		},
		ModelsURL: "https://api.moonshot.cn/v1/models",
		// Moonshot 官方「查询余额」接口：Bearer API Key 即可，
		// 返回可用余额与充值 / 赠送余额（人民币）。
		QuotaURL: "https://api.moonshot.cn/v1/users/me/balance",
		QuotaFormat: &QuotaFormat{
			Label: "Kimi 余额", Unit: "CNY",
			Remaining: "data.available_balance",
			Values: map[string]string{
				"充值余额": "data.cash_balance",
				"赠送余额": "data.voucher_balance",
			},
		},
		QuotaKind: "balance",
		Region:    "cn",
		Enabled:   false,
	},
	"zhipu": {
		Name:        "zhipu",
		Type:        "custom",
		Label:       "智谱 GLM",
		Description: "智谱 BigModel 官方 API（OpenAI 兼容 + Anthropic 兼容）",
		APIKeyEnv:   "ZHIPU_API_KEY",
		BaseURL:     "https://open.bigmodel.cn/api/paas/v4",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://open.bigmodel.cn/api/anthropic",
		},
		ModelsURL: "https://open.bigmodel.cn/api/paas/v4/models",
		// 智谱控制台同款额度接口（开放平台自用）：Bearer API Key 即可。
		// limits 的顺序固定为 5 小时滚动窗口、每周窗口、内置工具 30 天次数；
		// 非 Coding Plan 账号返回字段更少，optional 模式下按「未提供」跳过。
		QuotaURL: "https://open.bigmodel.cn/api/monitor/usage/quota/limit",
		QuotaFormat: &QuotaFormat{
			Label: "GLM Coding Plan 额度",
			Windows: []QuotaWindowFormat{
				{Label: "5 小时", Percent: "data.limits[0].percentage", ResetsAt: "data.limits[0].nextResetTime"},
				{Label: "每周", Percent: "data.limits[1].percentage", ResetsAt: "data.limits[1].nextResetTime"},
			},
			Values: map[string]string{
				"5 小时剩余积分": "data.limits[0].remaining",
				"每周剩余积分":   "data.limits[1].remaining",
			},
			Optional: true,
			Compact:  true,
		},
		// 智谱开放平台监控接口用裸 key（不带 Bearer 前缀），与推理接口的写法不同。
		QuotaAuth: "raw",
		QuotaKind: "usage",
		Region:    "cn",
		Enabled:   false,
	},
	// 已下线：阿里系不再内置。老配置里的同名渠道仍按这份预设补齐地址。
	"dashscope": {
		Name:        "dashscope",
		Type:        "custom",
		Label:       "阿里云百炼",
		Description: "通义千问 / 百炼 OpenAI 兼容端点（Anthropic 走 Claude Code 入口）",
		APIKeyEnv:   "DASHSCOPE_API_KEY",
		BaseURL:     "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://dashscope.aliyuncs.com/api/v2/apps/claude-code-proxy",
		},
		ModelsURL: "https://dashscope.aliyuncs.com/compatible-mode/v1/models",
		Region:    "cn",
		Enabled:   false,
		Retired:   true,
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
		QuotaURL:    "https://api.siliconflow.cn/v1/user/info",
		QuotaFormat: &QuotaFormat{
			Label:     "硅基流动余额",
			Unit:      "CNY",
			Total:     "data.totalBalance",
			Remaining: "data.balance",
			Compact:   true,
		},
		QuotaKind: "balance",
		Region:    "cn",
		Enabled:   false,
	},
	"minimax": {
		Name:        "minimax",
		Type:        "custom",
		Label:       "MiniMax 海螺",
		Description: "MiniMax 官方 API（OpenAI / Responses / Anthropic 三协议）",
		APIKeyEnv:   "MINIMAX_API_KEY",
		BaseURL:     "https://api.minimax.cn/v1",
		Protocols:   []string{"openai", "responses", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.minimax.chat/anthropic",
		},
		ModelsURL: "https://api.minimax.cn/v1/models",
		Region:    "cn",
		Enabled:   false,
	},
	"ark": {
		Name:        "ark",
		Type:        "custom",
		Label:       "火山方舟（豆包）",
		Description: "火山引擎方舟大模型（OpenAI 兼容 + Anthropic 兼容）",
		APIKeyEnv:   "ARK_API_KEY",
		BaseURL:     "https://ark.cn-beijing.volces.com/api/v3",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://ark.cn-beijing.volces.com/api/v3/anthropic",
		},
		ModelsURL: "https://ark.cn-beijing.volces.com/api/v3/models",
		Region:    "cn",
		Enabled:   false,
	},
	"hunyuan": {
		Name:        "hunyuan",
		Type:        "custom",
		Label:       "腾讯混元",
		Description: "腾讯混元大模型（OpenAI 兼容 + Anthropic 兼容）",
		APIKeyEnv:   "HUNYUAN_API_KEY",
		BaseURL:     "https://api.hunyuan.cloud.tencent.com/v1",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.hunyuan.cloud.tencent.com/anthropic",
		},
		ModelsURL: "https://api.hunyuan.cloud.tencent.com/v1/models",
		Region:    "cn",
		Enabled:   false,
	},
	// 已下线：百度系不再内置。老配置里的同名渠道仍按这份预设补齐地址。
	"qianfan": {
		Name:        "qianfan",
		Type:        "custom",
		Label:       "百度千帆",
		Description: "百度智能云千帆 ModelBuilder v2（OpenAI 兼容）",
		APIKeyEnv:   "QIANFAN_API_KEY",
		BaseURL:     "https://qianfan.baidubce.com/v2",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://qianfan.baidubce.com/v2/models",
		Region:      "cn",
		Enabled:     false,
		Retired:     true,
	},
	"baichuan": {
		Name:        "baichuan",
		Type:        "custom",
		Label:       "百川智能",
		Description: "百川智能 Baichuan 官方 API（OpenAI 兼容）",
		APIKeyEnv:   "BAICHUAN_API_KEY",
		BaseURL:     "https://api.baichuan-ai.com/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://api.baichuan-ai.com/v1/models",
		Region:      "cn",
		Enabled:     false,
	},
	"stepfun": {
		Name:        "stepfun",
		Type:        "custom",
		Label:       "阶跃星辰",
		Description: "阶跃星辰 StepFun 官方 API（OpenAI 兼容 + Anthropic 兼容）",
		APIKeyEnv:   "STEPFUN_API_KEY",
		BaseURL:     "https://api.stepfun.com/v1",
		Protocols:   []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{
			"anthropic": "https://api.stepfun.com",
		},
		ModelsURL: "https://api.stepfun.com/v1/models",
		// 阶跃官方「查询套餐用量」接口：只给总额度与剩余额度（Credit 单位）。
		// 非 Step Plan 账号没有额度包，optional 模式下按「未提供」跳过。
		QuotaURL: "https://api.stepfun.com/step_plan/v1/usage",
		QuotaFormat: &QuotaFormat{
			Label: "Step Plan 额度", Unit: "Credit",
			Total:     "quota.credit_buckets[0].total",
			Remaining: "quota.credit_buckets[0].remaining",
			Optional:  true,
			Compact:   true,
		},
		QuotaKind: "balance",
		Region:    "cn",
		Enabled:   false,
	},
	"spark": {
		Name:        "spark",
		Type:        "custom",
		Label:       "讯飞星火",
		Description: "讯飞星火开放平台（OpenAI 兼容）",
		APIKeyEnv:   "SPARK_API_KEY",
		BaseURL:     "https://spark-api-open.xf-yun.com/v1",
		Protocols:   []string{"openai"},
		ModelsURL:   "https://spark-api-open.xf-yun.com/v1/models",
		Region:      "cn",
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
		Region:      "local",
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
		Region:      "local",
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
		Region:    "cn",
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
		Region:    "cn",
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
		Region:    "global",
		Enabled:   true,
	},
}

// BuiltinPresetNames returns preset names in deterministic display order.
func BuiltinPresetNames() []string {
	names := make([]string, 0, len(BuiltinPresets))
	for n, preset := range BuiltinPresets {
		if preset.Retired {
			continue // 已下线的预设不再出现在「添加渠道」
		}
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

// builtinOrder 决定「添加渠道」里的预设展示顺序：国内厂商在前，其次海外，最后本机服务。
var builtinOrder = map[string]int{
	"deepseek": 0, "minimax": 1, "ark": 2, "hunyuan": 3, "qianfan": 4,
	"baichuan": 5, "stepfun": 6, "spark": 7, "moonshot": 8, "zhipu": 9,
	"dashscope": 10, "siliconflow": 11,
	"opencode-go": 12, "workbuddy": 13, "workbuddy-ai": 14,
	"openai": 15, "openrouter": 16, "anthropic": 17, "gemini": 18,
	"xai": 19, "groq": 20, "mistral": 21, "together": 22,
	"cerebras": 23, "nvidia": 24, "ollama": 25, "lmstudio": 26,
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
	// 用户自建的同名渠道指向别的地址时（例：用户自己的 minimax 指向 api.minimax.io，
	// 而内置 minimax 预设指向 api.minimax.cn），两者其实是不同的服务：预设里的绝对地址
	// （模型 / 额度 / 协议入口）属于另一台服务器，混用会查错域名。这种情况只补齐与地址
	// 无关的字段（类型、密钥环境变量），其余保持用户自己的配置。
	userOwnEndpoint := pc.BaseURL != "" && pc.BaseURL != preset.BaseURL
	if pc.BaseURL == "" {
		pc.BaseURL = preset.BaseURL
	}
	if pc.Protocols == nil && len(preset.Protocols) > 0 {
		pc.Protocols = append([]string(nil), preset.Protocols...)
	}
	// 协议地址只对已声明的协议生效：protocolUrls 里出现未声明的协议会让整份配置校验失败，
	// 表现为应用无法启动，绝不能把预设的协议入口硬塞给用户自定义的渠道。
	if pc.ProtocolURLs == nil && len(preset.ProtocolURLs) > 0 && !userOwnEndpoint {
		merged := make(map[string]string, len(preset.ProtocolURLs))
		for k, v := range preset.ProtocolURLs {
			for _, proto := range pc.Protocols {
				if proto == k {
					merged[k] = v
					break
				}
			}
		}
		if len(merged) > 0 {
			pc.ProtocolURLs = merged
		}
	}
	if pc.ModelsURL == "" && !userOwnEndpoint {
		pc.ModelsURL = preset.ModelsURL
	}
	if pc.QuotaURL == "" && !userOwnEndpoint {
		pc.QuotaURL = preset.QuotaURL
	}
	if pc.QuotaAuth == "" && !userOwnEndpoint {
		pc.QuotaAuth = preset.QuotaAuth
	}
	if !userOwnEndpoint && preset.QuotaFormat != nil && (pc.QuotaURL != "" || preset.QuotaURL != "") {
		if pc.QuotaFormat == nil {
			pc.QuotaFormat = cloneQuotaFormat(preset.QuotaFormat)
		} else if isLegacyOpenCodeGoQuotaFormat(pc.QuotaFormat) {
			pc.QuotaFormat = cloneQuotaFormat(preset.QuotaFormat)
		}
	}
	return pc
}

// PresetQuotaAuth 返回内置预设给该渠道的额度鉴权写法。
// 桌面端保存端点时用它补齐「默认（跟随预设）」：ApplyPreset 只在加载配置时跑，
// 不补的话运行期会按 bearer 发请求，和磁盘上的预设值不一致（智谱需要裸 key）。
// 用户自建地址（baseUrl 与预设不同）时返回空串，保持默认 bearer。
func PresetQuotaAuth(name string, pc ProviderConfig) string {
	preset, ok := BuiltinPresets[name]
	if !ok {
		return ""
	}
	if pc.BaseURL != "" && pc.BaseURL != preset.BaseURL {
		return ""
	}
	return preset.QuotaAuth
}

// PresetProviderConfig builds a ProviderConfig for a built-in preset.
// Retired presets cannot be materialized into a new channel.
func PresetProviderConfig(name string) (ProviderConfig, error) {
	preset, ok := BuiltinPresets[name]
	if !ok {
		return ProviderConfig{}, fmt.Errorf("unknown built-in preset %q", name)
	}
	if preset.Retired {
		return ProviderConfig{}, fmt.Errorf("built-in preset %q is retired", name)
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
		QuotaAuth:    preset.QuotaAuth,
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
