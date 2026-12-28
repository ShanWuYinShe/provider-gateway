package providers

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// Runtime 是一个渠道的运行时：鉴权、URL 拼装、模型清单来源。
type Runtime struct {
	Name     string
	Type     string
	BaseURL  string
	Cfg      config.ProviderConfig
	KeyEnvs  []string
	cfgState *runtimeConfig
	wb       *workBuddyProvider // type=workbuddy 时非空
	gen      *genericProvider   // type=openai-compatible 时非空
	// enabledFn/enabledModelsFn 读取实时配置（GUI 运行时改开关时与注册表同步）。
	enabledFn       func() bool
	enabledModelsFn func() []string
	// onCatalogChange 由桌面 App 注入：成功取得上游目录后清理配置并同步导出文件。
	onCatalogChange func() error
}

type runtimeConfig struct {
	mu sync.RWMutex
	pc config.ProviderConfig
}

func (rt *Runtime) currentConfig() config.ProviderConfig {
	if rt.cfgState == nil {
		return rt.Cfg
	}
	rt.cfgState.mu.RLock()
	defer rt.cfgState.mu.RUnlock()
	return rt.cfgState.pc
}

// SetConfig 以并发安全的方式替换运行中配置；桌面端热更新渠道开关与激活列表时调用。
func (rt *Runtime) SetConfig(pc config.ProviderConfig) {
	rt.Cfg = pc
	if rt.cfgState == nil {
		return
	}
	rt.cfgState.mu.Lock()
	rt.cfgState.pc = pc
	rt.cfgState.mu.Unlock()
}

// FilterModels 按激活列表过滤模型：nil 表示目录未定、暂时全部可见；非 nil（含空切片）严格按列表过滤。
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
	if rt.gen != nil {
		return rt.gen.models()
	}
	return nil
}

// LiveModels 返回该渠道当前应注册到网关的模型（渠道启用 + 激活列表过滤）。
func (rt *Runtime) LiveModels() []registry.Model {
	if rt.enabledFn != nil && !rt.enabledFn() {
		return nil
	}
	enabled := rt.currentConfig().Models
	if rt.enabledModelsFn != nil {
		enabled = rt.enabledModelsFn()
	}
	return FilterModels(rt.AllModels(), enabled)
}

// SetModelsForTest 仅用于测试替换某渠道的实时模型目录。
func (rt *Runtime) SetModelsForTest(models []registry.Model) {
	if rt.wb != nil {
		rt.wb.setModelsForTest(models)
	} else if rt.gen != nil {
		rt.gen.setModelsForTest(models)
	}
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

// RefreshCatalog 手动强制刷新目录并更新可用模型缓存，返回模型总数。
// 即使渠道当前停用也允许刷新，便于启用前确认上游模型；停用渠道不会写入路由注册表。
func (rt *Runtime) RefreshCatalog() (int, error) {
	if rt.wb == nil {
		if rt.gen != nil {
			return rt.gen.refreshOnce(true)
		}
		return len(rt.AllModels()), nil
	}
	return rt.wb.refreshCatalogOnce(true)
}

// APIKeyValue 返回渠道密钥：先取显式配置（支持 ${ENV}），再按 KeyEnvs 逐个查环境变量。
func (rt *Runtime) APIKeyValue() string {
	cfg := rt.currentConfig()
	if cfg.APIKey != "" {
		if v := config.ExpandEnv(cfg.APIKey); v != "" {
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
	cfg := rt.currentConfig()
	if cfg.APIKey != "" {
		if v := config.ExpandEnv(cfg.APIKey); v != "" {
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
	if rt.Name == "opencode-go" {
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
// models into reg. Caller must validate pc up front; live desktop updates go through SetConfig.
func NewRuntime(name string, pc config.ProviderConfig, reg *registry.Registry) (*Runtime, error) {
	rt := &Runtime{Name: name, Type: pc.Type, BaseURL: pc.BaseURL, Cfg: pc, KeyEnvs: pc.KeyEnvs(name)}
	if rt.Type == "" {
		rt.Type = name
	}
	if !config.KnownProviderTypes[rt.Type] && !config.IsLegacyProviderType(rt.Type) {
		return nil, fmt.Errorf("provider %q: unknown type %q (known types: workbuddy, custom)", name, rt.Type)
	}
	if config.IsLegacyProviderType(rt.Type) {
		pc.Type = "custom"
		rt.Type = "custom"
		rt.Cfg = pc
	}
	rt.cfgState = &runtimeConfig{pc: rt.Cfg}
	rt.enabledFn = func() bool { return rt.currentConfig().IsEnabled() }
	rt.enabledModelsFn = func() []string { return rt.currentConfig().Models }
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
	if rt.Type == "custom" || rt.Type == "openai-compatible" {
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

// CatalogFetched 表示该渠道是否已经成功取得过一次上游模型列表。
func (rt *Runtime) CatalogFetched() bool {
	if rt.wb != nil {
		return rt.wb.catalogWasFetched()
	}
	if rt.gen != nil {
		return rt.gen.catalogWasFetched()
	}
	return false
}

// SetCatalogChangeHook 注册上游目录成功刷新后的回调。
func (rt *Runtime) SetCatalogChangeHook(fn func() error) {
	rt.onCatalogChange = fn
	if rt.wb != nil {
		rt.wb.setCatalogChangeHook(fn)
	}
	if rt.gen != nil {
		rt.gen.setCatalogChangeHook(fn)
	}
}

// Stop terminates background catalog refreshes owned by this runtime.
func (rt *Runtime) Stop() {
	if rt.gen != nil {
		rt.gen.stopRefresh()
	}
	if rt.wb != nil {
		rt.wb.stopCatalogRefresh()
	}
}

// Build 按配置组装全部渠道与模型注册表。
func Build(cfg *config.Config) (*registry.Registry, map[string]*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}
	reg := registry.New(cfg.Aliases)
	reg.SetDisplayAliases(cfg.ModelDisplayNames)
	runtimes := map[string]*Runtime{}
	for name, pc := range cfg.Providers {
		rt, err := NewRuntime(name, pc, reg)
		if err != nil {
			return nil, nil, err
		}
		runtimes[name] = rt
	}
	return reg, runtimes, nil
}

// presetCatalogModels 把预设的静态目录转成网关模型。
func presetCatalogModels(name string, entries []config.ModelCatalogEntry, fallbackBase string) []registry.Model {
	out := make([]registry.Model, 0, len(entries))
	for _, e := range entries {
		m := genericEntryModel(name, fallbackBase, e)
		out = append(out, m)
	}
	return out
}
