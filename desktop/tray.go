package main

import (
	goruntime "runtime"
	"sync"

	"fyne.io/systray"
)

// trayMenuItem 是托盘菜单项的平台无关描述，供 Windows 自绘菜单使用。
type trayMenuItem struct {
	id        uint32
	title     string
	separator bool
	disabled  bool
}

// trayController 管理系统托盘：左键双击显示/隐藏主窗口，右键打开菜单。
// 关闭窗口时由 Wails 的 HideWindowOnClose 隐藏而非退出，网关在后台继续运行。
type trayController struct {
	app *App

	menuMu    sync.Mutex
	mStart    *systray.MenuItem
	mStop     *systray.MenuItem
	menuItems []trayMenuItem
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

	// Windows 自绘菜单需要稳定 ID；菜单项按固定顺序创建，ID 从 1 起递增。
	mShow := systray.AddMenuItem("显示主窗口", "打开 Provider Gateway 界面")
	mStart := systray.AddMenuItem("启动网关", "启动本地 API 网关")
	mStop := systray.AddMenuItem("停止网关", "停止本地 API 网关")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("退出", "停止网关并完全退出 Provider Gateway")

	t.menuMu.Lock()
	t.mStart, t.mStop = mStart, mStop
	t.menuItems = []trayMenuItem{
		{id: 1, title: "显示主窗口"},
		{id: 2, title: "启动网关"},
		{id: 3, title: "停止网关"},
		{separator: true},
		{id: 5, title: "退出"},
	}
	t.menuMu.Unlock()
	t.syncGatewayState()
	t.startTrayClickHandler()

	go func() {
		for {
			select {
			case <-mShow.ClickedCh:
				t.showWindow()
			case <-mStart.ClickedCh:
				_ = t.app.StartGateway()
			case <-mStop.ClickedCh:
				_ = t.app.StopGateway()
			case <-mQuit.ClickedCh:
				t.quitApp()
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
	running := t.app.core.IsRunning()
	if running {
		t.mStart.Disable()
		t.mStop.Enable()
	} else {
		t.mStart.Enable()
		t.mStop.Disable()
	}
	for i := range t.menuItems {
		if t.menuItems[i].id == 2 {
			t.menuItems[i].disabled = !running
		}
		if t.menuItems[i].id == 3 {
			t.menuItems[i].disabled = running
		}
	}
}

// dispatchTrayMenu 处理 Windows 自绘托盘菜单的命令 ID。
func (t *trayController) dispatchTrayMenu(id uint32) {
	switch id {
	case 1:
		t.showWindow()
	case 2:
		_ = t.app.StartGateway()
	case 3:
		_ = t.app.StopGateway()
	case 5:
		t.quitApp()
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
