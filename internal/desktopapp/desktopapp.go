package desktopapp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/monitor"
	"providergateway/internal/providers"
	"providergateway/internal/registry"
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
	// exportRewriteErr 记录最近一次「按模型调整上下文大小后重写已应用导出文件」的失败原因。
	exportRewriteErr string
	// exportSyncErr 记录最近一次「自动同步没能更新导出文件」的原因（空=没有失败）。
	// Codex 侧另有 codexCatalogErr（全局横幅）；其它 harness 只有这个出口。
	exportSyncErr  string
	quotas         map[string]QuotaView
	quotaUpdatedAt string
	quotaInflight  bool
	quotaDone      chan struct{}
	checkinSvc     *checkin.Service
	monitor        *monitor.Store
	// 后台目录刷新回调会回写配置文件；关闭时需要拦下并等它收尾。
	hookMu    sync.Mutex
	hookCond  *sync.Cond
	hookCount int
	hookStop  bool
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
	app.hookCond = sync.NewCond(&app.hookMu)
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
	// 这里只做清理，不碰用户文件：构造阶段就改已应用的配置，
	// 会让单测（以及用户刚改完设置的时机）出现意料之外的写盘。
	for name, rt := range runtimes {
		if rt.CatalogFetched() {
			if err := app.reconcileCatalogLocked(name); err != nil {
				app.catalogErrs[name] = err.Error()
			}
		}
	}
	app.refreshQuotasLocked()
	app.mu.Unlock()
	return app, nil
}

func (a *App) saveLocked() error {
	data, err := json.MarshalIndent(a.cfg, "", "  ")
	if err != nil {
		return err
	}
	out := append(data, byte(10))
	return replaceFile(a.cfgPath, out, 0600)
}

func (a *App) Registry() *registry.Registry { return a.reg }
