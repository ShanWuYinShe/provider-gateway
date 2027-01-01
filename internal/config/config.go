package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"providergateway/internal/jsonpath"
)

// ProviderConfig 是一个上游渠道的配置。
// APIKeyEnv 指向环境变量名（优先）；APIKey 支持 ${ENV} 形式展开，留空则从环境变量取。
type ProviderConfig struct {
	Type         string              `json:"type,omitempty"`
	APIKeyEnv    string              `json:"apiKeyEnv,omitempty"`
	APIKey       string              `json:"apiKey,omitempty"`
	BaseURL      string              `json:"baseUrl,omitempty"`
	Enabled      *bool               `json:"enabled,omitempty"`
	AuthFile     string              `json:"authFile,omitempty"`     // workbuddy: 显式指定桌面凭据文件
	ElectronBin  string              `json:"electronBin,omitempty"`  // workbuddy: Electron 解密助手路径
	DailyCheckin *DailyCheckinConfig `json:"dailyCheckin,omitempty"` // 仅 workbuddy：每日自动签到
	Models       []string            `json:"models"`                 // 激活模型 id 列表；nil=目录尚未确定（完成后展开并保存），[]=全部停用
	Catalog      []ModelCatalogEntry `json:"catalog,omitempty"`      // 用户显式指定的静态模型目录（条目元数据优先于自动发现结果）

	// 以下为 type=custom 的自定义 API 端点参数（openai-compatible 不支持）：
	Protocols    []string          `json:"protocols,omitempty"`    // 支持的协议：openai / anthropic / responses
	ProtocolURLs map[string]string `json:"protocolUrls,omitempty"` // 各协议 base URL 覆盖（会拼 /chat/completions、/v1/messages、/responses）；缺省用 baseUrl
	ModelsURL    string            `json:"modelsUrl,omitempty"`    // 模型列表 GET URL；缺省 {baseUrl}/models
	QuotaURL     string            `json:"quotaUrl,omitempty"`     // 额度查询 GET URL；空=不支持
	QuotaFormat  *QuotaFormat      `json:"quotaFormat,omitempty"`  // 额度响应字段映射（不配则 details 只带原始 body）
	// QuotaAuth 控制额度查询的鉴权头写法：bearer（默认，Authorization: Bearer <key>）、
	// raw（Authorization: <key>，智谱开放平台监控接口这种写法）、auto（先 bearer，鉴权失败再试裸 key）。
	QuotaAuth string `json:"quotaAuth,omitempty"`
}

// DefaultDailyCheckinAt 是 WorkBuddy 每日自动签到的默认时间（北京时间 UTC+8）。
const DefaultDailyCheckinAt = "09:00"

// DailyCheckinConfig 控制 WorkBuddy 渠道的每日自动签到。
// Enabled 省略时默认开启；At 为北京时间 HH:MM，省略时默认 09:00。
type DailyCheckinConfig struct {
	Enabled *bool  `json:"enabled,omitempty"`
	At      string `json:"at,omitempty"`
}

// IsEnabled 返回每日自动签到是否开启；未配置时默认开启。
func (c *DailyCheckinConfig) IsEnabled() bool {
	return c == nil || c.Enabled == nil || *c.Enabled
}

// DailyCheckinEnabled 返回该渠道是否在配置中开启每日自动签到。
func (p ProviderConfig) DailyCheckinEnabled() bool {
	return p.DailyCheckin.IsEnabled()
}

// DailyCheckinRunnable 返回该渠道当前是否应执行每日自动签到。
func (p ProviderConfig) DailyCheckinRunnable() bool {
	return p.IsEnabled() && p.DailyCheckinEnabled()
}

// DailyCheckinAt 返回每日自动签到时间（北京时间 HH:MM）。
func (p ProviderConfig) DailyCheckinAt() string {
	if p.DailyCheckin != nil {
		if at := strings.TrimSpace(p.DailyCheckin.At); at != "" {
			return at
		}
	}
	return DefaultDailyCheckinAt
}

