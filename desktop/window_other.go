//go:build !darwin

package main

import (
	"context"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// hideNativeWindowButtons 非 macOS 平台用系统原生标题栏，无需自绘窗口按钮。
func hideNativeWindowButtons() {}

// systemIsDark 非 macOS 平台不区分系统外观，一律按浅色处理。
func systemIsDark() bool { return false }

// hideWindowToTray 隐藏窗口（收进托盘继续运行）。
func hideWindowToTray(ctx context.Context) {
	if ctx == nil {
		return
	}
	wailsruntime.WindowHide(ctx)
}

// setDockIconVisible 非 macOS 平台没有 Dock 图标概念。
func setDockIconVisible(bool) {}

// installDockObserver 非 macOS 平台无需监听。
func installDockObserver() {}
