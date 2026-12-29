package desktopapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/monitor"
	"providergateway/internal/providers"
	"providergateway/internal/registry"
	"providergateway/internal/server"
	"providergateway/internal/upstream"
)

// App 是桌面端的应用核心（与 Wails 框架解耦，便于测试）。
type App struct {
	mu                sync.Mutex
	cfg               *config.Config
	cfgPath           string
	reg               *registry.Registry
	runtimes          map[string]*providers.Runtime
	httpServer        *http.Server
	running           bool
	serveErr          error
	catalogErrs       map[string]string
	codexCatalogCount int
	codexCatalogErr   string
	quotas            map[string]QuotaView
	quotaUpdatedAt    string
	quotaInflight     bool
	quotaDone         chan struct{}
	checkinSvc        *checkin.Service
	monitor           *monitor.Store
}

func DefaultConfigPath() string {
	if v := os.Getenv("PROVIDER_GATEWAY_HOME"); v != "" {
		return filepath.Join(v, "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(home, ".provider-gateway", "config.json")
}

func New(cfgPath string) (*App, error) {
	if cfgPath == "" {
		cfgPath = DefaultConfigPath()
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	reg, runtimes, err := providers.Build(cfg)
	if err != nil {
		return nil, err
	}
	app := &App{
		cfg: cfg, cfgPath: cfgPath, reg: reg, runtimes: runtimes,
		catalogErrs: map[string]string{}, quotas: map[string]QuotaView{},
		monitor: monitor.New(monitor.DefaultRecentLimit),
	}
	app.checkinSvc = newCheckinService(app)
	app.mu.Lock()
	// 启动时应用配置中的全局上游代理（空值回退系统环境代理）。
	if err := upstream.SetProxy(cfg.Proxy); err != nil {
		app.mu.Unlock()
		return nil, err
	}
	for name, rt := range runtimes {
		rt.SetCatalogChangeHook(app.catalogRefreshHook(name))
	}
	// 初始化时把持久化的展示别名注入注册表，保证导出与目录同步立即使用别名。
	app.refreshAllDisplayAliasesLocked()
	// 首次自动刷新可能早于回调安装完成；已成功的刷新需要补做一次清理。
	for name, rt := range runtimes {
		if rt.CatalogFetched() {
			if err := app.onCatalogFetchedLocked(name); err != nil {
				app.catalogErrs[name] = err.Error()
			}
		}
	}
	app.refreshQuotasLocked()
	app.mu.Unlock()
	return app, nil
}

type ModelView struct {
	ID           string   `json:"id"`
	PublicID     string   `json:"publicId"`
	DisplayName  string   `json:"displayName,omitempty"`  // 带费率后缀的展示名（标识仍为 publicId）
	DisplayAlias string   `json:"displayAlias,omitempty"` // 用户自定义的展示别名（不含费率后缀）
	Price        string   `json:"price,omitempty"`        // 费率标签，如 x0.69 / 免费
	Context      int      `json:"contextWindow"`
	MaxTokens    int      `json:"maxTokens"`
	Input        []string `json:"input"`
	Reasoning    bool     `json:"reasoning"`
	Enabled      bool     `json:"enabled"`
	Formats      []string `json:"formats"` // 上游真实支持的协议集（直通徽标用）
}

type ProviderView struct {
	Name          string            `json:"name"`
	Type          string            `json:"type"`
	Label         string            `json:"label,omitempty"`
	Description   string            `json:"description,omitempty"`
	IsBuiltin     bool              `json:"isBuiltin"`
	Enabled       bool              `json:"enabled"`
	KeyEnvs       []string          `json:"keyEnvs"`
	APIKeySet     bool              `json:"apiKeySet"`
	APIKeyFromEnv string            `json:"apiKeyFromEnv,omitempty"`
	IsWorkBuddy   bool              `json:"isWorkBuddy"`
	CatalogErr    string            `json:"catalogErr"`
	Models        []ModelView       `json:"models"`
	Endpoint      *EndpointView     `json:"endpoint,omitempty"`
	Quota         *QuotaView        `json:"quota,omitempty"`
	DailyCheckin  *DailyCheckinView `json:"dailyCheckin,omitempty"`
}

// DailyCheckinView 是桌面端展示的 WorkBuddy 每日签到设置与最近结果。
type DailyCheckinView struct {
	Enabled     bool    `json:"enabled"`
	Runnable    bool    `json:"runnable"`
	CanRun      bool    `json:"canRun"`
	At          string  `json:"at"`
	Status      string  `json:"status,omitempty"`
	Credit      float64 `json:"credit,omitempty"`
	DailyCredit float64 `json:"dailyCredit,omitempty"`
	StreakDays  int     `json:"streakDays,omitempty"`
	Message     string  `json:"message,omitempty"`
	Error       string  `json:"error,omitempty"`
	CheckedAt   string  `json:"checkedAt,omitempty"`
	NextRetryAt string  `json:"nextRetryAt,omitempty"`
}

// QuotaView 是桌面端展示单个渠道额度的统一视图。
type QuotaView struct {
	Status    string                  `json:"status"` // ok / error / unsupported / loading
	Kind      string                  `json:"kind,omitempty"`
	Summary   string                  `json:"summary,omitempty"`
	Error     string                  `json:"error,omitempty"`
	CheckedAt string                  `json:"checkedAt,omitempty"`
	Metrics   []providers.QuotaMetric `json:"metrics,omitempty"`
	Values    map[string]any          `json:"values,omitempty"`
}

// EndpointView 是自定义端点编辑表单需要的配置（不含任何密钥）。
type EndpointView struct {
	BaseURL      string              `json:"baseUrl"`
	Protocols    []string            `json:"protocols"`
	ProtocolURLs map[string]string   `json:"protocolUrls,omitempty"`
	ModelsURL    string              `json:"modelsUrl,omitempty"`
	QuotaURL     string              `json:"quotaUrl,omitempty"`
	QuotaFormat  *config.QuotaFormat `json:"quotaFormat,omitempty"`
	APIKeySet    bool                `json:"apiKeySet"`
}

// CustomEndpointInput 是桌面端新增/编辑自定义端点的表单输入。
// APIKey 只在 Add 时生效；编辑时请在卡片上的密钥输入框修改（留空保存=清除）。
type CustomEndpointInput struct {
	APIKey       string              `json:"apiKey,omitempty"`
	BaseURL      string              `json:"baseUrl"`
	Protocols    []string            `json:"protocols"`
	ProtocolURLs map[string]string   `json:"protocolUrls,omitempty"`
	ModelsURL    string              `json:"modelsUrl,omitempty"`
	QuotaURL     string              `json:"quotaUrl,omitempty"`
	QuotaFormat  *config.QuotaFormat `json:"quotaFormat,omitempty"`
}

func canonicalProtocolNames(in []string) []string {
	set := map[string]bool{}
	for _, p := range in {
		set[p] = true
	}
	var out []string
	for _, p := range []string{"openai", "anthropic", "responses"} {
		if set[p] {
			out = append(out, p)
		}
	}
	return out
}

type State struct {
	Listen                      string              `json:"listen"`
	DisplayBase                 string              `json:"displayBase"`
	ApiBase                     string              `json:"apiBase"`
	Proxy                       string              `json:"proxy"`
	GatewayKeySet               bool                `json:"gatewayKeySet"`
	Running                     bool                `json:"running"`
	ServeErr                    string              `json:"serveErr"`
	ConfigPath                  string              `json:"configPath"`
	EnabledCount                int                 `json:"enabledCount"`
	TotalCount                  int                 `json:"totalCount"`
	CodexCatalogCount           int                 `json:"codexCatalogCount"`
	CodexCatalogErr             string              `json:"codexCatalogErr,omitempty"`
	Harnesses                   []HarnessExportView `json:"harnesses"`
	Providers                   []ProviderView      `json:"providers"`
	Presets                     []PresetView        `json:"presets"`
	QuotaUpdatedAt              string              `json:"quotaUpdatedAt,omitempty"`
	QuotaRefreshIntervalSeconds int                 `json:"quotaRefreshIntervalSeconds"`
	Monitoring                  monitor.Snapshot    `json:"monitoring"`
}

// PresetView 描述一个可以一键启用的内置 provider。
type PresetView struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description"`
	APIKeyEnv   string `json:"apiKeyEnv,omitempty"`
	BaseURL     string `json:"baseUrl,omitempty"`
	QuotaKind   string `json:"quotaKind,omitempty"`
	Added       bool   `json:"added"`
	Enabled     bool   `json:"enabled"`
}

func providerOrder(names []string) []string {
	prio := map[string]int{"deepseek": 0, "opencode-go": 1, "workbuddy": 2, "workbuddy-ai": 3}
	sort.Slice(names, func(i, j int) bool {
		pi, oki := prio[names[i]]
		pj, okj := prio[names[j]]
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

func displayHost(listen string) string {
	host := listen
	if strings.HasPrefix(host, "0.0.0.0") {
		host = "127.0.0.1" + strings.TrimPrefix(host, "0.0.0.0")
	} else if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	} else if strings.HasPrefix(host, "[::]") {
		host = "127.0.0.1" + strings.TrimPrefix(host, "[::]")
	}
	return "http://" + host
}

func (a *App) GetState() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	base := displayHost(a.cfg.Listen)
	names := make([]string, 0, len(a.runtimes))
	for n := range a.runtimes {
		names = append(names, n)
	}
	providerOrder(names)
	st := State{
		Listen: a.cfg.Listen, DisplayBase: base, ApiBase: base + "/v1", Proxy: a.cfg.Proxy, GatewayKeySet: a.cfg.APIKey != "",
		Running: a.running, ConfigPath: a.cfgPath, EnabledCount: len(a.reg.Models()),
		CodexCatalogCount: a.codexCatalogCount, CodexCatalogErr: a.codexCatalogErr,
	}
	if a.serveErr != nil {
		st.ServeErr = a.serveErr.Error()
	}
	for _, name := range names {
		rt := a.runtimes[name]
		pc := a.cfg.Providers[name]
		apiKeySet, apiKeyFromEnv := rt.APIKeyStatus()
		pv := ProviderView{
			Name: name, Type: rt.Type, Enabled: pc.IsEnabled(), KeyEnvs: rt.KeyEnvs,
			APIKeySet: apiKeySet, APIKeyFromEnv: apiKeyFromEnv,
			IsWorkBuddy: rt.Type == "workbuddy", CatalogErr: a.catalogErrs[name],
		}
		// 内置预设仅用于展示标签与描述；用户自建的同名自定义端点不算内置渠道。
		if preset, ok := config.PresetForConfig(name, pc); ok {
			pv.Label = preset.Label
			pv.Description = preset.Description
			pv.IsBuiltin = true
		}
		if q, ok := a.quotas[name]; ok {
			pv.Quota = &q
		}
		if rt.Type == "custom" {
			ep := &EndpointView{
				BaseURL: pc.BaseURL, Protocols: canonicalProtocolNames(pc.Protocols),
				ModelsURL: pc.ModelsURL, QuotaURL: pc.QuotaURL, QuotaFormat: pc.QuotaFormat, APIKeySet: apiKeySet,
			}
			if len(pc.ProtocolURLs) > 0 {
				ep.ProtocolURLs = map[string]string{}
				for k, v := range pc.ProtocolURLs {
					if v != "" {
						ep.ProtocolURLs[k] = v
					}
				}
			}
			pv.Endpoint = ep
		}
		if rt.Type == "workbuddy" {
			pv.DailyCheckin = a.dailyCheckinViewLocked(name)
		}
		enabledSet := map[string]bool{}
		allEnabled := pc.Models == nil
		for _, id := range pc.Models {
			enabledSet[id] = true
		}
		for _, m := range a.modelsWithDisplayAliases(rt.AllModels()) {
			st.TotalCount++
			pub := m.PublicID()
			formats := make([]string, 0, 3)
			for _, f := range m.SupportedFormats() {
				formats = append(formats, string(f))
			}
			mv := ModelView{
				ID: m.ID, PublicID: pub, DisplayName: m.DisplayName(),
				DisplayAlias: m.DisplayAlias, Price: m.Price.Display(),
				Context: m.ContextWindow, MaxTokens: m.MaxTokens,
				Input: m.Input, Reasoning: m.Reasoning, Enabled: allEnabled || enabledSet[m.ID],
				Formats: formats,
			}
			pv.Models = append(pv.Models, mv)
		}
		st.Providers = append(st.Providers, pv)
	}
	st.Harnesses = a.harnessExportViewsLocked()
	st.QuotaUpdatedAt = a.quotaUpdatedAt
	st.QuotaRefreshIntervalSeconds = int(quotaAutoRefreshInterval / time.Second)
	st.Monitoring = a.monitor.Snapshot()
	for _, presetName := range config.BuiltinPresetNames() {
		preset := config.BuiltinPresets[presetName]
		pc, added := a.cfg.Providers[presetName]
		st.Presets = append(st.Presets, PresetView{
			Name: preset.Name, Type: preset.Type, Label: preset.Label, Description: preset.Description,
			APIKeyEnv: preset.APIKeyEnv, BaseURL: preset.BaseURL, QuotaKind: preset.QuotaKind,
			Added: added, Enabled: added && pc.IsEnabled(),
		})
	}
	return st
}

func (a *App) saveLocked() error {
	data, err := json.MarshalIndent(a.cfg, "", "  ")
	if err != nil {
		return err
	}
	out := append(data, byte(10))
	return replaceFile(a.cfgPath, out, 0600)
}

func (a *App) syncProviderLocked(name string) {
	rt := a.runtimes[name]
	if rt == nil {
		return
	}
	rt.SetConfig(a.cfg.Providers[name])
	a.reg.ReplaceProvider(name, a.modelsWithDisplayAliases(rt.LiveModels()))
	a.syncCodexCatalogLocked()
}

// modelsWithDisplayAliases 将用户的展示别名注入实时模型目录；
// 别名只影响 DisplayName，不影响模型 id 与路由。
func (a *App) modelsWithDisplayAliases(models []registry.Model) []registry.Model {
	for i := range models {
		models[i].DisplayAlias = strings.TrimSpace(a.cfg.ModelDisplayNames[models[i].PublicID()])
	}
	return models
}

func (a *App) refreshAllDisplayAliasesLocked() {
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
	for name, rt := range a.runtimes {
		rt.SetConfig(a.cfg.Providers[name])
		a.reg.ReplaceProvider(name, a.modelsWithDisplayAliases(rt.LiveModels()))
	}
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
}

func cloneStringMap(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

// reconcileCatalogConfigLocked 仅在成功取得上游目录后调用。目录是模型有效性的
// 唯一判据：清理已失效的激活项、展示别名和完整模型名路由别名，但保留仍然有效的项。
func (a *App) reconcileCatalogConfigLocked(provider string) error {
	rt := a.runtimes[provider]
	if rt == nil {
		return nil
	}
	models := rt.AllModels()
	valid := make(map[string]bool, len(models))
	for _, model := range models {
		valid[model.ID] = true
	}
	pc := a.cfg.Providers[provider]
	oldModels := pc.Models
	oldDisplayNames := cloneStringMap(a.cfg.ModelDisplayNames)
	oldAliases := cloneStringMap(a.cfg.Aliases)
	changed := false

	next := make([]string, 0, len(models))
	seen := make(map[string]bool, len(models))
	if pc.Models == nil {
		// nil 表示目录尚未取得的初始阶段。成功拿到目录后，把“全部激活”
		// 展开成明确的激活列表，后续新增模型不再自动激活。
		for _, model := range models {
			if model.ID != "" && !seen[model.ID] {
				seen[model.ID] = true
				next = append(next, model.ID)
			}
		}
	} else {
		for _, id := range pc.Models {
			if !valid[id] || seen[id] {
				changed = true
				continue
			}
			seen[id] = true
			next = append(next, id)
		}
	}
	if pc.Models == nil || !slices.Equal(pc.Models, next) {
		changed = true
	}
	pc.Models = next

	providerPrefix := provider + "/"
	for publicID := range a.cfg.ModelDisplayNames {
		id, ok := strings.CutPrefix(publicID, providerPrefix)
		if ok && !valid[id] {
			delete(a.cfg.ModelDisplayNames, publicID)
			changed = true
		}
	}
	for alias, target := range a.cfg.Aliases {
		id, ok := strings.CutPrefix(target, providerPrefix)
		if ok && !valid[id] {
			delete(a.cfg.Aliases, alias)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		pc.Models = oldModels
		a.cfg.Providers[provider] = pc
		a.cfg.ModelDisplayNames = oldDisplayNames
		a.cfg.Aliases = oldAliases
		return fmt.Errorf("保存模型目录清理结果: %w", err)
	}
	return nil
}

func (a *App) onCatalogFetchedLocked(provider string) error {
	if _, ok := a.runtimes[provider]; !ok {
		return nil
	}
	if err := a.reconcileCatalogConfigLocked(provider); err != nil {
		return err
	}
	if rt := a.runtimes[provider]; rt != nil {
		rt.SetConfig(a.cfg.Providers[provider])
	}
	// runtime 已在拉取成功后替换注册表模型；这里只同步可能被清理的别名配置。
	// 自动导出仍严格遵守 harness 的 autoSync 开关，不能因后台刷新无条件写文件。
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) catalogRefreshHook(provider string) func() error {
	return func() error {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.onCatalogFetchedLocked(provider)
	}
}

// installCatalogRefreshHookLocked 在 runtime 已启动刷新时补齐“回调晚于首次成功请求”
// 的竞态；调用方需持有 a.mu。
func (a *App) installCatalogRefreshHookLocked(provider string, rt *providers.Runtime) {
	rt.SetCatalogChangeHook(a.catalogRefreshHook(provider))
	if rt.CatalogFetched() {
		if err := a.onCatalogFetchedLocked(provider); err != nil {
			a.catalogErrs[provider] = err.Error()
		}
	}
}

// SetModelDisplayName 设置或清除某个模型的展示别名（空字符串恢复默认名）。
// 别名按 provider/model 保存，不改写模型 id、激活列表或费率后缀。
func (a *App) SetModelDisplayName(publicID string, alias string) error {
	publicID = strings.TrimSpace(publicID)
	alias = strings.TrimSpace(alias)
	a.mu.Lock()
	defer a.mu.Unlock()
	found := false
	for _, rt := range a.runtimes {
		// GetState 展示的是完整目录（含未勾选的模型），别名编辑应按同一范围校验。
		for _, m := range rt.AllModels() {
			if m.PublicID() == publicID {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return fmt.Errorf("unknown model %q", publicID)
	}
	if alias != "" {
		if a.cfg.ModelDisplayNames == nil {
			a.cfg.ModelDisplayNames = map[string]string{}
		}
		a.cfg.ModelDisplayNames[publicID] = alias
	} else {
		delete(a.cfg.ModelDisplayNames, publicID)
	}
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.refreshAllDisplayAliasesLocked()
	return nil
}

func (a *App) SetListen(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return fmt.Errorf("listen address is empty")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if addr == a.cfg.Listen {
		if err := a.saveLocked(); err != nil {
			return err
		}
		a.maybeSyncHarnessesLocked()
		return nil
	}
	probe := *a.cfg
	probe.Listen = addr
	if err := probe.Validate(); err != nil {
		return err
	}
	if !a.running {
		a.cfg.Listen = addr
		if err := a.saveLocked(); err != nil {
			return err
		}
		a.maybeSyncHarnessesLocked()
		return nil
	}
	// 运行中改地址：先在新地址上绑好监听，失败则保持旧服务不动；成功后切换并停掉旧服务。
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	oldAddr := a.cfg.Listen
	oldSrv := a.httpServer
	a.cfg.Listen = addr
	if err := a.saveLocked(); err != nil {
		_ = listener.Close()
		a.cfg.Listen = oldAddr
		return err
	}
	srv := &http.Server{Addr: addr, Handler: server.NewWithMonitor(a.cfg, a.reg, a.runtimes, a.monitor).Handler(), ReadHeaderTimeout: 30 * time.Second}
	a.httpServer = srv
	a.serveErr = nil
	if oldSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = oldSrv.Shutdown(ctx)
		cancel()
	}
	a.serveAsync(srv, listener)
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) SetGatewayAPIKey(key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.APIKey = strings.TrimSpace(key)
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.maybeSyncHarnessesLocked()
	return nil
}

// SetProxy 保存并全局应用上游代理（留空=跟随系统环境变量代理）。
// 先校验并热更新客户端，再写配置文件，避免保存失败导致运行态与配置不一致。
func (a *App) SetProxy(raw string) error {
	clean, _, err := config.ValidateProxyURL(raw)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := upstream.SetProxy(clean); err != nil {
		return err
	}
	old := a.cfg.Proxy
	a.cfg.Proxy = clean
	if err := a.saveLocked(); err != nil {
		a.cfg.Proxy = old
		_ = upstream.SetProxy(old)
		return err
	}
	return nil
}

// GetGatewayAPIKey 返回当前网关密钥，仅用于桌面端“显示/隐藏”切换，
// 不随 GetState 周期轮询下发。
func (a *App) GetGatewayAPIKey() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.APIKey
}

// SetProviderAPIKey 保存某渠道的上游 API 密钥到配置（明文落盘 0600；留空=清除）。
// 密钥不经 GetState 回显，仅暴露是否已配置及环境变量来源。
func (a *App) SetProviderAPIKey(name string, key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	pc.APIKey = strings.TrimSpace(key)
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(name)
	return nil
}

// GetProviderAPIKey 返回某渠道当前生效的上游 API 密钥，仅用于桌面端
// “显示/隐藏密码”切换，不随 GetState 周期轮询下发。
func (a *App) GetProviderAPIKey(name string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[name]
	if !ok {
		return "", fmt.Errorf("unknown provider %q", name)
	}
	return rt.APIKeyValue(), nil
}

func (a *App) SetProviderEnabled(name string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	b := enabled
	pc.Enabled = &b
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(name)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) SetModelEnabled(provider, modelID string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	pc := a.cfg.Providers[provider]
	all := rt.AllModels()
	found := false
	for _, m := range all {
		if m.ID == modelID {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("unknown model %s/%s", provider, modelID)
	}
	var current []string
	if pc.Models == nil {
		for _, m := range all {
			current = append(current, m.ID)
		}
	} else {
		current = append([]string{}, pc.Models...)
	}
	has := false
	for _, id := range current {
		if id == modelID {
			has = true
		}
	}
	if enabled && !has {
		current = append(current, modelID)
	}
	if !enabled && has {
		next := make([]string, 0, len(current))
		for _, id := range current {
			if id != modelID {
				next = append(next, id)
			}
		}
		current = next
	}
	if current == nil {
		current = []string{}
	}
	order := map[string]int{}
	for i, m := range all {
		order[m.ID] = i
	}
	sort.Slice(current, func(i, j int) bool { return order[current[i]] < order[current[j]] })
	pc.Models = current
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) SetAllModelsEnabled(provider string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	pc := a.cfg.Providers[provider]
	if enabled {
		all := rt.AllModels()
		pc.Models = make([]string, 0, len(all))
		for _, model := range all {
			pc.Models = append(pc.Models, model.ID)
		}
	} else {
		pc.Models = []string{}
	}
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

// SetEnabledModels replaces this provider's enabled-model whitelist in one shot.
func (a *App) SetEnabledModels(provider string, ids []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rt, ok := a.runtimes[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	all := rt.AllModels()
	allowed := make(map[string]bool, len(all))
	for _, m := range all {
		allowed[m.ID] = true
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !allowed[id] {
			return fmt.Errorf("unknown model %s/%s", provider, id)
		}
		want[id] = true
	}
	chosen := make([]string, 0, len(want))
	for _, m := range all {
		if want[m.ID] {
			chosen = append(chosen, m.ID)
		}
	}
	pc := a.cfg.Providers[provider]
	pc.Models = chosen
	a.cfg.Providers[provider] = pc
	if err := a.saveLocked(); err != nil {
		return err
	}
	a.syncProviderLocked(provider)
	a.syncCodexCatalogLocked()
	a.maybeSyncHarnessesLocked()
	return nil
}

func (a *App) startGatewayLocked() error {
	if a.running {
		return fmt.Errorf("gateway already running on %s", a.cfg.Listen)
	}
	srv := &http.Server{Addr: a.cfg.Listen, Handler: server.NewWithMonitor(a.cfg, a.reg, a.runtimes, a.monitor).Handler(), ReadHeaderTimeout: 30 * time.Second}
	a.httpServer = srv
	a.running = true
	a.serveErr = nil
	a.serveAsync(srv, nil)
	return nil
}

func (a *App) StartGateway() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.startGatewayLocked()
}

// shutdownGatewayLocked 与 StopGateway 等价，但要求调用方已持有 a.mu。
// 自定义端点 CRUD 在改 runtimes map 前先 Shutdown，避免运行中的 handler 读 map 竞争。
func (a *App) shutdownGatewayLocked() error {
	srv := a.httpServer
	if srv == nil {
		a.running = false
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	a.httpServer = nil
	a.running = false
	if err != nil {
		return fmt.Errorf("shutdown gateway: %w", err)
	}
	return nil
}

// serveAsync 在后台跑 HTTP 服务；仅当退出的是当前服务时才回写运行状态，
// 避免改地址重绑后旧服务 goroutine 把新服务的状态冲掉。
func (a *App) serveAsync(srv *http.Server, listener net.Listener) {
	go func() {
		var err error
		if listener != nil {
			err = srv.Serve(listener)
		} else {
			err = srv.ListenAndServe()
		}
		a.mu.Lock()
		if a.httpServer == srv {
			a.running = false
			if err != nil && err != http.ErrServerClosed {
				a.serveErr = err
			}
		}
		a.mu.Unlock()
	}()
}

func (a *App) StopGateway() error {
	a.mu.Lock()
	srv := a.httpServer
	a.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	a.mu.Lock()
	a.httpServer = nil
	a.running = false
	a.mu.Unlock()
	return err
}

func (a *App) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

func (a *App) RefreshCatalog(provider string) (int, error) {
	a.mu.Lock()
	rt, ok := a.runtimes[provider]
	a.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("unknown provider %q", provider)
	}
	n, err := rt.RefreshCatalog()
	a.mu.Lock()
	if err != nil {
		a.catalogErrs[provider] = err.Error()
	} else {
		delete(a.catalogErrs, provider)
	}
	a.maybeSyncHarnessesLocked()
	a.mu.Unlock()
	return n, err
}

// SetHarnessAutoSync 控制单个 harness 是否在模型目录/启用状态变化时自动同步导出文件。
func (a *App) SetHarnessAutoSync(id string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	known := false
	for _, ex := range harnessExporters() {
		if ex.id == id {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("未知的 Harness 导出器 %q", id)
	}
	if err := a.setAutoSyncHarness(id, enabled); err != nil {
		return err
	}
	if enabled {
		if err := a.syncHarnessLocked(id); err != nil {
			return err
		}
	}
	return nil
}

// SetAllHarnessAutoSync 批量开启或关闭全部 harness 的自动同步。
func (a *App) SetAllHarnessAutoSync(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.setAllAutoSyncHarnesses(enabled); err != nil {
		return err
	}
	if enabled {
		return a.syncEnabledHarnessesLocked()
	}
	return nil
}

// maybeSyncHarnessesLocked 按每个 harness 的自动同步开关更新导出文件；需持有 a.mu。
func (a *App) maybeSyncHarnessesLocked() {
	_ = a.syncEnabledHarnessesLocked()
}

func (a *App) syncEnabledHarnessesLocked() error {
	var firstErr error
	for _, ex := range harnessExporters() {
		if !a.autoSyncHarnesses()[ex.id] {
			continue
		}
		if err := a.syncHarnessLocked(ex.id); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (a *App) syncHarnessLocked(id string) error {
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok && (st.ExportPath != "" || st.ConfigPath != "") {
		_, err := a.applyHarnessLocked(id, st.ExportPath, st.ConfigPath, "自动同步前自动备份", false)
		if err != nil && id == "codex" {
			a.codexCatalogErr = err.Error()
		}
		return err
	}
	chosen, err := findHarnessExporter(id)
	if err != nil {
		return err
	}
	rawPath := strings.TrimSpace(chosen.defaultPath(a))
	if rawPath == "" || len(a.reg.Models()) == 0 {
		return nil
	}
	resolved, err := resolveHarnessExportPath(rawPath)
	if err != nil {
		if id == "codex" {
			a.codexCatalogErr = err.Error()
		}
		return err
	}
	data, err := chosen.render(a, resolved)
	if err != nil {
		if id == "codex" {
			a.codexCatalogErr = err.Error()
		}
		return err
	}
	target, err := readHarnessTarget(resolved, data, true, 0644)
	if err != nil {
		return err
	}
	if !target.changed {
		if id == "codex" {
			a.codexCatalogCount = len(a.reg.Models())
			a.codexCatalogErr = ""
		}
		return nil
	}
	if _, err := createHarnessBackup(id, "自动同步前自动备份", []harnessApplyTarget{target}); err != nil {
		return err
	}
	if err := writeHarnessTarget(target); err != nil {
		if id == "codex" {
			a.codexCatalogErr = err.Error()
		}
		return err
	}
	if id == "codex" {
		a.codexCatalogCount = len(a.reg.Models())
		a.codexCatalogErr = ""
	}
	return nil
}

func (a *App) CheckCredential(provider string) (string, error) {
	a.mu.Lock()
	rt, ok := a.runtimes[provider]
	a.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown provider %q", provider)
	}
	return rt.CheckCredential()
}

func (a *App) Registry() *registry.Registry { return a.reg }