// ValidDailyCheckinAt 判断 raw 是否为规范化的 HH:MM（00:00–23:59）。
func ValidDailyCheckinAt(raw string) bool {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return false
	}
	t, err := time.Parse("15:04", raw)
	return err == nil && t.Format("15:04") == raw
}

// ModelCatalogEntry 是通用 OpenAI 兼容渠道的静态目录条目，空字段取默认值：
// Format 缺省 openai，BaseURL 缺省渠道基址，Input 缺省 ["text"]。
// ReasoningLevels 非空时自动视为支持推理；合法值见 knownReasoningLevels。
type ModelCatalogEntry struct {
	ID            string `json:"id"`
	Format        string `json:"format,omitempty"` // openai / anthropic / responses
	BaseURL       string `json:"baseUrl,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	// ContextWindows 声明该模型支持的上下文大小列表（升序）；缺省时只有 ContextWindow 一档。
	ContextWindows  []int    `json:"contextWindows,omitempty"`
	MaxTokens       int      `json:"maxTokens,omitempty"`
	Input           []string `json:"input,omitempty"`
	Reasoning       bool     `json:"reasoning,omitempty"`
	ReasoningLevels []string `json:"reasoningLevels,omitempty"`
	// NonReasoning 显式声明该模型不做推理。
	// 不写就是「没说」：导出时要省略声明，而不是替渠道下结论。
	NonReasoning bool `json:"nonReasoning,omitempty"`
}

var knownReasoningLevels = map[string]bool{
	// "off" 表示该模型可以关闭思考：DSH 的等级表里有这一档，
	// 与「上游没报任何档位」是不同的状态，必须区分开。
	"off":     true,
	"minimal": true, "low": true, "medium": true, "high": true,
	"xhigh": true, "max": true, "ultra": true, "persistent": true,
}

// NormalizeReasoningLevels 去空白、转小写、去重，并丢弃未知或空等级。
// 输出保留调用方给出的顺序。
func NormalizeReasoningLevels(levels []string) []string {
	out := make([]string, 0, len(levels))
	seen := make(map[string]bool, len(levels))
	for _, raw := range levels {
		level := strings.ToLower(strings.TrimSpace(raw))
		if !knownReasoningLevels[level] || seen[level] {
			continue
		}
		seen[level] = true
		out = append(out, level)
	}
	return out
}

// QuotaFormat 描述如何从 custom 额度响应 JSON 里取值。每个字段值是一个
// 简化 JSON path（`data.balance.remaining`、`data.items[0].total`、
// `data["a.b"]`，可带 `$` 前缀）。label/unit 是字面展示文本；其他都是 path。
// remaining 缺失时可由 total-used 推导（反之亦然）。
type QuotaFormat struct {
	Label     string              `json:"label,omitempty"`
	Unit      string              `json:"unit,omitempty"`
	Total     string              `json:"total,omitempty"`
	Used      string              `json:"used,omitempty"`
	Remaining string              `json:"remaining,omitempty"`
	Unlimited string              `json:"unlimited,omitempty"`
	ResetsAt  string              `json:"resetsAt,omitempty"`
	Values    map[string]string   `json:"values,omitempty"`  // 额外原样提取：输出名 -> path
	Windows   []QuotaWindowFormat `json:"windows,omitempty"` // 多个限额窗口（如 5 小时 / 周 / 月），每个窗口画一条进度条
	Compact   bool                `json:"compact,omitempty"` // 只展示剩余额度（或限额窗口），不堆叠明细行
	// Optional：响应里缺少某个字段时按「未提供」跳过，而不是判定整条额度解析失败。
	// 套餐型厂商（智谱 Coding Plan、阶跃 Step Plan 等）按账号类型返回不同字段，
	// 内置预设用它在「没有套餐」时优雅降级；用户自定义的额度规则默认仍是严格模式。
	Optional bool `json:"optional,omitempty"`
}

// QuotaWindowFormat 描述一个限额窗口的取数路径；percent 为已用百分比（0–100）。
type QuotaWindowFormat struct {
	Label    string `json:"label"`
	Percent  string `json:"percent"`
	Status   string `json:"status,omitempty"`
	ResetsAt string `json:"resetsAt,omitempty"`
}

func (p ProviderConfig) IsEnabled() bool { return p.Enabled == nil || *p.Enabled }

type Config struct {
	Listen string `json:"listen"`
	APIKey string `json:"apiKey,omitempty"`
	// Proxy 是全局上游代理（http/https/socks5，支持 http://user:pass@host:port），
	// 空值表示使用系统环境变量代理；同时作用于 CLI 与桌面 App。
	Proxy     string                    `json:"proxy,omitempty"`
	Providers map[string]ProviderConfig `json:"providers"`
	Aliases   map[string]string         `json:"aliases,omitempty"`
	// ModelDisplayNames 仅覆盖模型的展示名称（按 provider/model 索引），
	// 不影响模型 id、路由、激活列表或费率后缀。
	ModelDisplayNames map[string]string `json:"modelDisplayNames,omitempty"`
	// Desktop 是桌面 App 的本地设置（与 provider 配置共用同一份文件）。
	Desktop DesktopConfig `json:"desktop,omitempty"`
}

// DesktopConfig 保存桌面端 UI 偏好；HarnessAutoSync 按 harness id 控制
// 模型目录/启用状态变化时是否自动重写对应导出文件。
type DesktopConfig struct {
	HarnessAutoSync map[string]bool               `json:"harnessAutoSync,omitempty"`
	HarnessApplied  map[string]HarnessApplyConfig `json:"harnessApplied,omitempty"`
	// HarnessTargets 记录每个 harness 勾选了哪些导出目标文件。
	// DSH 的一个 profile 对应一份 cordis.patch.yml：用户可以只导给其中几个 profile。
	// 键不存在表示「还没勾过」，与「显式一个都不选」是两回事。
	HarnessTargets map[string][]string `json:"harnessTargets,omitempty"`
	// ModelContextWindows 保存每个模型导出时使用的上下文大小默认值，
	// 按 provider/model 索引（与 ModelDisplayNames 同一套键）。值为 0 表示用模型自身上限。
	ModelContextWindows map[string]int `json:"modelContextWindows,omitempty"`
	// StartGatewayOnLaunch 表示打开 App 时自动启动网关。
	// 用指针：没设置（nil）= 默认开启。普通 bool 分不出「没设置」和「显式关」，
	// 而 saveLocked 每次改设置都会把整份配置写回去，普通 bool 的 false 会把默认值覆盖掉。
	StartGatewayOnLaunch *bool `json:"startGatewayOnLaunch,omitempty"`
}

// HarnessApplyConfig 记录用户最近一次应用某个 harness 时写入的实际路径，
// 用于自动同步时继续维护同一批文件。
type HarnessApplyConfig struct {
	ExportPath string `json:"exportPath,omitempty"`
	ConfigPath string `json:"configPath,omitempty"`
	// ConfigPaths 是这次实际写入过的全部配置文件。
	// DSH 可以一次写多个 profile 的 cordis.patch.yml，这时 ConfigPaths 有多项，
	// ConfigPath 保留第一项给老代码读。
	ConfigPaths []string `json:"configPaths,omitempty"`
	// Sig 是写入当时导出内容的指纹：模型、上下文档位、网关地址或密钥一变它就变。
	// 界面拿它和当前指纹比对，判断已应用的配置是不是已经过期。
	// 老版本写下的记录没有这一项：此时无法判断，界面不做提示。
	Sig string `json:"sig,omitempty"`
}

func boolp(b bool) *bool { return &b }

// KnownProviderTypes 是受支持的渠道类型（type 字段值）。
// 除 WorkBuddy（需要代码解析桌面登录态与积分包）外，所有有公开 API 的 provider
// 都统一归为 custom，由 URL + quotaFormat JSON 规则驱动；openai-compatible 仅兼容旧配置。
var KnownProviderTypes = map[string]bool{
	"workbuddy":         true,
	"custom":            true,
	"openai-compatible": true,
}

// IsLegacyProviderType 判断是否为旧版公开 API 渠道类型，加载时归一化为 custom。
func IsLegacyProviderType(t string) bool {
	return t == "deepseek" || t == "opencode-go"
}

// KnownProtocols 是自定义 API 端点可声明的上游协议（与网关三种入站格式一致）。
var KnownProtocols = map[string]bool{
	"openai":    true,
	"anthropic": true,
	"responses": true,
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ValidateProxyURL 校验全局上游代理地址并返回规范化（去空白）后的结果。
func ValidateProxyURL(raw string) (string, *url.URL, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", nil, nil
	}
	u, err := url.Parse(clean)
	if err != nil {
		return "", nil, fmt.Errorf("invalid proxy %q: %w", clean, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" {
		return "", nil, fmt.Errorf("invalid proxy %q: scheme must be http, https or socks5", clean)
	}
	if u.Host == "" {
		return "", nil, fmt.Errorf("invalid proxy %q: missing host", clean)
	}
	if u.User != nil {
		if _, ok := u.User.Password(); !ok {
			return "", nil, fmt.Errorf("invalid proxy %q: username requires password", clean)
		}
	}
	return clean, u, nil
}

func validateQuotaFormat(q *QuotaFormat) error {
	if q.Total == "" && q.Used == "" && q.Remaining == "" && q.Unlimited == "" && len(q.Values) == 0 && len(q.Windows) == 0 {
		return fmt.Errorf("at least one of total, used, remaining, unlimited is required")
	}
	for _, field := range []struct {
		name string
		path string
	}{{"total", q.Total}, {"used", q.Used}, {"remaining", q.Remaining}, {"unlimited", q.Unlimited}, {"resetsAt", q.ResetsAt}} {
		if field.path == "" {
			continue
		}
		if err := jsonpath.Validate(field.path); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
	}
	if len(q.Values) > 32 {
		return fmt.Errorf("values has %d entries (max 32)", len(q.Values))
	}
	for key, path := range q.Values {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("values key is empty")
		}
		if err := jsonpath.Validate(path); err != nil {
			return fmt.Errorf("values.%s: %w", key, err)
		}
	}
	if len(q.Windows) > 32 {
		return fmt.Errorf("windows has %d entries (max 32)", len(q.Windows))
	}
	seenLabels := map[string]bool{}
	for i, w := range q.Windows {
		label := strings.TrimSpace(w.Label)
		if label == "" {
			return fmt.Errorf("windows[%d].label is empty", i)
		}
		if seenLabels[label] {
			return fmt.Errorf("windows label %q is duplicated", label)
		}
		seenLabels[label] = true
		if w.Percent == "" {
			return fmt.Errorf("windows[%s].percent is required", label)
		}
		for _, field := range []struct{ name, path string }{{"percent", w.Percent}, {"status", w.Status}, {"resetsAt", w.ResetsAt}} {
			if field.path == "" {
				continue
			}
			if err := jsonpath.Validate(field.path); err != nil {
				return fmt.Errorf("windows.%s.%s: %w", label, field.name, err)
			}
		}
	}
	return nil
}

// Validate 校验合并后的完整配置：监听地址、渠道类型、上游基址与别名。
// 未知渠道类型在此拦截，避免 Build 时静默得到零模型。
func (c *Config) Validate() error {
	if c.Listen == "" {
		return fmt.Errorf("listen address is empty")
	}
	if _, port, err := net.SplitHostPort(c.Listen); err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	} else if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("listen %q: invalid port %q", c.Listen, port)
	}
	if _, _, err := ValidateProxyURL(c.Proxy); err != nil {
		return err
	}
	names := make([]string, 0, len(c.Providers))
	for name := range c.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		pc := c.Providers[name]
		effectiveType := pc.Type
		if effectiveType == "" {
			if _, ok := BuiltinPresets[name]; ok {
				effectiveType = "custom"
			} else {
				effectiveType = name
			}
		}
		if IsLegacyProviderType(effectiveType) {
			effectiveType = "custom"
		}
		if !KnownProviderTypes[effectiveType] {
			return fmt.Errorf("provider %q: unknown type %q (known types: workbuddy, custom)", name, effectiveType)
		}
		if pc.BaseURL != "" && !validHTTPURL(pc.BaseURL) {
			return fmt.Errorf("provider %q: invalid baseUrl %q", name, pc.BaseURL)
		}
		if pc.DailyCheckin != nil {
			if effectiveType != "workbuddy" {
				return fmt.Errorf("provider %q: dailyCheckin is only supported for workbuddy providers", name)
			}
			if at := strings.TrimSpace(pc.DailyCheckin.At); at != "" && !ValidDailyCheckinAt(at) {
				return fmt.Errorf("provider %q: invalid dailyCheckin.at %q (want HH:MM)", name, pc.DailyCheckin.At)
			}
		}
		switch strings.ToLower(strings.TrimSpace(pc.QuotaAuth)) {
		case "", "bearer", "raw", "auto":
		default:
			return fmt.Errorf("provider %q: invalid quotaAuth %q (want bearer, raw or auto)", name, pc.QuotaAuth)
		}
		seenCatalog := map[string]bool{}
		for _, e := range pc.Catalog {
			if e.ID == "" {
				return fmt.Errorf("provider %q: catalog entry id is empty", name)
			}
			if seenCatalog[e.ID] {
				return fmt.Errorf("provider %q: duplicate catalog id %q", name, e.ID)
			}
			seenCatalog[e.ID] = true
			switch e.Format {
			case "", "openai", "anthropic", "responses":
			default:
				return fmt.Errorf("provider %q: catalog %q unknown format %q", name, e.ID, e.Format)
			}
			for _, rawLevel := range e.ReasoningLevels {
				level := strings.ToLower(strings.TrimSpace(rawLevel))
				if !knownReasoningLevels[level] {
					return fmt.Errorf("provider %q: catalog %q unknown reasoning level %q", name, e.ID, rawLevel)
				}
			}
			if e.BaseURL != "" {
				u, err := url.Parse(e.BaseURL)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return fmt.Errorf("provider %q: catalog %q invalid baseUrl %q", name, e.ID, e.BaseURL)
				}
			}
		}
		if effectiveType == "openai-compatible" && pc.BaseURL == "" {
			// 无渠道基址时，每条目录条目必须自带 BaseURL（且自动发现不可用）。
			if len(pc.Catalog) == 0 {
				return fmt.Errorf("provider %q: baseUrl is required for openai-compatible provider", name)
			}
			for _, e := range pc.Catalog {
				if e.BaseURL == "" {
					return fmt.Errorf("provider %q: catalog %q baseUrl is empty and provider baseUrl is not set", name, e.ID)
				}
			}
		}
		// 内置预设由预设自身保证配置完整，跳过用户自定义端点约束。
		if _, ok := BuiltinPresets[name]; ok && effectiveType == "custom" &&
			pc.Protocols == nil && pc.ProtocolURLs == nil && pc.QuotaURL == "" && pc.QuotaFormat == nil && pc.ModelsURL == "" {
			continue
		}
		if effectiveType == "custom" || IsLegacyProviderType(effectiveType) {
			if pc.BaseURL == "" {
				return fmt.Errorf("provider %q: baseUrl is required for custom provider", name)
			}
			if len(pc.Protocols) == 0 {
				return fmt.Errorf("provider %q: protocols is required for custom provider", name)
			}
			seenProtocols := map[string]bool{}
			for _, proto := range pc.Protocols {
				if !KnownProtocols[proto] {
					return fmt.Errorf("provider %q: unknown protocol %q (known protocols: openai, anthropic, responses)", name, proto)
				}
				if seenProtocols[proto] {
					return fmt.Errorf("provider %q: duplicate protocol %q", name, proto)
				}
				seenProtocols[proto] = true
			}
			for proto, raw := range pc.ProtocolURLs {
				if !seenProtocols[proto] {
					return fmt.Errorf("provider %q: protocolUrls has %q which is not in protocols", name, proto)
				}
				if !validHTTPURL(raw) {
					return fmt.Errorf("provider %q: invalid protocolUrls.%s %q", name, proto, raw)
				}
			}
			if pc.ModelsURL != "" && !validHTTPURL(pc.ModelsURL) {
				return fmt.Errorf("provider %q: invalid modelsUrl %q", name, pc.ModelsURL)
			}
			if pc.QuotaURL != "" && !validHTTPURL(pc.QuotaURL) {
				return fmt.Errorf("provider %q: invalid quotaUrl %q", name, pc.QuotaURL)
			}
			if pc.QuotaFormat != nil {
				if pc.QuotaURL == "" {
					return fmt.Errorf("provider %q: quotaFormat requires quotaUrl", name)
				}
				if err := validateQuotaFormat(pc.QuotaFormat); err != nil {
					return fmt.Errorf("provider %q: quotaFormat: %w", name, err)
				}
			}
		} else if effectiveType == "openai-compatible" {
			if _, ok := BuiltinPresets[name]; !ok && (len(pc.Protocols) > 0 || len(pc.ProtocolURLs) > 0 || pc.QuotaURL != "" || pc.QuotaFormat != nil) {
				return fmt.Errorf("provider %q: protocols, protocolUrls, quotaUrl and quotaFormat are only supported for custom providers", name)
			}
		} else if _, ok := BuiltinPresets[name]; !ok {
			if len(pc.Protocols) > 0 || len(pc.ProtocolURLs) > 0 || pc.ModelsURL != "" || pc.QuotaURL != "" || pc.QuotaFormat != nil {
				return fmt.Errorf("provider %q: protocols, protocolUrls, modelsUrl, quotaUrl and quotaFormat are only supported for custom providers", name)
			}
		}
	}
	for alias, target := range c.Aliases {
		if target == "" {
			return fmt.Errorf("alias %q: target is empty", alias)
		}
	}
	return nil
}

// Default 是未指定配置文件时的出厂自带渠道；已有配置中渠道是否存在只看配置文件是否声明。
func Default() *Config {
	cfg := &Config{
		Listen: "127.0.0.1:11435",
		Providers: map[string]ProviderConfig{
			"deepseek":     {Type: "custom", Enabled: boolp(true)},
			"opencode-go":  {Type: "custom", Enabled: boolp(true)},
			"workbuddy":    {Type: "workbuddy", Enabled: boolp(true)},
			"workbuddy-ai": {Type: "workbuddy", Enabled: boolp(true)},
		},
		Aliases: map[string]string{},
	}
	for name, pc := range cfg.Providers {
		cfg.Providers[name] = ApplyPreset(name, pc)
	}
	return cfg
}

// Load 读取 JSON 配置，并为配置中已有的预设渠道补齐缺失字段，最后应用环境变量覆盖。
// 配置文件存在时，渠道是否存在完全由配置文件中的 providers 决定；不存在时不注入预设。
func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				// 无配置文件时仅含出厂自带渠道，靠环境变量给 key
			} else {
				return nil, fmt.Errorf("read config: %w", err)
			}
		} else {
			var overlay Config
			if err := json.Unmarshal(data, &overlay); err != nil {
				return nil, fmt.Errorf("parse config %s: %w", path, err)
			}
			// 配置文件存在时，provider 集合只来自配置文件；Default() 仅用于无配置文件的首启。
			cfg.Providers = make(map[string]ProviderConfig, len(overlay.Providers))
			for name, pc := range overlay.Providers {
				cfg.Providers[name] = pc
			}
			if overlay.Listen != "" {
				cfg.Listen = overlay.Listen
			}
			if overlay.APIKey != "" {
				cfg.APIKey = overlay.APIKey
			}
			if overlay.Proxy != "" {
				cfg.Proxy = overlay.Proxy
			}
			for k, v := range overlay.Aliases {
				cfg.Aliases[k] = v
			}
			if len(overlay.ModelDisplayNames) > 0 {
				cfg.ModelDisplayNames = map[string]string{}
				for k, v := range overlay.ModelDisplayNames {
					cfg.ModelDisplayNames[k] = v
				}
			}
			if len(overlay.Desktop.HarnessAutoSync) > 0 {
				cfg.Desktop.HarnessAutoSync = map[string]bool{}
				for k, v := range overlay.Desktop.HarnessAutoSync {
					cfg.Desktop.HarnessAutoSync[k] = v
				}
			}
			if len(overlay.Desktop.HarnessApplied) > 0 {
				cfg.Desktop.HarnessApplied = map[string]HarnessApplyConfig{}
				for k, v := range overlay.Desktop.HarnessApplied {
					cfg.Desktop.HarnessApplied[k] = v
				}
			}
			// 勾选了哪些导出目标：空列表也是「显式一个都不选」，要原样带过来。
			if len(overlay.Desktop.HarnessTargets) > 0 {
				cfg.Desktop.HarnessTargets = map[string][]string{}
				for k, v := range overlay.Desktop.HarnessTargets {
					cfg.Desktop.HarnessTargets[k] = v
				}
			}
			// 每个模型选定的上下文大小也要带出来：漏了这一句，用户选的值每次启动都会退回默认。
			if len(overlay.Desktop.ModelContextWindows) > 0 {
				cfg.Desktop.ModelContextWindows = map[string]int{}
				for k, v := range overlay.Desktop.ModelContextWindows {
					cfg.Desktop.ModelContextWindows[k] = v
				}
			}
			// 指针字段单独覆盖：只有显式写了才生效，nil 表示「用默认值」。
			if overlay.Desktop.StartGatewayOnLaunch != nil {
				v := *overlay.Desktop.StartGatewayOnLaunch
				cfg.Desktop.StartGatewayOnLaunch = &v
			}
		}
	}
	// 旧版配置文件中的 deepseek / opencode-go 类型归一化为 custom。
	for name, pc := range cfg.Providers {
		if IsLegacyProviderType(pc.Type) {
			pc.Type = ""
			cfg.Providers[name] = pc
		}
	}
	if v := os.Getenv("GATEWAY_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("GATEWAY_API_KEY"); v != "" {
		cfg.APIKey = v
	}
	if v := os.Getenv("GATEWAY_PROXY"); v != "" {
		cfg.Proxy = v
	}
	cfg.APIKey = ExpandEnv(cfg.APIKey)
	cfg.Proxy = ExpandEnv(cfg.Proxy)
	for name, pc := range cfg.Providers {
		if _, ok := BuiltinPresets[name]; ok {
			cfg.Providers[name] = ApplyPreset(name, pc)
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ExpandEnv 展开 ${VAR} 形式的环境变量引用。
func ExpandEnv(s string) string {
	return os.Expand(s, func(k string) string { return os.Getenv(k) })
}

// KeyEnvs 返回按优先级排列的环境变量名列表（主名 + 回退名）。
func (p ProviderConfig) KeyEnvs(providerName string) []string {
	var envs []string
	if p.APIKeyEnv != "" {
		envs = append(envs, p.APIKeyEnv)
	}
	if providerName == "opencode-go" {
		envs = append(envs, "OPENCODE_API_KEY")
	}
	return envs
}
