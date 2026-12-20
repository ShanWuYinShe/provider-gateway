package main

import (
	goruntime "runtime"
	"sync"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// trayController 管理系统托盘：菜单提供显示主窗口、网关启停与完全退出。
// 关闭窗口时由 Wails 的 HideWindowOnClose 隐藏而非退出，网关在后台继续运行。
type trayController struct {
	app *App

	menuMu sync.Mutex
	mStart *systray.MenuItem
	mStop  *systray.MenuItem
}

// startTray 在 wails.Run() 之前由主线程调用。
// fyne.io/systray 使用外部事件循环模式：macOS 不接管 NSApplication delegate，
// Windows 共享 Wails 主线程的 Win32 消息循环，Linux 通过 D-Bus StatusNotifierItem 提供托盘，
// 不在内部再启动独立事件循环。
func startTray(app *App) *trayController {
	tc := &trayController{app: app}
	app.tray = tc
	start, _ := systray.RunWithExternalLoop(tc.onReady, tc.onExit)
	start()
	return tc
}

func (t *trayController) onReady() {
	setTrayIcon()
	if goruntime.GOOS == "linux" {
		systray.SetTitle("Provider Gateway")
	}
	systray.SetTooltip("Provider Gateway - 本地 AI 网关")

	mShow := systray.AddMenuItem("显示主窗口", "打开 Provider Gateway 界面")
	mStart := systray.AddMenuItem("启动网关", "启动本地 API 网关")
	mStop := systray.AddMenuItem("停止网关", "停止本地 API 网关")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("退出", "停止网关并完全退出 Provider Gateway")

	t.menuMu.Lock()
	t.mStart, t.mStop = mStart, mStop
	t.menuMu.Unlock()
	t.syncGatewayState()

	go func() {
		for {
			select {
			case <-mShow.ClickedCh:
				if ctx := t.app.runtimeContext(); ctx != nil {
					wailsruntime.Show(ctx)
				}
			case <-mStart.ClickedCh:
				_ = t.app.StartGateway()
			case <-mStop.ClickedCh:
				_ = t.app.StopGateway()
			case <-mQuit.ClickedCh:
				if ctx := t.app.runtimeContext(); ctx != nil {
					wailsruntime.Quit(ctx)
				}
				return
			}
		}
	}()
}

// syncGatewayState 按网关当前状态刷新托盘菜单里的启动/停止可用性。
func (t *trayController) syncGatewayState() {
	t.menuMu.Lock()
	defer t.menuMu.Unlock()
	if t.mStart == nil || t.mStop == nil {
		return
	}
	if t.app.core.IsRunning() {
		t.mStart.Disable()
		t.mStop.Enable()
	} else {
		t.mStart.Enable()
		t.mStop.Disable()
	}
}

// onExit 在托盘退出时兜底停止网关（正常退出路径由 App.shutdown 完成）。
func (t *trayController) onExit() {
	_ = t.app.core.StopGateway()
}

// shutdown 在 Wails 主循环退出后（OnShutdown）调用。
// macOS 的托盘 Quit 会向主线程同步派发 NSApp stop，主循环已退出时可能阻塞；
// 进程随后即退出，系统会回收状态栏项；其余平台调用 systray.Quit 移除图标/关闭 D-Bus 退出通道。
func (t *trayController) shutdown() {
	if goruntime.GOOS == "darwin" {
		return
	}
	systray.Quit()
}
