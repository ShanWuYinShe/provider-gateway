package main

import (
	"context"
	"errors"
	"log"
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
	windowVisible.mu.Lock()
	windowVisible.ok = true
	windowVisible.mu.Unlock()
	// macOS：系统交通灯在透明标题栏窗口里始终会被画出来（失焦时是很淡的灰影，
	// 聚焦时是实心红黄绿），和界面自绘的那套叠在一起就是"两层灯"。
	// 这里把原生按钮藏掉，只留自绘那套（任何时候都看得见、行为也可控）。
	hideNativeWindowButtons()
	// Dock 图标跟随窗口开合：应用隐藏（收进托盘）时不占 Dock，窗口打开时回到 Dock。
	installDockObserver()
	// 打开 App 就把网关拉起来：这是这个 App 的主要用途，
	// 还要用户点一下按钮才能用是多余的。
	if a.core.StartGatewayOnLaunchEnabled() {
		if err := a.core.StartGateway(); err != nil {
			log.Printf("启动网关失败: %v", err)
		}
		a.syncTray()
	}
	// 把已经应用过的导出配置同步到最新（模型目录还没拉到时会自动跳过）。
	if err := a.core.SyncAppliedHarnesses(); err != nil {
		log.Printf("同步已应用的导出配置失败: %v", err)
	}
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
	// 退出前拦下后台目录回写，避免进程收尾时还在改配置文件。
	a.core.StopBackgroundWrites()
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

// ExportFileContent 读出导出文件在磁盘上的真实内容。
func (a *App) ExportFileContent(id string) (desktopapp.HarnessExportFileView, error) {
	return a.core.ExportFileContent(id)
}

// PreviewHarness 预览这次导出/应用会写哪些文件、改动在哪。只算不写。
// 算的是和应用完全同一份逻辑，所以预览到的就是会写下的。
func (a *App) PreviewHarness(id, exportPath, configPath string) (desktopapp.HarnessPreview, error) {
	return a.core.PreviewHarness(id, exportPath, configPath)
}

func (a *App) RestoreHarnessBackup(id, backupID string) (desktopapp.HarnessExportResult, error) {
	return a.core.RestoreHarnessBackup(id, backupID)
}

// VerifyHarness 用真实客户端（Codex CLI）校验已应用的导出文件。
func (a *App) VerifyHarness(id string) (desktopapp.HarnessVerifyResult, error) {
	return a.core.VerifyHarness(id)
}

func (a *App) SetListen(addr string) error { return a.core.SetListen(addr) }

// SetAutoStart 开启或关闭「登录时自动启动」（状态存在系统登录项里）。
func (a *App) SetAutoStart(enabled bool) error { return a.core.SetAutoStart(enabled) }

// SetStartGatewayOnLaunch 设置「打开 App 时自动启动网关」。
func (a *App) SetStartGatewayOnLaunch(enabled bool) error {
	return a.core.SetStartGatewayOnLaunch(enabled)
}

// RunDiagnostics 跑一遍体检，返回逐条结论（只读，不改任何东西）。
func (a *App) RunDiagnostics() (desktopapp.DiagnosticsReport, error) {
	return a.core.RunDiagnostics()
}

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

// SetModelContextWindow 设置某个模型导出时使用的上下文大小（0=恢复模型自身上限）。
func (a *App) SetModelContextWindow(publicID string, value int) error {
	return a.core.SetModelContextWindow(publicID, value)
}

func (a *App) SetHarnessAutoSync(id string, enabled bool) error {
	return a.core.SetHarnessAutoSync(id, enabled)
}

func (a *App) SetAllHarnessAutoSync(enabled bool) error {
	return a.core.SetAllHarnessAutoSync(enabled)
}

// SetHarnessTargets 保存某个 harness 勾选了哪些导出目标（DSH：各 profile 的补丁文件）。
func (a *App) SetHarnessTargets(id string, targets []string) error {
	return a.core.SetHarnessTargets(id, targets)
}

func (a *App) AddBuiltinProvider(name string) error {
	return a.core.AddBuiltinProvider(name)
}

func (a *App) CopyText(s string) error {
	return runtime.ClipboardSetText(a.runtimeContext(), s)
}

// ToggleWindowZoom 切换窗口缩放：双击标题栏或点击缩放按钮时调用。
// macOS 下 Wails 的 ToggleMaximise 即系统的 zoom 动作，与双击原生标题栏、绿灯按钮同语义。
func (a *App) ToggleWindowZoom() error {
	ctx := a.runtimeContext()
	if ctx == nil {
		return errors.New("桌面运行时未就绪")
	}
	runtime.WindowToggleMaximise(ctx)
	return nil
}

// MinimiseWindow 最小化窗口。
func (a *App) MinimiseWindow() error {
	ctx := a.runtimeContext()
	if ctx == nil {
		return errors.New("桌面运行时未就绪")
	}
	runtime.WindowMinimise(ctx)
	return nil
}

// HideWindowToTray 关闭按钮：隐藏窗口并收进托盘，网关继续在后台运行。
func (a *App) HideWindowToTray() error {
	hideWindowToTray(a.runtimeContext())
	return nil
}
