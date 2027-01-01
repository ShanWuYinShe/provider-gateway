package desktopapp

import (
	"fmt"
	"regexp"
	"strings"

	"providergateway/internal/config"
	"providergateway/internal/providers"
)

// 渠道名同时是模型 ID 的前缀（名称/模型），因此禁止空格与斜杠；大小写字母都允许。
var customEndpointNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func validateCustomEndpointName(name string) error {
	if name == "" {
		return fmt.Errorf("provider name is empty")
	}
	if !customEndpointNameRE.MatchString(name) {
		return fmt.Errorf("invalid provider name %q: use letters (upper or lower case), digits, dot, underscore or hyphen (max 64, start with letter/digit)", name)
	}
	return nil
}

func customEndpointConfigFromInput(in CustomEndpointInput) config.ProviderConfig {
	pc := config.ProviderConfig{
		Type:        "custom",
		BaseURL:     strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		Protocols:   canonicalProtocolNames(in.Protocols),
		ModelsURL:   strings.TrimSpace(in.ModelsURL),
		QuotaURL:    strings.TrimSpace(in.QuotaURL),
		QuotaFormat: in.QuotaFormat,
		QuotaAuth:   strings.TrimSpace(in.QuotaAuth),
	}
	if in.APIKey != nil {
		pc.APIKey = strings.TrimSpace(*in.APIKey)
	}
	for _, proto := range pc.Protocols {
		if raw := strings.TrimSpace(in.ProtocolURLs[proto]); raw != "" {
			if pc.ProtocolURLs == nil {
				pc.ProtocolURLs = map[string]string{}
			}
			pc.ProtocolURLs[proto] = strings.TrimRight(raw, "/")
		}
	}
	return pc
}

// validateCustomEndpointLocked 用完整 config.Validate 校验替换该渠道后的配置。
func (a *App) validateCustomEndpointLocked(name string, pc config.ProviderConfig) error {
	probe := *a.cfg
	probe.Providers = make(map[string]config.ProviderConfig, len(a.cfg.Providers)+1)
	for k, v := range a.cfg.Providers {
		probe.Providers[k] = v
	}
	probe.Providers[name] = pc
	return probe.Validate()
}

// AddCustomEndpoint 从桌面表单新增一个 type=custom 的自定义 API 端点。
func (a *App) AddCustomEndpoint(name string, in CustomEndpointInput) error {
	name = strings.TrimSpace(name)
	if err := validateCustomEndpointName(name); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.cfg.Providers[name]; exists {
		return fmt.Errorf("provider %q already exists", name)
	}
	pc := customEndpointConfigFromInput(in)
	// 额度鉴权留空 = 跟随内置预设，这里立刻补上，免得运行期与磁盘不一致。
	if pc.QuotaAuth == "" {
		pc.QuotaAuth = config.PresetQuotaAuth(name, pc)
	}
	if err := a.validateCustomEndpointLocked(name, pc); err != nil {
		return err
	}
	wasRunning := a.running
	if wasRunning {
		if err := a.shutdownGatewayLocked(); err != nil {
			return err
		}
	}
	a.cfg.Providers[name] = pc
	if err := a.saveLocked(); err != nil {
		delete(a.cfg.Providers, name)
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	rt, err := providers.NewRuntime(name, pc, a.reg)
	if err != nil {
		delete(a.cfg.Providers, name)
		if saveErr := a.saveLocked(); saveErr != nil {
			err = fmt.Errorf("%v (rollback save: %v)", err, saveErr)
		}
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	a.runtimes[name] = rt
	a.installCatalogRefreshHookLocked(name, rt)
	a.syncCodexCatalogLocked()
	if wasRunning {
		if err := a.startGatewayLocked(); err != nil {
			return err
		}
	}
	return nil
}

// UpdateCustomEndpoint 更新自定义端点的协议/URL，保留密钥、启用状态与模型勾选。
func (a *App) UpdateCustomEndpoint(name string, in CustomEndpointInput) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	oldPC, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	if oldPC.Type != "custom" {
		return fmt.Errorf("provider %q is not a custom endpoint", name)
	}
	newPC := customEndpointConfigFromInput(in)
	if in.APIKey == nil {
		newPC.APIKey = oldPC.APIKey // 表单没带密钥 = 保持原样
	}
	newPC.APIKeyEnv = oldPC.APIKeyEnv
	newPC.Enabled = oldPC.Enabled
	newPC.Models = oldPC.Models
	newPC.Catalog = oldPC.Catalog
	// 额度鉴权留空 = 跟随内置预设，这里立刻补上，免得运行期与磁盘不一致。
	if newPC.QuotaAuth == "" {
		newPC.QuotaAuth = config.PresetQuotaAuth(name, newPC)
	}
	if err := a.validateCustomEndpointLocked(name, newPC); err != nil {
		return err
	}
	wasRunning := a.running
	if wasRunning {
		if err := a.shutdownGatewayLocked(); err != nil {
			return err
		}
	}
	oldRT := a.runtimes[name]
	a.cfg.Providers[name] = newPC
	if err := a.saveLocked(); err != nil {
		a.cfg.Providers[name] = oldPC
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	if oldRT != nil {
		oldRT.Stop()
	}
	a.reg.ReplaceProvider(name, nil)
	newRT, err := providers.NewRuntime(name, newPC, a.reg)
	if err != nil {
		a.cfg.Providers[name] = oldPC
		_ = a.saveLocked()
		if restored, restoreErr := providers.NewRuntime(name, oldPC, a.reg); restoreErr == nil {
			a.runtimes[name] = restored
		}
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	a.runtimes[name] = newRT
	delete(a.catalogErrs, name)
	a.installCatalogRefreshHookLocked(name, newRT)
	a.syncCodexCatalogLocked()
	if wasRunning {
		if err := a.startGatewayLocked(); err != nil {
			return err
		}
	}
	return nil
}

// DeleteCustomEndpoint 删除任意渠道；内置预设仍可从「添加渠道」恢复。
func (a *App) DeleteCustomEndpoint(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	wasRunning := a.running
	if wasRunning {
		if err := a.shutdownGatewayLocked(); err != nil {
			return err
		}
	}
	// 删除即从配置中移除；内置预设之后仍可从「添加渠道」重新添加。
	delete(a.cfg.Providers, name)
	if err := a.saveLocked(); err != nil {
		a.cfg.Providers[name] = pc
		if wasRunning {
			_ = a.startGatewayLocked()
		}
		return err
	}
	if rt := a.runtimes[name]; rt != nil {
		rt.Stop()
	}
	delete(a.runtimes, name)
	a.reg.ReplaceProvider(name, nil)
	delete(a.catalogErrs, name)
	delete(a.quotas, name)
	if a.checkinSvc != nil {
		if err := a.checkinSvc.Delete(name); err != nil {
			return err
		}
	}
	a.checkinSvc.Wake()
	a.syncCodexCatalogLocked()
	if wasRunning {
		if err := a.startGatewayLocked(); err != nil {
			return err
		}
	}
	return nil
}
