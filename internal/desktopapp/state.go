package desktopapp

import (
	"sort"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/monitor"
	"providergateway/internal/providers"
)

type ModelView struct {
	ID           string `json:"id"`
	PublicID     string `json:"publicId"`
	DisplayName  string `json:"displayName,omitempty"`  // 带费率后缀的展示名（标识仍为 publicId）
	DisplayAlias string `json:"displayAlias,omitempty"` // 用户自定义的展示别名（不含费率后缀）
	Price        string `json:"price,omitempty"`        // 费率标签，如 x0.69 / 免费
	Context      int    `json:"contextWindow"`
	// ContextWindows 是该模型支持的上下文大小列表（升序）。
	ContextWindows []int `json:"contextWindows,omitempty"`
	// SelectedContext 是用户为该模型显式选定的导出上下文大小；0 表示跟随模型上限。
	SelectedContext int      `json:"selectedContextWindow,omitempty"`
	MaxTokens       int      `json:"maxTokens"`
	Input           []string `json:"input"`
	Reasoning       bool     `json:"reasoning"`
	Enabled         bool     `json:"enabled"`
	Formats         []string `json:"formats"` // 上游真实支持的协议集（直通徽标用）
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
	QuotaAuth    string              `json:"quotaAuth,omitempty"` // 额度查询鉴权写法：bearer / raw / auto
	APIKeySet    bool                `json:"apiKeySet"`
}

// CustomEndpointInput 是桌面端新增/编辑自定义端点的表单输入。
// APIKey 只在 Add 时生效；编辑时请在卡片上的密钥输入框修改（留空保存=清除）。
type CustomEndpointInput struct {
	// APIKey：nil = 不改动（编辑时保留原密钥）；非 nil 时按值写入，空串 = 清除密钥。
	APIKey       *string             `json:"apiKey,omitempty"`
	BaseURL      string              `json:"baseUrl"`
	Protocols    []string            `json:"protocols"`
	ProtocolURLs map[string]string   `json:"protocolUrls,omitempty"`
	ModelsURL    string              `json:"modelsUrl,omitempty"`
	QuotaURL     string              `json:"quotaUrl,omitempty"`
	QuotaFormat  *config.QuotaFormat `json:"quotaFormat,omitempty"`
	QuotaAuth    string              `json:"quotaAuth,omitempty"`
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
	Listen            string `json:"listen"`
	DisplayBase       string `json:"displayBase"`
	ApiBase           string `json:"apiBase"`
	Proxy             string `json:"proxy"`
	GatewayKeySet     bool   `json:"gatewayKeySet"`
	Running           bool   `json:"running"`
	ServeErr          string `json:"serveErr"`
	ConfigPath        string `json:"configPath"`
	EnabledCount      int    `json:"enabledCount"`
	TotalCount        int    `json:"totalCount"`
	CodexCatalogCount int    `json:"codexCatalogCount"`
	CodexCatalogErr   string `json:"codexCatalogErr,omitempty"`
	// ExportRewriteErr 是最近一次重写已应用导出文件失败的原因（空=没有失败）。
	ExportRewriteErr string `json:"exportRewriteErr,omitempty"`
	// ExportSyncErr 是最近一次自动同步没能更新导出文件的原因（空=没有失败）。
	ExportSyncErr string `json:"exportSyncErr,omitempty"`
	// AutoStart 是「登录时自动启动」的状态：状态存在系统里，不另存一份到配置文件。
	AutoStart AutoStartView `json:"autoStart"`
	// StartGatewayOnLaunch 表示打开 App 时会自动启动网关。
	StartGatewayOnLaunch        bool                `json:"startGatewayOnLaunch"`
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
	Region      string `json:"region,omitempty"`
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
	st := a.snapshotState()
	// 自启状态在锁外取：Windows 上这一步要起 reg.exe 子进程，
	// 放在锁里会把整个应用卡住（界面每 4 秒轮询一次状态）。
	st.AutoStart = autoStartStatus()
	return st
}

// snapshotState 组出界面要用的状态快照。
func (a *App) snapshotState() State {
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
		ExportRewriteErr:     a.exportRewriteErr,
		ExportSyncErr:        a.exportSyncErr,
		StartGatewayOnLaunch: a.StartGatewayOnLaunchEnabled(),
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
				ModelsURL: pc.ModelsURL, QuotaURL: pc.QuotaURL, QuotaFormat: pc.QuotaFormat,
				QuotaAuth: pc.QuotaAuth, APIKeySet: apiKeySet,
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
				Context: m.ContextWindow, ContextWindows: modelContextCandidates(m),
				SelectedContext: a.cfg.Desktop.ModelContextWindows[pub], MaxTokens: m.MaxTokens,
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
			Region: preset.Region,
			Added:  added, Enabled: added && pc.IsEnabled(),
		})
	}
	return st
}
