//go:build linux || darwin

package main

import (
	"fyne.io/systray"
)

// startTrayClickHandler 接管 Linux/macOS 托盘图标点击：
// 右键弹出菜单，左键双击显示/隐藏主窗口，左键单击不动作。
func (t *trayController) startTrayClickHandler() {
	var tracker trayDoubleClickTracker
	systray.SetOnTapped(func() {
		if tracker.registerLeftClick() {
			t.toggleWindow()
		}
	})
	systray.SetOnSecondaryTapped(func() {
		// 右键回调仅用于标记 ItemIsMenu=false；菜单由各平台原生弹出。
	})
}
