package main

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"providergateway/internal/desktopapp"
)

// App 是 Wails 绑定层：把 desktopapp 的方法暴露给前端，并补上剪贴板能力。
type App struct {
	ctxMu sync.RWMutex
	ctx   context.Context
	core  *desktopapp.App
	tray  *trayController
}

func (a *App) startup(ctx context.Context) {
	hideDockIconOnDarwin()
	windowVisible.mu.Lock()
	windowVisible.ok = true
	windowVisible.mu.Unlock()
	go a.core.RunQuotaAutoRefresh(ctx)
	go a.core.RunDailyCheckins(ctx)
	a.ctxMu.Lock()
	a.ctx = ctx
	a.ctxMu.Unlock()
}

func (a *App) runtimeContext() context.Context {
	a.ctxMu.RLock()
	defer a.ctxMu.RUnlock()
	return a.ctx
}

func (a *App) shutdown(ctx context.Context) {
	windowVisible.mu.Lock()
	windowVisible.ok = false
	windowVisible.mu.Unlock()
	_ = a.core.StopGateway()
	if a.tray != nil {
		a.tray.shutdown()
	}
}

func (a *App) GetState() desktopapp.State { return a.core.GetState() }

func (a *App) ExportHarness(id, path string) (desktopapp.HarnessExportResult, error) {
	return a.core.ExportHarness(id, path)
}

func (a *App) ApplyHarness(id, exportPath, configPath string) (desktopapp.HarnessExportResult, error) {
	return a.core.ApplyHarness(id, exportPath, configPath)
}

func (a *App) RestoreHarnessBackup(id, backupID string) (desktopapp.HarnessExportResult, error) {
	return a.core.RestoreHarnessBackup(id, backupID)
}

func (a *App) SetListen(addr string) error { return a.core.SetListen(addr) }

func (a *App) SetGatewayAPIKey(key string) error { return a.core.SetGatewayAPIKey(key) }

func (a *App) GetGatewayAPIKey() string { return a.core.GetGatewayAPIKey() }

func (a *App) SetProxy(raw string) error { return a.core.SetProxy(raw) }

func (a *App) SetProviderAPIKey(provider, key string) error {
	return a.core.SetProviderAPIKey(provider, key)
}

func (a *App) GetProviderAPIKey(provider string) (string, error) {
	return a.core.GetProviderAPIKey(provider)
}

func (a *App) AddCustomEndpoint(name string, in desktopapp.CustomEndpointInput) error {
	return a.core.AddCustomEndpoint(name, in)
}

func (a *App) UpdateCustomEndpoint(name string, in desktopapp.CustomEndpointInput) error {
	return a.core.UpdateCustomEndpoint(name, in)
}

func (a *App) DeleteCustomEndpoint(name string) error {
	return a.core.DeleteCustomEndpoint(name)
}

func (a *App) SetProviderEnabled(name string, enabled bool) error {
	return a.core.SetProviderEnabled(name, enabled)
}

func (a *App) SetModelEnabled(provider, modelID string, enabled bool) error {
	return a.core.SetModelEnabled(provider, modelID, enabled)
}

func (a *App) SetModelDisplayName(publicID string, alias string) error {
	return a.core.SetModelDisplayName(publicID, alias)
}

func (a *App) SetAllModelsEnabled(provider string, enabled bool) error {
	return a.core.SetAllModelsEnabled(provider, enabled)
}

func (a *App) SetEnabledModels(provider string, ids []string) error {
	return a.core.SetEnabledModels(provider, ids)
}

func (a *App) StartGateway() error {
	err := a.core.StartGateway()
	a.syncTray()
	return err
}

func (a *App) StopGateway() error {
	err := a.core.StopGateway()
	a.syncTray()
	return err
}

func (a *App) syncTray() {
	if a.tray != nil {
		a.tray.syncGatewayState()
	}
}

func (a *App) IsRunning() bool { return a.core.IsRunning() }

func (a *App) RefreshCatalog(provider string) (int, error) {
	return a.core.RefreshCatalog(provider)
}

func (a *App) CheckCredential(provider string) (string, error) {
	return a.core.CheckCredential(provider)
}

func (a *App) SetWorkBuddyDailyCheckin(provider string, enabled bool, at string) error {
	return a.core.SetWorkBuddyDailyCheckin(provider, enabled, at)
}

func (a *App) RunWorkBuddyCheckin(provider string) (desktopapp.DailyCheckinView, error) {
	return a.core.RunWorkBuddyCheckin(provider)
}

func (a *App) RefreshQuotas() (map[string]desktopapp.QuotaView, error) {
	return a.core.RefreshQuotas()
}

func (a *App) RefreshProviderQuota(name string) (desktopapp.QuotaView, error) {
	return a.core.RefreshProviderQuota(name)
}

func (a *App) SetHarnessAutoSync(id string, enabled bool) error {
	return a.core.SetHarnessAutoSync(id, enabled)
}

func (a *App) SetAllHarnessAutoSync(enabled bool) error {
	return a.core.SetAllHarnessAutoSync(enabled)
}

func (a *App) AddBuiltinProvider(name string) error {
	return a.core.AddBuiltinProvider(name)
}

func (a *App) CopyText(s string) error {
	return runtime.ClipboardSetText(a.runtimeContext(), s)
}
