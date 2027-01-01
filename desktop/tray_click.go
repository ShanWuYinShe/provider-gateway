package main

import (
	"sync"

	"fyne.io/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// startTrayClickHandler 在所有平台统一托盘点击行为：
// 左键单击显示主窗口；右键不注册自定义回调，保持 systray 的原生菜单行为。
func (t *trayController) startTrayClickHandler() {
	systray.SetOnTapped(t.showWindow)
}

// windowVisible 记录主窗口当前是否可见（窗口启动、隐藏、显示时同步更新）。
var windowVisible struct {
	mu sync.Mutex
	ok bool
}

func init() {
	windowVisible.ok = true
}

func (t *trayController) showWindow() {
	// 窗口重新打开：Dock 图标要回来（与焦点无关，只看窗口开没打开）。
	setDockIconVisible(true)
	ctx := t.app.runtimeContext()
	if ctx != nil {
		// 关闭按钮会隐藏整个应用，先解除隐藏再把主窗口置前。
		wailsruntime.Show(ctx)
		wailsruntime.WindowShow(ctx)
		// Show 仅取消隐藏；再取消最小化可确保窗口被恢复并置于前台。
		wailsruntime.WindowUnminimise(ctx)
	}
	windowVisible.mu.Lock()
	windowVisible.ok = true
	windowVisible.mu.Unlock()
}

// quitApp 退出 Wails 主循环。
func (t *trayController) quitApp() {
	ctx := t.app.runtimeContext()
	if ctx != nil {
		wailsruntime.Quit(ctx)
	}
}
