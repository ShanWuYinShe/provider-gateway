package providers

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// Runtime 是一个渠道的运行时：鉴权、URL 拼装、模型清单来源。
type Runtime struct {
	Name    string
	Type    string
	BaseURL string
	Cfg     config.ProviderConfig
	KeyEnvs []string
	wb      *workBuddyProvider // type=workbuddy 时非空
	gen     *genericProvider   // type=openai-compatible 时非空
	// enabledFn/enabledModelsFn 读取实时配置（GUI 运行时改开关时与注册表同步）。
	enabledFn       func() bool
	enabledModelsFn func() []string
}

// FilterModels 按激活列表过滤模型：nil 表示全部激活；非空（含空切片）表示仅列表内激活。
func FilterModels(models []registry.Model, enabled []string) []registry.Model {
	if enabled == nil {
		return models
	}
	set := map[string]bool{}
	for _, id := range enabled {
		set[id] = true
	}
	var out []registry.Model
	for _, m := range models {
		if set[m.ID] {
			out = append(out, m)
		}
	}
	return out
}

// AllModels 返回该渠道的完整模型目录（不受激活列表过滤，GUI 勾选用）。
func (rt *Runtime) AllModels() []registry.Model {
	if rt.wb != nil {
		return rt.wb.models()
	}
	if rt.gen != nil {
		return rt.gen.models()
	}
	switch rt.Type {
	case "deepseek":
		return deepseekModels(rt)
	case "opencode-go":
		return withGatewayFormats(opencodeGoModels(rt.Name, rt))
	case "openai-compatible":
		return nil // 实际目录由 gen 持有，这里仅作兜底
	default:
		return extraModels(rt.Name, rt, rt.Cfg)
	}
}

// LiveModels 返回该渠道当前应注册到网关的模型（渠道启用 + 激活列表过滤）。
func (rt *Runtime) LiveModels() []registry.Model {
	if rt.enabledFn != nil && !rt.enabledFn() {
		return nil
	}
	enabled := rt.Cfg.Models
	if rt.enabledModelsFn != nil {
		enabled = rt.enabledModelsFn()
	}
	return FilterModels(rt.AllModels(), enabled)
}

// CheckCredential 返回 workbuddy 桌面登录态摘要（只读本地凭据，不打印 token）。
func (rt *Runtime) CheckCredential() (string, error) {
	if rt.wb == nil {
		if rt.gen != nil {
			if rt.APIKeyValue() == "" {
				return "", fmt.Errorf("provider %s: api key not configured (env %v)", rt.Name, rt.KeyEnvs)
			}
			return "api key configured", nil
		}
		return "", nil
	}
	cred, err := rt.wb.credential()
	if err != nil {
		return "", err
	}
	expires := "unknown"
	if cred.ExpiresAtMs > 0 {
		expires = time.UnixMilli(cred.ExpiresAtMs).Format("2006-01-02 15:04:05")
	}
	return fmt.Sprintf("domain=%s uid=%s accessToken expires %s", cred.Domain, cred.UID, expires), nil
}

// RefreshCatalog 同步刷新 workbuddy 目录并更新注册表，返回模型总数。非 workbuddy 渠道直接返回当前数。
func (rt *Runtime) RefreshCatalog() (int, error) {
	if rt.wb == nil {
		if rt.gen != nil {
			return rt.gen.refreshOnce()
		}
		return len(rt.AllModels()), nil
	}
	return rt.wb.refreshCatalogOnce()
}

