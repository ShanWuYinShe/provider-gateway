package main

import (
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const trayDoubleClickInterval = 450 * time.Millisecond

// trayDoubleClickTracker 把连续两次左键单击识别为双击。
type trayDoubleClickTracker struct {
	last time.Time
}

func (tr *trayDoubleClickTracker) registerLeftClick() bool {
	now := time.Now()
	if !tr.last.IsZero() && now.Sub(tr.last) <= trayDoubleClickInterval {
		tr.last = time.Time{}
		return true
	}
	tr.last = now
	return false
}

// windowVisible 记录主窗口当前是否可见（窗口启动、隐藏、显示时同步更新）。
var windowVisible struct {
	mu sync.Mutex
	ok bool
}

func init() {
	windowVisible.ok = true
}

// toggleWindow 在显示与隐藏主窗口之间切换；隐藏时网关继续在后台运行。
func (t *trayController) toggleWindow() {
	ctx := t.app.runtimeContext()
	if ctx == nil {
		return
	}
	windowVisible.mu.Lock()
	visible := windowVisible.ok
	windowVisible.ok = !visible
	windowVisible.mu.Unlock()
	if visible {
		wailsruntime.WindowHide(ctx)
	} else {
		wailsruntime.WindowShow(ctx)
	}
}

func (t *trayController) showWindow() {
	ctx := t.app.runtimeContext()
	if ctx != nil {
		wailsruntime.WindowShow(ctx)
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
