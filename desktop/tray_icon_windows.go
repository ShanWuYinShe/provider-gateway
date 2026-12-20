package main

import (
	_ "embed"

	"fyne.io/systray"
)

// trayIconICO 是带 16/24/32/48/64/256 多尺寸的 Windows 托盘图标，由 build/appicon.png 生成。
//
//go:embed build/trayicon.ico
var trayIconICO []byte

func setTrayIcon() {
	systray.SetIcon(trayIconICO)
}