// APIKeyValue 返回渠道密钥：先取显式配置（支持 ${ENV}），再按 KeyEnvs 逐个查环境变量。
func (rt *Runtime) APIKeyValue() string {
	if rt.Cfg.APIKey != "" {
		if v := config.ExpandEnv(rt.Cfg.APIKey); v != "" {
			return v
		}
	}
	for _, env := range rt.KeyEnvs {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return ""
}

// APIKeyStatus 返回有效密钥是否已配置；当密钥来自环境变量回退时同时返回变量名。
func (rt *Runtime) APIKeyStatus() (bool, string) {
	if rt.Cfg.APIKey != "" {
		if v := config.ExpandEnv(rt.Cfg.APIKey); v != "" {
			return true, ""
		}
	}
	for _, env := range rt.KeyEnvs {
		if os.Getenv(env) != "" {
			return true, env
		}
	}
	return false, ""
}

// URLFor 按模型的原生 wire 格式拼上游请求 URL。
func (rt *Runtime) URLFor(m *registry.Model) string {
	return rt.URLForFormat(m, m.Format)
}

// URLForFormat 按指定格式拼上游请求 URL（该格式须为模型支持集内）。
func (rt *Runtime) URLForFormat(m *registry.Model, format registry.Format) string {
	base, _ := m.BaseFor(format)
	base = strings.TrimRight(base, "/")
	switch format {
	case registry.FormatAnthropic:
		return base + "/v1/messages"
	case registry.FormatResponses:
		return base + "/responses"
	default: // openai
		return base + "/chat/completions"
	}
}

// ForceStream 表示该渠道上游强制流式（客户端要非流式时由网关聚合）。
func (rt *Runtime) ForceStream() bool { return rt.wb != nil }

// RefreshCredentialAfterUnauthorized 在 WorkBuddy 上游明确拒绝 accessToken（401）后
// 强制单飞刷新一次；返回 false 表示该渠道不参与 401 刷新（非 WorkBuddy）。
func (rt *Runtime) RefreshCredentialAfterUnauthorized(_ string) bool {
	return rt.wb != nil
}

// PrepareUpstreamAfterUnauthorized 在 WorkBuddy 401 后强制刷新凭据并重建上游请求头，
// 失败时返回明确需要重新登录的错误；非 WorkBuddy 渠道不应调用。
func (rt *Runtime) PrepareUpstreamAfterUnauthorized(req *http.Request, m *registry.Model, format registry.Format, inbound http.Header, sessionID string, body map[string]any, staleAuthorization string) error {
	if rt.wb == nil {
		return fmt.Errorf("upstream 401 unauthorized")
	}
	stale := strings.TrimPrefix(staleAuthorization, "Bearer ")
	if _, err := rt.wb.refreshAfterUnauthorized(stale); err != nil {
		return err
	}
	return rt.ApplyAuth(req, m, format, inbound, sessionID, body)
}

// PrepareBody 对即将发往上游的请求体做渠道整形（workbuddy 专用，其余渠道原样）。
func (rt *Runtime) PrepareBody(body map[string]any) error {
	if rt.wb != nil {
		return rt.wb.prepareBody(body)
	}
	return nil
}

// ApplyAuth 给上游请求加鉴权头；format 为本次实际发送的上游格式。inbound 为客户端原始请求头（取 anthropic-version 等）。
func (rt *Runtime) ApplyAuth(req *http.Request, m *registry.Model, format registry.Format, inbound http.Header, sessionID string, body map[string]any) error {
	key := rt.APIKeyValue()
	if rt.wb != nil {
		tok, err := rt.wb.accessToken()
		if err != nil {
			return err
		}
		key = tok
	}
	if key == "" && rt.wb == nil && rt.Type != "custom" {
		return fmt.Errorf("provider %s: api key not configured (env %v)", rt.Name, rt.KeyEnvs)
	}
	switch format {
	case registry.FormatAnthropic:
		if key != "" {
			req.Header.Set("x-api-key", key)
			req.Header.Set("authorization", "Bearer "+key)
		}
		v := "2023-06-01"
		if inbound != nil && inbound.Get("anthropic-version") != "" {
			v = inbound.Get("anthropic-version")
		}
		req.Header.Set("anthropic-version", v)
		if beta := inboundBeta(inbound); beta != "" {
			req.Header.Set("anthropic-beta", beta)
		}
	default:
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	if rt.Type == "opencode-go" {
		if inbound != nil && inbound.Get("x-opencode-session") != "" {
			req.Header.Set("x-opencode-session", inbound.Get("x-opencode-session"))
		} else if sessionID != "" {
			req.Header.Set("x-opencode-session", sessionID)
		}
	}
	if rt.wb != nil {
		// workbuddy 渠道头集合（含 CLI UA）整套覆盖，UA 不透传客户端原值
		rt.wb.applyHeaders(req, sessionID, body)
		return nil
	}
	// 透传客户端标识类头（便于上游按客户端路由/统计）
	if inbound != nil {
		for _, h := range []string{"user-agent", "x-session-id", "session-id"} {
			if v := inbound.Get(h); v != "" && req.Header.Get(h) == "" {
				req.Header.Set(h, v)
			}
		}
	}
	return nil
}

func inboundBeta(h http.Header) string {
	if h == nil {
		return ""
	}
	return h.Get("anthropic-beta")
}

// NewRuntime constructs one provider runtime and registers its initially enabled
// models into reg. Caller must validate cfg (Build does this up front); desktop
// custom-endpoint CRUD uses this after validating its updated config.
func NewRuntime(cfg *config.Config, name string, pc config.ProviderConfig, reg *registry.Registry) (*Runtime, error) {
	rt := &Runtime{Name: name, Type: pc.Type, BaseURL: pc.BaseURL, Cfg: pc, KeyEnvs: pc.KeyEnvs(name)}
	if rt.Type == "" {
		rt.Type = name
	}
	if !config.KnownProviderTypes[rt.Type] {
		return nil, fmt.Errorf("provider %q: unknown type %q (known types: %s)", name, rt.Type, strings.Join(configPresetTypes(), ", "))
	}
	providerName := name
	rt.enabledFn = func() bool { return cfg.Providers[providerName].IsEnabled() }
	rt.enabledModelsFn = func() []string { return cfg.Providers[providerName].Models }
	if rt.Type == "workbuddy" {
		wb, err := newWorkBuddyProvider(name, pc)
		if err != nil {
			return nil, fmt.Errorf("provider %s: %w", name, err)
		}
		wb.enabledFn = rt.enabledFn
		wb.modelsFn = rt.enabledModelsFn
		rt.wb = wb
		wb.startCatalogRefresh(reg)
	}
	if rt.Type == "openai-compatible" || rt.Type == "custom" {
		gen := newGenericProvider(name, pc, rt.Type)
		gen.enabledFn = rt.enabledFn
		gen.modelsFn = rt.enabledModelsFn
		gen.keyFn = rt.APIKeyValue
		rt.gen = gen
		gen.startRefresh(reg)
	}
	if pc.IsEnabled() {
		for _, m := range rt.LiveModels() {
			reg.Add(m)
		}
	}
	return rt, nil
}

// Stop terminates background work owned by this runtime (generic discovery refresh).
func (rt *Runtime) Stop() {
	if rt.gen != nil {
		rt.gen.stopRefresh()
	}
}

// Build 按配置组装全部渠道与模型注册表。
func Build(cfg *config.Config) (*registry.Registry, map[string]*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}
	reg := registry.New(cfg.Aliases)
	runtimes := map[string]*Runtime{}
	for name, pc := range cfg.Providers {
		rt, err := NewRuntime(cfg, name, pc, reg)
		if err != nil {
			return nil, nil, err
		}
		runtimes[name] = rt
	}
	return reg, runtimes, nil
}

func deepseekModels(rt *Runtime) []registry.Model {
	base := rt.BaseURL
	if base == "" {
		base = "https://api.deepseek.com"
	}
	base = strings.TrimRight(base, "/")
	// DeepSeek 官方同时提供 OpenAI 兼容、Anthropic 兼容与 Responses API 三种端点（官方文档：Responses 专为 Codex 接入而设，base 同为 api.deepseek.com）。
	alt := map[registry.Format]string{registry.FormatAnthropic: base + "/anthropic", registry.FormatResponses: base}
	return []registry.Model{
		{Provider: rt.Name, ID: "deepseek-flash", Format: registry.FormatOpenAI, BaseURL: base, AltBase: alt, ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text", "image"}, Reasoning: true, ReasoningLevels: []string{"low", "high", "max"}},
		{Provider: rt.Name, ID: "deepseek-v4-pro", Format: registry.FormatOpenAI, BaseURL: base, AltBase: alt, ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text"}, Reasoning: true, ReasoningLevels: []string{"high", "max"}},
	}
}

// withGatewayFormats 为 OpenCode Go 模型补齐三协议基址。
// 官方文档：每个文本模型也可经其他 API 调用，控制台（网关）负责转换——故三协议都可直转。
func withGatewayFormats(models []registry.Model) []registry.Model {
	bases := map[registry.Format]string{
		registry.FormatOpenAI:    "https://opencode.ai/inference/go/openai/v1",
		registry.FormatAnthropic: "https://opencode.ai/inference/go/anthropic",
		registry.FormatResponses: "https://opencode.ai/inference/go/openai/v1",
	}
	for i := range models {
		alt := map[registry.Format]string{}
		for f, b := range bases {
			if f != models[i].Format {
				alt[f] = b
			}
		}
		models[i].AltBase = alt
	}
	return models
}

func configPresetTypes() []string {
	out := make([]string, 0, len(config.KnownProviderTypes))
	for t := range config.KnownProviderTypes {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func extraModels(name string, rt *Runtime, pc config.ProviderConfig) []registry.Model { return nil }
