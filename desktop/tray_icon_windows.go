package main

import (
	_ "embed"

	"fyne.io/systray"
)

// trayIconICO 与 Wails 嵌入可执行文件和任务栏窗口的图标使用同一个源文件，
// 避免 Windows 托盘与二进制/窗口出现两套缩小采样结果。
//
//go:embed build/windows/icon.ico
var trayIconICO []byte

func setTrayIcon() {
	systray.SetIcon(trayIconICO)
}
